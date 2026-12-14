package discovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
)

const indexingTime = 30 * time.Second

// indexOwn embeds the owner's posts that are new or changed, and has their
// cells announced.
func (s *Service) indexOwn(ctx context.Context) error {
	posts, err := s.Posts(ctx)
	if err != nil {
		return err
	}
	for model, embedder := range s.embedders {
		known, err := s.ownPosts(ctx, model)
		if err != nil {
			return err
		}
		gone := maps.Clone(known)
		for _, p := range posts {
			delete(gone, p.ID)
		}
		for id := range gone {
			if err := s.placeOwn(ctx, model, id, nil); err != nil {
				return err
			}
			s.exec(ctx, `DELETE FROM own WHERE id = ? AND model = ?`, id, model)
		}
		// A long history takes hours; it must not hold up everything else.
		start := time.Now()
		for _, p := range posts {
			if time.Since(start) > indexingTime {
				s.Options.Wake()
				break
			}
			if at, ok := known[p.ID]; !ok || at != p.Modified.UnixMilli() {
				vectors, err := embedder.Embed(ctx, []string{p.Text}, false)
				if err != nil {
					return err
				}
				v := Quantize(vectors[0])
				s.exec(ctx, `INSERT OR REPLACE INTO own (id, model, modified, vector) VALUES (?, ?, ?, ?)`,
					p.ID, model, p.Modified.UnixMilli(), v.bytes())
				if err := s.placeOwn(ctx, model, p.ID, v); err != nil {
					return err
				}
			}
		}
	}
	return s.enterNetworks(ctx)
}

func (s *Service) ownPosts(ctx context.Context, model string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, modified FROM own WHERE model = ?`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var modified int64
		if err := rows.Scan(&id, &modified); err != nil {
			return nil, err
		}
		out[id] = modified
	}
	return out, rows.Err()
}

// placeOwn puts a post into its cells in every network of a model, or takes
// it out of them when it has no vector. Both the cells it is in and the ones it
// left are announced: keepers learn of either by reading the list again.
func (s *Service) placeOwn(ctx context.Context, model, id string, v Vector) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, n := range s.Networks {
			if n.Model != model {
				continue
			}
			var before []int
			rows, err := tx.QueryContext(ctx, `SELECT cell FROM own_cells WHERE network = ? AND id = ?`, n.ID, id)
			if err != nil {
				return err
			}
			for rows.Next() {
				var c int
				if err := rows.Scan(&c); err != nil {
					rows.Close()
					return err
				}
				before = append(before, c)
			}
			rows.Close()
			var after []int
			if v != nil {
				after = n.nearest(v, n.Copies)
			}
			for _, c := range before {
				if !slices.Contains(after, c) {
					if _, err := tx.ExecContext(ctx, `DELETE FROM own_cells WHERE network = ? AND cell = ? AND id = ?`, n.ID, c, id); err != nil {
						return err
					}
				}
			}
			for _, c := range after {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO own_cells (network, cell, id) VALUES (?, ?, ?)`, n.ID, c, id); err != nil {
					return err
				}
			}
			for _, c := range append(before, after...) {
				if _, err := tx.ExecContext(ctx, `INSERT INTO announcements (network, cell, due_at) VALUES (?, ?, 0)
					ON CONFLICT (network, cell) DO UPDATE SET due_at = 0, changed = 1`, n.ID, c); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// enterNetworks places posts in networks that came with an update of the
// program, from the vectors that are there already, and leaves the ones that
// are no longer supported.
func (s *Service) enterNetworks(ctx context.Context) error {
	if s.entered {
		return nil
	}
	for _, t := range []string{"own_cells", "announcements", "entry_cells", "reading"} {
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT network FROM `+t)
		if err != nil {
			return err
		}
		var old []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			if s.network(id) == nil {
				old = append(old, id)
			}
		}
		rows.Close()
		for _, id := range old {
			s.exec(ctx, `DELETE FROM `+t+` WHERE network = ?`, id)
		}
	}
	for _, n := range s.Networks {
		rows, err := s.db.QueryContext(ctx, `SELECT id, vector FROM own WHERE model = ?
			AND NOT EXISTS (SELECT 1 FROM own_cells c WHERE c.network = ? AND c.id = own.id)`, n.Model, n.ID)
		if err != nil {
			return err
		}
		missing := map[string]Vector{}
		for rows.Next() {
			var id string
			var v []byte
			if err := rows.Scan(&id, &v); err != nil {
				rows.Close()
				return err
			}
			missing[id] = vectorFrom(v)
		}
		rows.Close()
		for id, v := range missing {
			if err := s.placeOwn(ctx, n.Model, id, v); err != nil {
				return err
			}
		}
	}
	s.entered = true
	return nil
}

// cellsPerRound spreads the renewal of a large archive over many rounds.
const cellsPerRound = 64

type announcement struct {
	network string
	cell    int
	changed bool
	told    map[string]int64
}

func (s *Service) announcements(ctx context.Context, where string, args ...any) ([]*announcement, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT network, cell, changed, told FROM announcements `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*announcement
	for rows.Next() {
		a := &announcement{}
		var told string
		if err := rows.Scan(&a.network, &a.cell, &a.changed, &told); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(told), &a.told); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// checkKeepers has cells announced again for which a keeper turned up that
// was not told: the network grew, or a keeper went away.
func (s *Service) checkKeepers(ctx context.Context) error {
	version := s.table.currentVersion()
	if version == s.checkedVersion {
		return nil
	}
	now := s.now().UnixMilli()
	waiting, err := s.announcements(ctx, `WHERE due_at > ?`, now)
	if err != nil {
		return err
	}
	for _, a := range waiting {
		key := cellKey(a.cell)
		complete := s.table.knowsAround(key)
		var farthest Key
		for d := range a.told {
			if k := domainKey(d); farthest == (Key{}) || key.closer(k, farthest) > 0 {
				farthest = k
			}
		}
		for _, d := range s.keepersAmong(s.table.closest(key, a.network, 4*keepers), key, a.network) {
			// Without knowing everyone, a keeper from a lookup may be missing in the
			// table. The next one in its place is not a new keeper.
			if _, ok := a.told[d]; !ok && d != s.domain && (complete || key.closer(domainKey(d), farthest) < 0) {
				s.exec(ctx, `UPDATE announcements SET due_at = ? WHERE network = ? AND cell = ?`, now, a.network, a.cell)
				break
			}
		}
	}
	s.checkedVersion = version
	return nil
}

// publish tells the keepers of each cell that is due to come and read the
// owner's list. A renewal is the same announcement again.
func (s *Service) publish(ctx context.Context) error {
	if err := s.checkKeepers(ctx); err != nil {
		return err
	}
	now := s.now()
	due, err := s.announcements(ctx, `WHERE due_at <= ? ORDER BY due_at LIMIT ?`, now.UnixMilli(), cellsPerRound)
	if err != nil {
		return err
	}
	cellsFor := map[string]map[string][]int{}
	var domains []string
	targets := map[*announcement][]string{}
	for _, a := range due {
		to := slices.Clone(s.keepersOf(ctx, a.network, a.cell))
		if a.changed {
			// Former keepers hear of changes too, above all of deleted posts.
			for d := range a.told {
				if !slices.Contains(to, d) {
					to = append(to, d)
				}
			}
		}
		for _, d := range to {
			if d == s.domain {
				continue // searches here include the owner's posts anyway
			}
			if cellsFor[d] == nil {
				cellsFor[d] = map[string][]int{}
				domains = append(domains, d)
			}
			cellsFor[d][a.network] = append(cellsFor[d][a.network], a.cell)
			targets[a] = append(targets[a], d)
		}
	}
	var mu sync.Mutex
	reached := map[string]bool{}
	parallel(domains, lookupParallel, func(d string) {
		if s.announce(ctx, d, cellsFor[d]) == nil {
			mu.Lock()
			reached[d] = true
			mu.Unlock()
		}
	})
	for _, a := range due {
		next, changed := now.Add(renewEvery), false
		for _, d := range targets[a] {
			if reached[d] {
				a.told[d] = now.UnixMilli()
			} else {
				next, changed = now.Add(time.Hour), a.changed
			}
		}
		if len(targets[a]) == 0 {
			next = now.Add(time.Hour)
		}
		for d, at := range a.told {
			if now.Sub(time.UnixMilli(at)) > expireIn {
				delete(a.told, d)
			}
		}
		told, _ := json.Marshal(a.told)
		s.exec(ctx, `UPDATE announcements SET due_at = ?, changed = ?, told = ? WHERE network = ? AND cell = ?`,
			next.UnixMilli(), changed, string(told), a.network, a.cell)
	}
	// Once its keepers know that a cell is empty, there is nothing left to renew.
	s.exec(ctx, `DELETE FROM announcements WHERE changed = 0 AND NOT EXISTS
		(SELECT 1 FROM own_cells o WHERE o.network = announcements.network AND o.cell = announcements.cell)`)
	return nil
}

func (s *Service) announce(ctx context.Context, domain string, cells map[string][]int) error {
	err := s.exchange(ctx, http.MethodPost, domain, "/discovery/announce", Announcement{Domain: s.domain, Cells: cells}, nil)
	if err != nil {
		s.noAnswer(ctx, domain)
	}
	return err
}

// ownList is one page of the owner's posts in some cells.
func (s *Service) ownList(ctx context.Context, network string, cells []int, after string) (*PostsDocument, error) {
	n := s.network(network)
	if n == nil {
		return nil, errNoNetwork
	}
	doc := &PostsDocument{Posts: []PostInfo{}}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, o.modified, group_concat(c.cell) FROM own_cells c
		JOIN own o ON o.id = c.id AND o.model = ?
		WHERE c.network = ? AND c.cell IN (SELECT value FROM json_each(?)) AND c.id > ?
		GROUP BY c.id ORDER BY c.id LIMIT ?`, n.Model, network, jsonInts(cells), after, postsPerPage+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PostInfo
		var modified int64
		var in string
		if err := rows.Scan(&p.ID, &modified, &in); err != nil {
			return nil, err
		}
		if len(doc.Posts) == postsPerPage {
			doc.After = doc.Posts[postsPerPage-1].ID
			break
		}
		p.Modified = time.UnixMilli(modified).UTC()
		p.Cells = parseInts(in)
		doc.Posts = append(doc.Posts, p)
	}
	return doc, rows.Err()
}
