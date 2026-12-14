package discovery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// New posts taken per site and day. An imported archive enters over some
	// days; someone flooding the index has to register domains to go faster.
	dailyPerSite = 500
	// How long one round of reading may take, so that the rest gets its turn.
	readingTime = 45 * time.Second
	// Announced cells that could not be read are tried this many times.
	readingAttempts = 6
	// How many cells may wait to be read for one site.
	waitingPerSite = 2048
)

var errNoNetwork = errors.New("not in this network")

// accept notes the cells another instance announced. They are read later,
// from its domain, so it does not matter who sent the announcement.
func (s *Service) accept(ctx context.Context, domain string, cells map[string][]int) error {
	now := s.now().UnixMilli()
	var waiting int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM reading WHERE domain = ?`, domain).Scan(&waiting); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for id, list := range cells {
			n := s.network(id)
			if n == nil {
				continue
			}
			slices.Sort(list)
			for _, c := range slices.Compact(list) {
				if c < 0 || c >= len(n.Cells) || waiting >= waitingPerSite {
					continue
				}
				if !s.isKeeper(id, c) {
					// A former keeper still has to hear of changes.
					var kept bool
					if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM entry_cells
						WHERE domain = ? AND network = ? AND cell = ?)`, domain, id, c).Scan(&kept); err != nil {
						return err
					}
					if !kept {
						continue
					}
				}
				waiting++
				if _, err := tx.ExecContext(ctx, `INSERT INTO reading (domain, network, cell, due_at) VALUES (?, ?, ?, ?)
					ON CONFLICT (domain, network, cell) DO NOTHING`, domain, id, c, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

type readingJob struct {
	domain, network string
	cells           []int
	attempts        int
}

// read works through the announced cells, one domain and network at a time.
func (s *Service) read(ctx context.Context) error {
	start := time.Now()
	for time.Since(start) < readingTime && ctx.Err() == nil {
		rows, err := s.db.QueryContext(ctx, `SELECT domain, network, group_concat(cell), max(attempts) FROM reading
			WHERE due_at <= ? GROUP BY domain, network ORDER BY min(due_at) LIMIT 1`, s.now().UnixMilli())
		if err != nil {
			return err
		}
		var job *readingJob
		if rows.Next() {
			job = &readingJob{}
			var cells string
			if err := rows.Scan(&job.domain, &job.network, &cells, &job.attempts); err != nil {
				rows.Close()
				return err
			}
			job.cells = parseInts(cells)
			job.cells = job.cells[:min(len(job.cells), maxCellsPerList)]
		}
		rows.Close()
		if job == nil {
			return nil
		}
		err = s.readCells(ctx, job)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		where := ` WHERE domain = ? AND network = ? AND cell IN (SELECT value FROM json_each(?))`
		args := []any{job.domain, job.network, jsonInts(job.cells)}
		switch {
		case err == nil, errors.Is(err, errNoNetwork):
			s.exec(ctx, `DELETE FROM reading`+where, args...)
		case errors.Is(err, errDailyLimit):
			// Waiting for the next day is not a failed attempt.
			s.exec(ctx, `UPDATE reading SET due_at = ?`+where, append([]any{s.now().Add(6 * time.Hour).UnixMilli()}, args...)...)
		case job.attempts+1 >= readingAttempts:
			s.exec(ctx, `DELETE FROM reading`+where, args...)
		default:
			wait := 5 * time.Minute << (2 * job.attempts)
			s.exec(ctx, `UPDATE reading SET attempts = attempts + 1, due_at = ?`+where,
				append([]any{s.now().Add(wait).UnixMilli()}, args...)...)
		}
	}
	return nil
}

var errDailyLimit = errors.New("took as many posts as this site may add in a day")

// readCells brings what is kept of a domain in some cells in line with the
// list on that domain: new posts are added, the others renewed, and those no
// longer listed dropped.
func (s *Service) readCells(ctx context.Context, job *readingJob) error {
	n := s.network(job.network)
	if n == nil {
		return errNoNetwork
	}
	started := s.now()
	after := ""
	limited := false
	for {
		var doc PostsDocument
		path := fmt.Sprintf("/discovery/posts.json?network=%s&cells=%s&after=%s", url.QueryEscape(n.ID),
			strings.Trim(jsonInts(job.cells), "[]"), url.QueryEscape(after))
		if err := s.get(ctx, job.domain, path, &doc); err != nil {
			return err
		}
		for _, p := range doc.Posts {
			if len(p.ID) == 0 || len(p.ID) > 64 {
				continue
			}
			cells := slices.DeleteFunc(slices.Clone(p.Cells), func(c int) bool { return !slices.Contains(job.cells, c) })
			err := s.keep(ctx, n, job.domain, p, cells[:min(len(cells), n.Copies)], started)
			if errors.Is(err, errDailyLimit) {
				limited = true
			} else if err != nil {
				return err
			}
		}
		if doc.After == "" || doc.After <= after {
			break
		}
		after = doc.After
	}
	s.exec(ctx, `DELETE FROM entry_cells WHERE domain = ? AND network = ? AND renewed_at < ?
		AND cell IN (SELECT value FROM json_each(?))`, job.domain, n.ID, started.UnixMilli(), jsonInts(job.cells))
	if limited {
		return errDailyLimit
	}
	return nil
}

// keep adds or renews one post. The vector is always computed here, from the
// post as its author's domain serves it, so nobody can place a post where it
// does not belong.
func (s *Service) keep(ctx context.Context, n *Network, domain string, info PostInfo, cells []int, at time.Time) error {
	if len(cells) == 0 {
		return nil
	}
	link := s.PostURL(domain, info.ID)
	var modified int64
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT modified, vector FROM entries WHERE url = ? AND model = ?`, link, n.Model).Scan(&modified, &raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	isNew := err != nil
	v := vectorFrom(raw)
	if isNew || modified != info.Modified.UnixMilli() {
		if isNew {
			var today int
			if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM entries WHERE site = ? AND added_at > ?`,
				site(domain), at.Add(-24*time.Hour).UnixMilli()).Scan(&today); err != nil {
				return err
			}
			if today >= dailyPerSite {
				return errDailyLimit
			}
		}
		post, err := s.Fetch(ctx, domain, info.ID)
		if err != nil {
			return err
		}
		if post == nil || strings.TrimSpace(post.Text) == "" {
			return nil
		}
		vectors, err := s.embedders[n.Model].Embed(ctx, []string{post.Text}, false)
		if err != nil {
			return err
		}
		v = Quantize(vectors[0])
		// The date of the list is kept, not that of the post: it is what the
		// next list is compared with.
		s.exec(ctx, `INSERT INTO entries (url, model, domain, site, modified, vector, added_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (url, model) DO UPDATE SET modified = excluded.modified, vector = excluded.vector`,
			link, n.Model, domain, site(domain), info.Modified.UnixMilli(), v.bytes(), at.UnixMilli())
	}
	// Vectors differ in the last digits between processors, which can swap
	// cells that are equally close.
	near := n.nearest(v, n.Copies+2)
	for _, c := range cells {
		if slices.Contains(near, c) {
			s.exec(ctx, `INSERT INTO entry_cells (network, cell, url, domain, renewed_at) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (network, cell, url) DO UPDATE SET renewed_at = excluded.renewed_at`, n.ID, c, link, domain, at.UnixMilli())
		}
	}
	return nil
}

// expire drops what its author's instance has not renewed.
func (s *Service) expire(ctx context.Context) {
	now := s.now()
	s.exec(ctx, `DELETE FROM entry_cells WHERE renewed_at < ?`, now.Add(-expireIn).UnixMilli())
	s.exec(ctx, `DELETE FROM entries WHERE added_at < ? AND NOT EXISTS (SELECT 1 FROM entry_cells c WHERE c.url = entries.url)`,
		now.Add(-time.Hour).UnixMilli())
}
