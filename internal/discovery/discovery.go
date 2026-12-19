// Package discovery finds posts by meaning, without a central service, as
// specified in DISCOVERY.md. It is a distributed hash table: the space of
// meanings is divided into cells, and each cell is kept by the few instances
// whose names hash closest to its number.
//
// Nothing in it is signed. An instance lists its own posts on its own domain;
// whoever keeps them, or finds them, reads them there.
package discovery

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	renewEvery = 3 * 24 * time.Hour
	expireIn   = 7 * 24 * time.Hour

	maxAnswerSize     = 4 << 20
	maxNodesPerAnswer = 40
)

var userAgent = fmt.Sprintf("%s discovery/%d", poweredBy, protocolVersion)

// Post is a public post. Its author's instance is the authority on it.
type Post struct {
	ID       string
	Modified time.Time
	// Text is what is embedded; see TextOf.
	Text string
	// Source is for Fetch to keep what it read, for whoever gets it from Search.
	Source any
}

// TextOf puts together the text a post is found by. Everyone has to do this
// the same way, so DISCOVERY.md specifies it.
func TextOf(title, content string, mediaAlt []string) string {
	var parts []string
	add := func(p string) {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	add(title)
	add(content)
	for _, alt := range mediaAlt {
		add(alt)
	}
	r := []rune(strings.Join(parts, "\n"))
	return string(r[:min(maxTextLength, len(r))])
}

// maxTextLength bounds the work a post causes its keepers. What a post is
// about shows well before this.
const maxTextLength = 1000

// Embedder turns text into vectors. A query is embedded differently from a post.
type Embedder interface {
	Model() string
	Embed(ctx context.Context, texts []string, query bool) ([][]float32, error)
}

type Options struct {
	Domain string
	// Path of the index's database.
	Path      string
	Networks  []*Network
	Embedders []Embedder
	// Seeds are the domains to start from while no other instance is known.
	Seeds func(ctx context.Context) []string

	// Posts lists the owner's public posts.
	Posts func(ctx context.Context) ([]Post, error)
	// Fetch reads a public post from its author's domain, or returns nil when
	// there is none.
	Fetch func(ctx context.Context, domain, id string) (*Post, error)

	Client    *http.Client
	Origin    func(domain string) string
	PostURL   func(domain, id string) string
	Normalize func(domain string) (string, error)
	// Wake asks for a Step without waiting for the next regular one.
	Wake   func()
	Logger *slog.Logger
	Now    func() time.Time
}

type Service struct {
	Options
	domain       string
	db           *sql.DB
	embedders    map[string]Embedder
	table        *table
	joinedAt     time.Time
	exploreAt    time.Time
	exploreEvery time.Duration
	entered      bool
	// checkedVersion is the state of the table checkKeepers last looked at.
	checkedVersion int

	lookupMu sync.Mutex
	lookups  map[string]cachedNodes
	// strangers announced themselves and have not been asked yet; see greet.
	strangers []string
}

func Open(ctx context.Context, o Options) (*Service, error) {
	s := &Service{
		Options:   o,
		domain:    o.Domain,
		embedders: map[string]Embedder{},
		table:     &table{self: domainKey(o.Domain), nodes: map[string]*node{}, room: bucketSize},
		lookups:   map[string]cachedNodes{},
	}
	for _, e := range o.Embedders {
		s.embedders[e.Model()] = e
	}
	for _, n := range o.Networks {
		if s.embedders[n.Model] == nil {
			return nil, fmt.Errorf("network %s needs the model %s", n.ID, n.Model)
		}
	}
	var err error
	if s.db, err = openStore(o.Path); err != nil {
		return nil, err
	}
	if err := s.loadNodes(ctx); err != nil {
		s.db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) Close() error { return s.db.Close() }

func (s *Service) now() time.Time { return s.Now() }

func (s *Service) normalize(domain string) (string, error) { return s.Normalize(domain) }

func (s *Service) seeds(ctx context.Context) []string { return s.Seeds(ctx) }

func (s *Service) network(id string) *Network {
	i := slices.IndexFunc(s.Networks, func(n *Network) bool { return n.ID == id })
	if i < 0 {
		return nil
	}
	return s.Networks[i]
}

func (s *Service) networkIDs() []string {
	ids := make([]string, len(s.Networks))
	for i, n := range s.Networks {
		ids[i] = n.ID
	}
	return ids
}

// cleanNetworks bounds what another instance says about itself.
func cleanNetworks(ids []string) []string {
	var out []string
	for _, id := range ids {
		if len(id) <= 64 && !strings.ContainsAny(id, " \t\r\n") && len(out) < 16 {
			out = append(out, id)
		}
	}
	return out
}

// Step does whatever is due of the background work. It is meant to be called
// every minute, and does a limited amount at a time.
func (s *Service) Step(ctx context.Context) {
	s.maintainNodes(ctx)
	if err := s.indexOwn(ctx); err != nil {
		s.warn("index own posts", err)
	}
	if err := s.publish(ctx); err != nil {
		s.warn("announce posts", err)
	}
	if err := s.read(ctx); err != nil {
		s.warn("read announced posts", err)
	}
	s.expire(ctx)
}

func (s *Service) warn(what string, err error) {
	if !errors.Is(err, context.Canceled) {
		s.Logger.Warn("discovery: "+what, "error", err)
	}
}

func (s *Service) exec(ctx context.Context, query string, args ...any) {
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		s.warn("store", err)
	}
}

func (s *Service) get(ctx context.Context, domain, path string, out any) error {
	return s.exchange(ctx, http.MethodGet, domain, path, nil, out)
}

func (s *Service) exchange(ctx context.Context, method, domain, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.Origin(domain)+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s answered %d", domain, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxAnswerSize {
		return fmt.Errorf("%s: the answer is too large", domain)
	}
	return json.Unmarshal(data, out)
}

func parallel[T any](values []T, limit int, fn func(T)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, limit)
	for _, v := range values {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			fn(v)
		}()
	}
	wg.Wait()
}

type Stats struct {
	// Nodes are the other instances known to take part and answering. Apart
	// are those that share no network with this one, so that neither finds the
	// other's posts: one of the two is out of date.
	Nodes, Apart int
	// Own counts the owner's posts in the index, Kept those of others here.
	Own, Kept int
}

func (s *Service) Stats(ctx context.Context) (*Stats, error) {
	st := &Stats{}
	for _, n := range s.table.closest(s.table.self, "", bucketSize*256) {
		if slices.ContainsFunc(n.networks, func(id string) bool { return s.network(id) != nil }) {
			st.Nodes++
		} else {
			st.Apart++
		}
	}
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(DISTINCT id) FROM own), (SELECT count(DISTINCT url) FROM entries)`).Scan(&st.Own, &st.Kept)
	return st, err
}
