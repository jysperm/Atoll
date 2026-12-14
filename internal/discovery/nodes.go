package discovery

import (
	"context"
	crand "crypto/rand"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// keepers is how many instances keep each cell.
	keepers = 5
	// bucketSize is how many nodes are remembered for each distance. Large
	// compared to other DHTs, as a node is only a name here: up to a few hundred
	// instances, everyone knows everyone and no lookup is needed.
	bucketSize = 256
	// A lookup ends once this many of the closest nodes have answered. More than
	// keepers, since those should be on different sites.
	lookupWidth    = 10
	lookupParallel = 4
	lookupCache    = 6 * time.Hour
	// Nodes are asked for again when they have not been heard of for nodeMaxAge,
	// and forgotten when they have not answered for nodeGone.
	nodeMaxAge = 24 * time.Hour
	nodeGone   = 3 * 24 * time.Hour
	// How many nodes explore asks at a time.
	exploreNodes = 4
)

type node struct {
	domain   string
	key      Key
	networks []string
	seenAt   time.Time
	lostAt   time.Time
}

func (n *node) in(network string) bool { return network == "" || slices.Contains(n.networks, network) }

// table holds the nodes that have answered this instance at least once. What
// others say about a node is only a hint to go and ask it.
type table struct {
	mu    sync.Mutex
	self  Key
	nodes map[string]*node
	// room is bucketSize, except in tests.
	room int
	// version changes when a node appears, goes or comes back.
	version int
}

func (t *table) currentVersion() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.version
}

// bucket returns the nodes about as far from this instance as a key.
func (t *table) bucket(key Key) (nodes []*node) {
	d := t.self.sharedBits(key)
	for _, other := range t.nodes {
		if other.key != key && t.self.sharedBits(other.key) == d {
			nodes = append(nodes, other)
		}
	}
	return nodes
}

// add records a node that has just answered, and reports whether there was room.
func (t *table) add(n *node) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.nodes[n.domain] == nil {
		if full := t.bucket(n.key); len(full) >= t.room {
			// Nodes known for long are the ones most likely to stay, so only
			// one that is gone makes way.
			i := slices.IndexFunc(full, func(o *node) bool { return !o.lostAt.IsZero() })
			if i < 0 {
				return false
			}
			delete(t.nodes, full[i].domain)
		}
	}
	if old := t.nodes[n.domain]; old == nil || !old.lostAt.IsZero() || !slices.Equal(old.networks, n.networks) {
		t.version++
	}
	t.nodes[n.domain] = n
	return true
}

// closest returns known nodes of a network by their distance to a key, leaving
// out those that did not answer last time.
func (t *table) closest(key Key, network string, count int) []*node {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []*node
	for _, n := range t.nodes {
		if n.lostAt.IsZero() && n.in(network) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b *node) int { return key.closer(a.key, b.key) })
	return out[:min(count, len(out))]
}

// knowsAround reports whether every node near a key is in the table, as no
// node there was ever turned away. Then a lookup would find nothing more.
func (t *table) knowsAround(key Key) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.bucket(key)) < t.room
}

func (t *table) all() []*node {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]*node, 0, len(t.nodes))
	for _, n := range t.nodes {
		out = append(out, n)
	}
	return out
}

func (s *Service) loadNodes(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT domain, networks, seen_at, lost_at FROM nodes`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n node
		var networks string
		var seen, lost int64
		if err := rows.Scan(&n.domain, &networks, &seen, &lost); err != nil {
			return err
		}
		n.key, n.networks, n.seenAt = domainKey(n.domain), strings.Fields(networks), time.UnixMilli(seen)
		if lost > 0 {
			n.lostAt = time.UnixMilli(lost)
		}
		s.table.nodes[n.domain] = &n
	}
	return rows.Err()
}

func (s *Service) heardFrom(ctx context.Context, domain string, networks []string) {
	n := &node{domain: domain, key: domainKey(domain), networks: networks, seenAt: s.now()}
	if s.table.add(n) {
		s.exec(ctx, `INSERT INTO nodes (domain, networks, seen_at) VALUES (?, ?, ?)
			ON CONFLICT (domain) DO UPDATE SET networks = excluded.networks, seen_at = excluded.seen_at, lost_at = 0`,
			domain, strings.Join(networks, " "), n.seenAt.UnixMilli())
	}
}

func (s *Service) noAnswer(ctx context.Context, domain string) {
	now := s.now()
	s.table.mu.Lock()
	n := s.table.nodes[domain]
	if n == nil {
		s.table.mu.Unlock()
		return
	}
	// Nodes are shared with readers of the table, so they are replaced, not changed.
	lost := *n
	if lost.lostAt.IsZero() {
		lost.lostAt = now
		s.table.version++
	}
	gone := now.Sub(lost.lostAt) > nodeGone
	if gone {
		delete(s.table.nodes, domain)
	} else {
		s.table.nodes[domain] = &lost
	}
	s.table.mu.Unlock()
	if gone {
		s.exec(ctx, `DELETE FROM nodes WHERE domain = ?`, domain)
	} else {
		s.exec(ctx, `UPDATE nodes SET lost_at = ? WHERE domain = ?`, lost.lostAt.UnixMilli(), domain)
	}
}

// ask gets from a node the nodes it knows closest to a key, which also shows
// that the node is there.
func (s *Service) ask(ctx context.Context, domain string, key Key) (*NodesDocument, error) {
	var doc NodesDocument
	if err := s.get(ctx, domain, "/discovery/nodes.json?near="+key.String(), &doc); err != nil {
		s.noAnswer(ctx, domain)
		return nil, err
	}
	s.heardFrom(ctx, domain, cleanNetworks(doc.Networks))
	return &doc, nil
}

type candidate struct {
	node
	asked bool
}

// lookup finds the nodes closest to a key by asking ever closer ones. Only
// nodes that answered are returned, so a made up node gets nowhere.
func (s *Service) lookup(ctx context.Context, key Key, network string) []*node {
	seen := map[string]bool{s.domain: true}
	var found []*candidate
	consider := func(domain string) {
		if !seen[domain] {
			seen[domain] = true
			found = append(found, &candidate{node: node{domain: domain, key: domainKey(domain)}})
		}
	}
	for _, n := range s.table.closest(key, network, 2*lookupWidth) {
		consider(n.domain)
	}
	if len(found) == 0 {
		for _, d := range s.seeds(ctx) {
			consider(d)
		}
	}
	var mu sync.Mutex
	for ctx.Err() == nil {
		slices.SortFunc(found, func(a, b *candidate) int { return key.closer(a.key, b.key) })
		var next []*candidate
		for _, c := range found[:min(lookupWidth, len(found))] {
			if !c.asked && len(next) < lookupParallel {
				next = append(next, c)
			}
		}
		if len(next) == 0 {
			break
		}
		var told []NodeInfo
		failed := map[*candidate]bool{}
		parallel(next, lookupParallel, func(c *candidate) {
			doc, err := s.ask(ctx, c.domain, key)
			mu.Lock()
			defer mu.Unlock()
			c.asked = true
			if err != nil {
				failed[c] = true
				return
			}
			c.networks = cleanNetworks(doc.Networks)
			told = append(told, doc.Nodes[:min(len(doc.Nodes), maxNodesPerAnswer)]...)
		})
		found = slices.DeleteFunc(found, func(c *candidate) bool { return failed[c] || (c.asked && !c.in(network)) })
		for _, info := range told {
			if network == "" || slices.Contains(info.Networks, network) {
				if domain, err := s.normalize(info.Domain); err == nil {
					consider(domain)
				}
			}
		}
	}
	var out []*node
	for _, c := range found {
		if c.asked {
			out = append(out, &c.node)
		}
	}
	return out
}

// keepersOf returns the domains that keep a cell, this instance possibly
// among them. They are on different sites as far as there are enough, so that
// nobody takes over a cell with subdomains, which are free.
func (s *Service) keepersOf(ctx context.Context, network string, cell int) []string {
	key := cellKey(cell)
	var near []*node
	if s.table.knowsAround(key) {
		near = s.table.closest(key, network, 4*keepers)
	} else {
		near = s.cachedLookup(ctx, key, network)
	}
	return s.keepersAmong(near, key, network)
}

func (s *Service) keepersAmong(near []*node, key Key, network string) []string {
	if s.network(network) != nil {
		near = append(slices.Clone(near), &node{domain: s.domain, key: s.table.self})
		slices.SortFunc(near, func(a, b *node) int { return key.closer(a.key, b.key) })
	}
	return pickKeepers(near)
}

func pickKeepers(near []*node) []string {
	var picked, rest []string
	sites := map[string]bool{}
	for _, n := range near {
		if at := site(n.domain); !sites[at] {
			sites[at] = true
			picked = append(picked, n.domain)
		} else {
			rest = append(rest, n.domain)
		}
	}
	picked = append(picked, rest...)
	return picked[:min(keepers, len(picked))]
}

type cachedNodes struct {
	nodes []*node
	at    time.Time
}

func (s *Service) cachedLookup(ctx context.Context, key Key, network string) []*node {
	id := network + key.String()
	s.lookupMu.Lock()
	c, ok := s.lookups[id]
	s.lookupMu.Unlock()
	if ok && s.now().Sub(c.at) < lookupCache {
		return c.nodes
	}
	nodes := s.lookup(ctx, key, network)
	if len(nodes) > 0 {
		s.lookupMu.Lock()
		s.lookups[id] = cachedNodes{nodes, s.now()}
		s.lookupMu.Unlock()
	}
	return nodes
}

// isKeeper reports whether a cell is this instance's to keep. It allows for
// twice as many keepers as there are, since others may know other nodes.
func (s *Service) isKeeper(network string, cell int) bool {
	key := cellKey(cell)
	closer := 0
	sites := map[string]bool{site(s.domain): true}
	for _, n := range s.table.closest(key, network, 8*keepers) {
		if at := site(n.domain); !sites[at] && key.closer(n.key, s.table.self) < 0 {
			sites[at] = true
			closer++
		}
	}
	return closer < 2*keepers
}

// greet remembers a domain that says it is in the network, to go and ask it. The
// list is short, since anyone can send any number of made up names.
func (s *Service) greet(domain string) {
	s.lookupMu.Lock()
	defer s.lookupMu.Unlock()
	if len(s.strangers) < 200 && !slices.Contains(s.strangers, domain) {
		s.strangers = append(s.strangers, domain)
	}
}

// maintainNodes joins the network and keeps the table fresh.
func (s *Service) maintainNodes(ctx context.Context) {
	now := s.now()
	s.lookupMu.Lock()
	strangers := s.strangers
	s.strangers = nil
	s.lookupMu.Unlock()
	parallel(strangers, lookupParallel, func(domain string) {
		if doc, err := s.ask(ctx, domain, s.table.self); err == nil {
			s.meet(ctx, doc.Nodes)
		}
	})
	if now.Sub(s.joinedAt) >= renewEvery || len(s.table.closest(s.table.self, "", 1)) == 0 {
		// Looking for oneself finds one's neighbours. They learn of this instance
		// from the announcement.
		near := s.lookup(ctx, s.table.self, "")
		parallel(near, lookupParallel, func(n *node) { s.announce(ctx, n.domain, nil) })
		if len(near) > 0 {
			s.joinedAt = now
		}
	}
	s.explore(ctx)
	var stale []*node
	for _, n := range s.table.all() {
		if now.Sub(n.seenAt) > nodeMaxAge || !n.lostAt.IsZero() {
			stale = append(stale, n)
		}
	}
	slices.SortFunc(stale, func(a, b *node) int { return a.seenAt.Compare(b.seenAt) })
	parallel(stale[:min(40, len(stale))], lookupParallel, func(n *node) {
		s.ask(ctx, n.domain, n.key)
	})
}

// explore asks a few nodes whom they know, in a random direction. It slows down
// while that brings nothing new. Without it, nodes that joined one after
// another would each know only the one they joined through.
func (s *Service) explore(ctx context.Context) {
	now := s.now()
	if now.Before(s.exploreAt) {
		return
	}
	known := s.table.all()
	rand.Shuffle(len(known), func(i, j int) { known[i], known[j] = known[j], known[i] })
	before := s.table.size()
	parallel(known[:min(exploreNodes, len(known))], exploreNodes, func(n *node) {
		var toward Key
		crand.Read(toward[:])
		if doc, err := s.ask(ctx, n.domain, toward); err == nil {
			s.meet(ctx, doc.Nodes)
		}
	})
	if s.table.size() > before {
		s.exploreEvery = 0
	} else {
		s.exploreEvery = min(max(2*s.exploreEvery, time.Minute), time.Hour)
	}
	s.exploreAt = now.Add(s.exploreEvery)
}

// meet asks nodes it has not heard of, if the table has room for them.
func (s *Service) meet(ctx context.Context, told []NodeInfo) {
	var fresh []string
	for _, info := range told[:min(len(told), maxNodesPerAnswer)] {
		if domain, err := s.normalize(info.Domain); err == nil && domain != s.domain && s.table.wants(domain) {
			fresh = append(fresh, domain)
		}
	}
	parallel(fresh, lookupParallel, func(domain string) { s.ask(ctx, domain, s.table.self) })
}

// wants reports whether a node is unknown and would fit.
func (t *table) wants(domain string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.nodes[domain] != nil {
		return false
	}
	return len(t.bucket(domainKey(domain))) < t.room
}

func (t *table) size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.nodes)
}

func (t *table) has(domain string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.nodes[domain] != nil
}
