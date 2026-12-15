package discovery

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	// A search asks this many instances, and up to twice as many while it has
	// found too little. Each searches everything it keeps, so a small network
	// is searched completely.
	searchNodes    = 16
	searchParallel = 8
	// Posts found at random need not be the closest to anything, so a few
	// instances around a cell are enough to ask: three cells cost about one
	// search, twice that while there are few recent posts.
	wanderNodes = keepers
	maxResults  = 50
	// No author fills the results as long as there are others.
	resultsPerSite = 5
)

// Found is a post a search found, as its author's domain served it just now.
type Found struct {
	Domain string
	Post   *Post
	// Score is the similarity to what was searched for, computed here; Wander
	// leaves it out.
	Score float64
}

// Search finds posts about something, the closest first. With since, only posts
// that entered the index after it.
func (s *Service) Search(ctx context.Context, text string, since time.Time, limit int) ([]Found, error) {
	limit = max(1, min(limit, maxResults))
	var all []Found
	for model, embedder := range s.embedders {
		vectors, err := embedder.Embed(ctx, []string{text}, true)
		if err != nil {
			return nil, err
		}
		found, err := s.searchModel(ctx, model, Quantize(vectors[0]), since, limit)
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			if !slices.ContainsFunc(all, f.same) {
				all = append(all, f)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b Found) int { return cmp.Compare(b.Score, a.Score) })
	return all[:min(limit, len(all))], nil
}

// Wander finds posts for browsing without a topic: around a few cells picked at
// random, taking from each in turn. A cell's centre lies where texts do, unlike
// a random direction, which is about as far from every post. Posts that entered
// the index after since come first, others only when there are too few.
func (s *Service) Wander(ctx context.Context, topics int, since time.Time, limit int) ([]Found, error) {
	limit = max(1, min(limit, maxResults))
	n := s.Networks[rand.IntN(len(s.Networks))]
	topics = max(1, min(topics, limit, len(n.Cells)))
	each := (limit + topics - 1) / topics
	groups := make([][]Result, topics)
	errs := make([]error, topics)
	var wg sync.WaitGroup
	for i, cell := range rand.Perm(len(n.Cells))[:topics] {
		wg.Go(func() {
			v := Quantize(n.Cells[cell])
			groups[i], errs[i] = s.gather(ctx, n.Model, v, since, wanderNodes, 0)
			if errs[i] == nil && len(groups[i]) < each && !since.IsZero() {
				var older []Result
				if older, errs[i] = s.gather(ctx, n.Model, v, time.Time{}, wanderNodes, 0); errs[i] == nil {
					groups[i] = append(groups[i], older...)
				}
			}
		})
	}
	wg.Wait()

	// Cells near each other share posts, and in a small network all of them
	// do, so only what is left after taking turns is read from its authors.
	var picked []Result
	seen := map[string]bool{}
	for at, more := 0, true; more && len(picked) < limit+limit/2; at++ {
		more = false
		for _, group := range groups {
			if at < len(group) && len(picked) < limit+limit/2 {
				more = true
				if r := group[at]; !seen[r.Domain+"/"+r.ID] {
					seen[r.Domain+"/"+r.ID] = true
					picked = append(picked, r)
				}
			}
		}
	}
	if len(picked) == 0 {
		return nil, errors.Join(errs...)
	}
	return s.readPosts(ctx, picked, limit), ctx.Err()
}

func (f Found) same(other Found) bool { return f.Domain == other.Domain && f.Post.ID == other.Post.ID }

func (s *Service) searchModel(ctx context.Context, model string, v Vector, since time.Time, limit int) ([]Found, error) {
	ranked, err := s.gather(ctx, model, v, since, searchNodes, limit)
	if err != nil {
		return nil, err
	}
	// The scores are the keepers' word. What is shown is read from its author
	// and measured again, with some to spare for what turns out to be gone.
	return s.verify(ctx, s.embedders[model], v, ranked[:min(len(ranked), limit+limit/2)], limit)
}

// gather asks nodes keepers of the cells closest to a vector, as many again
// while it has fewer than want results, and returns what they found, the
// closest first.
func (s *Service) gather(ctx context.Context, model string, v Vector, since time.Time, nodes, want int) ([]Result, error) {
	query := Query{Vector: base64.StdEncoding.EncodeToString(v.bytes()), Limit: maxResults}
	if !since.IsZero() {
		query.Since = &since
	}
	for _, n := range s.Networks {
		if n.Model == model {
			query.Networks = append(query.Networks, n.ID)
		}
	}
	own, err := s.searchKept(ctx, query)
	if err != nil {
		return nil, err
	}
	results := map[string]Result{}
	var mu sync.Mutex
	collect := func(list []Result) {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range list[:min(len(list), maxResults)] {
			if domain, err := s.normalize(r.Domain); err != nil || domain == s.domain || domain != r.Domain || len(r.ID) > 64 {
				continue
			}
			link := s.PostURL(r.Domain, r.ID)
			if old, ok := results[link]; !ok || old.Score < r.Score {
				results[link] = r
			}
		}
	}
	collect(own.Results)

	asked := map[string]bool{s.domain: true}
	order := s.searchOrder(ctx, query.Networks, v, nodes)
	for round := 0; round < 2 && (round == 0 || len(results) < want); round++ {
		var next []string
		for len(next) < nodes {
			domain, ok := order(ctx, asked)
			if !ok {
				break
			}
			asked[domain] = true
			next = append(next, domain)
		}
		parallel(next, searchParallel, func(domain string) {
			var doc ResultsDocument
			if err := s.exchange(ctx, http.MethodPost, domain, "/discovery/search", query, &doc); err != nil {
				s.noAnswer(ctx, domain)
				return
			}
			collect(doc.Results)
		})
	}
	ranked := make([]Result, 0, len(results))
	for _, r := range results {
		ranked = append(ranked, r)
	}
	slices.SortFunc(ranked, func(a, b Result) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Domain+a.ID, b.Domain+b.ID))
	})
	return spread(ranked), nil
}

// searchOrder yields the instances to ask: a keeper of the closest cell,
// then one of the next, and so on, over all networks in turn.
func (s *Service) searchOrder(ctx context.Context, networks []string, v Vector, nodes int) func(context.Context, map[string]bool) (string, bool) {
	type place struct {
		network string
		cell    int
	}
	var places []place
	depth := 0
	for _, id := range networks {
		depth = max(depth, len(s.network(id).Cells))
	}
	nearest := make([][]int, len(networks))
	for i, id := range networks {
		nearest[i] = s.network(id).nearest(v, depth)
	}
	for d := range depth {
		for i, id := range networks {
			if d < len(nearest[i]) {
				places = append(places, place{id, nearest[i][d]})
			}
		}
	}
	// What has to be looked up is looked up at once, and then cached.
	parallel(places[:min(nodes, len(places))], searchParallel, func(p place) { s.keepersOf(ctx, p.network, p.cell) })
	return func(ctx context.Context, asked map[string]bool) (string, bool) {
		for len(places) > 0 && ctx.Err() == nil {
			p := places[0]
			places = places[1:]
			// Any of the keepers will do. Taking one by the state of the search
			// spreads the load between them.
			list := s.keepersOf(ctx, p.network, p.cell)
			for i := range list {
				if d := list[(i+len(asked))%len(list)]; !asked[d] {
					return d, true
				}
			}
		}
		return "", false
	}
}

// spread moves results of sites that have had their share behind the others.
func spread(ranked []Result) []Result {
	var first, rest []Result
	count := map[string]int{}
	for _, r := range ranked {
		at := site(r.Domain)
		if count[at]++; count[at] <= resultsPerSite {
			first = append(first, r)
		} else {
			rest = append(rest, r)
		}
	}
	return append(first, rest...)
}

func (s *Service) verify(ctx context.Context, e Embedder, v Vector, ranked []Result, limit int) ([]Found, error) {
	found := s.readPosts(ctx, ranked, limit)
	var texts []string
	var missing []int
	for i := range found {
		if known := s.vectorOf(ctx, e.Model(), found[i]); known != nil {
			found[i].Score = similarity(v, known)
		} else {
			missing = append(missing, i)
			texts = append(texts, found[i].Post.Text)
		}
	}
	if len(texts) > 0 {
		vectors, err := e.Embed(ctx, texts, false)
		if err != nil {
			return nil, err
		}
		for i, at := range missing {
			found[at].Score = similarity(v, Quantize(vectors[i]))
		}
	}
	return found, ctx.Err()
}

// readPosts reads the first limit posts that are still there from their
// authors, in order. Reading a post counts as a visit to it, so the spare ones
// are read only in place of those that are gone.
func (s *Service) readPosts(ctx context.Context, ranked []Result, limit int) []Found {
	posts := make([]*Post, len(ranked))
	for next, have := 0, 0; next < len(ranked) && have < limit && ctx.Err() == nil; {
		var batch []int
		for ; next < len(ranked) && len(batch) < limit-have; next++ {
			batch = append(batch, next)
		}
		parallel(batch, searchParallel, func(i int) {
			posts[i], _ = s.Fetch(ctx, ranked[i].Domain, ranked[i].ID)
		})
		for _, i := range batch {
			if posts[i] != nil && posts[i].Text != "" {
				have++
			}
		}
	}
	var found []Found
	for i, p := range posts {
		if p != nil && p.Text != "" && len(found) < limit {
			found = append(found, Found{Domain: ranked[i].Domain, Post: p})
		}
	}
	return found
}

// vectorOf returns the vector this instance computed itself for a post, if the
// post has not changed since.
func (s *Service) vectorOf(ctx context.Context, model string, f Found) Vector {
	var raw []byte
	at := f.Post.Modified.UnixMilli()
	if f.Domain == s.domain {
		s.db.QueryRowContext(ctx, `SELECT vector FROM own WHERE id = ? AND model = ? AND modified = ?`, f.Post.ID, model, at).Scan(&raw)
	} else {
		s.db.QueryRowContext(ctx, `SELECT vector FROM entries WHERE url = ? AND model = ? AND modified = ?`,
			s.PostURL(f.Domain, f.Post.ID), model, at).Scan(&raw)
	}
	if raw == nil {
		return nil
	}
	return vectorFrom(raw)
}

// searchKept answers a search from what this instance keeps, and from the
// owner's own posts.
func (s *Service) searchKept(ctx context.Context, q Query) (*ResultsDocument, error) {
	raw, err := base64.StdEncoding.DecodeString(q.Vector)
	if err != nil {
		return nil, errBadRequest
	}
	model := ""
	for _, id := range q.Networks[:min(len(q.Networks), 16)] {
		if n := s.network(id); n != nil && len(n.Cells[0]) == len(raw) {
			model = n.Model
			break
		}
	}
	if model == "" {
		return nil, errNoNetwork
	}
	v := vectorFrom(raw)
	var since int64
	if q.Since != nil {
		since = q.Since.UnixMilli()
	}
	doc := &ResultsDocument{Results: []Result{}}
	var all []Result
	// Reading every vector takes a few milliseconds for the tens of thousands of
	// posts an instance keeps, so there is no index within the index.
	rows, err := s.db.QueryContext(ctx, `
		SELECT domain, url, vector FROM entries WHERE model = ?1 AND added_at > ?2
		UNION ALL SELECT '', id, vector FROM own WHERE model = ?1 AND modified > ?2`, model, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Result
		var b sql.RawBytes
		if err := rows.Scan(&r.Domain, &r.ID, &b); err != nil {
			return nil, err
		}
		r.Score = similarity(v, vectorFrom(b))
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Domain == "" {
			all[i].Domain = s.domain
		} else {
			all[i].ID = lastPart(all[i].ID)
		}
	}
	slices.SortFunc(all, func(a, b Result) int { return cmp.Compare(b.Score, a.Score) })
	all = spread(all[:min(len(all), 20*maxResults)])
	doc.Results = append(doc.Results, all[:min(len(all), max(1, min(q.Limit, maxResults)))]...)
	return doc, nil
}

var errBadRequest = errors.New("bad request")
