package app

import (
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jysperm/Atoll/internal/discovery"
	"github.com/jysperm/Atoll/internal/embed"
	"github.com/jysperm/Atoll/internal/wire"
)

// Discovery finds public posts by what they are about, anywhere in the
// network. The work is done by package discovery; this connects it to the
// instance's posts and to the owner's switch.

const discoveryKey = "discovery"

type runningDiscovery struct {
	service *discovery.Service
	model   discovery.Embedder
	// problem is why the model could not be downloaded, if so.
	problem atomic.Pointer[string]

	ctx    context.Context
	cancel context.CancelFunc
	// using counts what still works with the service.
	using sync.WaitGroup
}

func (a *App) discoveryDir() string { return filepath.Join(a.cfg.DataDir, "discovery") }

func (a *App) startDiscovery(ctx context.Context) error {
	a.discoveryMu.Lock()
	defer a.discoveryMu.Unlock()
	if a.discovery != nil {
		return nil
	}
	if err := os.MkdirAll(a.discoveryDir(), 0o700); err != nil {
		return err
	}
	networks, model := a.discoveryNetworks, a.discoveryModel
	if model == nil {
		var err error
		if networks, err = discovery.Networks(); err != nil {
			return err
		}
		// The model is large: no time limit for getting it. Half of the cores
		// leave room for serving the site.
		client := &http.Client{Transport: a.http.Transport}
		model = embed.NewE5(filepath.Join(a.discoveryDir(), "models"), client, min(4, (runtime.NumCPU()+1)/2))
	}
	service, err := discovery.Open(ctx, discovery.Options{
		Domain:    a.cfg.Domain,
		Path:      filepath.Join(a.discoveryDir(), "index.db"),
		Networks:  networks,
		Embedders: []discovery.Embedder{model},
		Seeds:     a.discoverySeeds,
		Posts:     a.discoveryPosts,
		Fetch:     a.discoveryFetch,
		Client:    a.http,
		Origin:    a.origin,
		PostURL:   a.itemURLAt,
		Normalize: a.NormalizeDomain,
		Wake:      func() { wake(a.wakeDiscovery) },
		Logger:    a.log,
		Now:       a.now,
	})
	if err != nil {
		return err
	}
	a.discovery = &runningDiscovery{service: service, model: model}
	a.discovery.ctx, a.discovery.cancel = context.WithCancel(context.Background())
	return nil
}

func (a *App) stopDiscovery() error {
	a.discoveryMu.Lock()
	defer a.discoveryMu.Unlock()
	d := a.discovery
	if d == nil {
		return nil
	}
	a.discovery = nil
	d.cancel()
	d.using.Wait()
	if closer, ok := d.model.(interface{ Close() error }); ok {
		closer.Close()
	}
	return d.service.Close()
}

// useDiscovery returns discovery for use until done is called, or nil while it
// is off. The context ends when it is turned off.
func (a *App) useDiscovery(ctx context.Context) (d *runningDiscovery, inner context.Context, done func()) {
	a.discoveryMu.Lock()
	defer a.discoveryMu.Unlock()
	d = a.discovery
	if d == nil {
		return nil, ctx, func() {}
	}
	d.using.Add(1)
	inner, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(d.ctx, cancel)
	return d, inner, func() {
		stop()
		cancel()
		d.using.Done()
	}
}

// downloaded is a model that has to be fetched before its first use.
type downloaded interface {
	Ready() bool
	Progress() float64
	Download(context.Context) error
}

func (a *App) logNetworks(ctx context.Context) {
	d, _, done := a.useDiscovery(ctx)
	defer done()
	if d != nil {
		a.log.Info("taking part in discovery", "networks", d.service.Networks)
	}
}

// StepDiscovery does the background work of discovery that is due. The model
// comes first: without it the instance can neither search nor keep anything.
func (a *App) StepDiscovery(ctx context.Context) {
	if d, ctx, done := a.useDiscovery(ctx); d != nil {
		defer done()
		if m, ok := d.model.(downloaded); ok && !m.Ready() {
			err := m.Download(ctx)
			if err != nil {
				if ctx.Err() == nil {
					a.log.Warn("download the discovery model", "error", err)
					problem := err.Error()
					d.problem.Store(&problem)
				}
				return
			}
			d.problem.Store(nil)
		}
		d.service.Step(ctx)
	}
}

// ServeDiscovery answers what other instances ask of this one's part of the index.
func (a *App) ServeDiscovery(w http.ResponseWriter, r *http.Request) bool {
	d, ctx, done := a.useDiscovery(r.Context())
	defer done()
	if d == nil {
		return false
	}
	d.service.Handler().ServeHTTP(w, r.WithContext(ctx))
	return true
}

func (a *App) discoverySeeds(ctx context.Context) []string {
	seeds := append([]string{}, a.cfg.Seeds...)
	err := a.each(ctx, `SELECT domain FROM follows UNION SELECT domain FROM followers`, nil, func(s scanner) error {
		var domain string
		if err := s.Scan(&domain); err != nil {
			return err
		}
		seeds = append(seeds, domain)
		return nil
	})
	if err != nil {
		a.log.Warn("listing instances to find others through", "error", err)
	}
	return seeds
}

// discoveryPosts lists what the owner has in the index: everything they published
// for anyone to see. Reactions, follows and the like are not listed posts.
func (a *App) discoveryPosts(ctx context.Context) ([]discovery.Post, error) {
	type row struct {
		id, title, content string
		modified           int64
	}
	var rows []row
	err := a.each(ctx, `
		SELECT id, title, content, modified_at FROM items
		WHERE audience = 'public' AND listed = 1 AND deleted_at IS NULL ORDER BY published_at DESC`, nil, func(s scanner) error {
		var r row
		if err := s.Scan(&r.id, &r.title, &r.content, &r.modified); err != nil {
			return err
		}
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	alts := map[string][]string{}
	err = a.each(ctx, `
		SELECT im.item_id, m.alt
		FROM item_media im
		JOIN items i ON i.id = im.item_id
		JOIN media m ON m.id = im.media_id
		WHERE i.audience = 'public' AND i.listed = 1 AND i.deleted_at IS NULL AND m.alt != ''
		ORDER BY im.item_id, im.position`, nil, func(s scanner) error {
		var id, alt string
		if err := s.Scan(&id, &alt); err != nil {
			return err
		}
		alts[id] = append(alts[id], alt)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var posts []discovery.Post
	for _, r := range rows {
		if text := discovery.TextOf(r.title, r.content, alts[r.id]); text != "" {
			posts = append(posts, discovery.Post{ID: r.id, Modified: time.UnixMilli(r.modified), Text: text})
		}
	}
	return posts, nil
}

// discoveryFetch reads a post as anyone can, because what is in the index must be
// what everyone can see. It stores nothing: most of what an instance keeps for
// others its owner never sees.
func (a *App) discoveryFetch(ctx context.Context, domain, id string) (*discovery.Post, error) {
	if !itemIDPattern.MatchString(id) {
		return nil, nil
	}
	item := &wire.Item{}
	if a.isSelf(domain) {
		var err error
		if item, err = a.Item(ctx, id, ""); errors.Is(err, ErrNotFound) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	} else {
		status, err := a.getJSON(ctx, a.itemURLAt(domain, id)+".json", false, item)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			return nil, nil
		}
		if status != http.StatusOK {
			return nil, &Error{Status: http.StatusBadGateway, Message: domain + " did not answer"}
		}
	}
	meta := item.Meta()
	if item.ID != id || meta.Deleted || meta.Restricted() || meta.Type == typeReaction || meta.Type == typeFollow {
		return nil, nil
	}
	content := ""
	if item.ContentText != nil {
		content = *item.ContentText
	}
	modified := item.DateModified
	if modified == "" {
		modified = item.DatePublished
	}
	var alts []string
	for _, at := range item.Attachments {
		if at.Title != "" {
			alts = append(alts, at.Title)
		}
	}
	return &discovery.Post{ID: id, Modified: time.UnixMilli(wire.ParseTime(modified)),
		Text: discovery.TextOf(item.Title, content, alts), Source: item}, nil
}

// --- The owner's side ---

// DiscoveryNetwork describes a network of the index, for people to compare.
type DiscoveryNetwork struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Cells   int    `json:"cells"`
	Trained string `json:"trained" jsonschema:"the month its cells are from"`
}

type DiscoveryState struct {
	Enabled bool `json:"enabled"`
	// Ready is false while the model is being downloaded.
	Ready bool `json:"ready" jsonschema:"whether searching works yet; after turning on, a model has to be downloaded first"`
	// Progress and Problem are about the download.
	Progress  float64            `json:"progress" jsonschema:"how much of the model has been downloaded, from 0 to 1"`
	Problem   string             `json:"problem,omitempty" jsonschema:"why the last attempt to download the model failed; it is tried again every minute"`
	Instances int                `json:"instances" jsonschema:"how many other instances taking part are known"`
	Apart     int                `json:"apart,omitempty" jsonschema:"how many more take part with another version of the index, so that neither finds the other's posts; when there are no instances but these, updating Atoll should help"`
	Own       int                `json:"own" jsonschema:"how many of the owner's posts are in the index"`
	Kept      int                `json:"kept" jsonschema:"how many posts this instance keeps in the index for others"`
	Networks  []DiscoveryNetwork `json:"networks,omitempty" jsonschema:"the versions of the index this instance takes part in, the newest first; instances find each other's posts if they have one in common"`
}

func (a *App) Discovery(ctx context.Context) (*DiscoveryState, error) {
	d, ctx, done := a.useDiscovery(ctx)
	defer done()
	if d == nil {
		return &DiscoveryState{}, nil
	}
	stats, err := d.service.Stats(ctx)
	if err != nil {
		return nil, err
	}
	st := &DiscoveryState{Enabled: true, Ready: true, Progress: 1, Instances: stats.Nodes, Apart: stats.Apart, Own: stats.Own, Kept: stats.Kept}
	for _, n := range d.service.Networks {
		st.Networks = append(st.Networks, DiscoveryNetwork{ID: n.ID, Model: n.Model, Cells: len(n.Cells), Trained: n.Trained})
	}
	if m, ok := d.model.(downloaded); ok && !m.Ready() {
		st.Ready, st.Progress = false, m.Progress()
		if p := d.problem.Load(); p != nil {
			st.Problem = *p
		}
	}
	return st, nil
}

func (d *runningDiscovery) ready() bool {
	m, ok := d.model.(downloaded)
	return !ok || m.Ready()
}

// SetDiscovery turns discovery on or off. The model and the index stay on
// disk, so turning it on again costs nothing; what is out of date by then
// expires as usual.
func (a *App) SetDiscovery(ctx context.Context, enabled bool) (*DiscoveryState, error) {
	value := ""
	if enabled {
		value = "1"
	}
	if err := a.setSetting(ctx, discoveryKey, value); err != nil {
		return nil, err
	}
	if enabled {
		if err := a.startDiscovery(ctx); err != nil {
			return nil, err
		}
		a.logNetworks(ctx)
		wake(a.wakeDiscovery)
	} else if err := a.stopDiscovery(); err != nil {
		return nil, err
	}
	return a.Discovery(ctx)
}

type DiscoverQuery struct {
	Query  string `json:"query,omitempty" jsonschema:"what to find posts about, in any language: a topic, a question or a description. Posts are matched by meaning, not by words."`
	Random bool   `json:"random,omitempty" jsonschema:"instead of a query, posts on a few topics picked at random, recent ones first, to look around. Different each time."`
	Since  string `json:"since,omitempty" jsonschema:"only posts that entered the index after this RFC 3339 time, for following a topic"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many posts, 20 by default, at most 50"`
}

type Discovered struct {
	Posts []DiscoveredPost `json:"posts" jsonschema:"the closest first. There is always a closest post, so when little is about the query the last ones are not: see match. At random, a topic's posts alternate with the others'."`
}

type DiscoveredPost struct {
	*ListedPost
	Score float64 `json:"score,omitempty" jsonschema:"the cosine of the query's and the post's vectors, not at random. With this model unrelated texts score about 0.75 and close matches over 0.87."`
	Match string  `json:"match,omitempty" jsonschema:"close, related or loose: how well the post fits the query, from its score; not at random"`
}

const (
	// Topics a random look around takes posts from, and how recent posts have
	// to be to come first.
	wanderTopics = 3
	wanderRecent = 14 * 24 * time.Hour
)

// matchOf puts a score into words. The bounds are from retrieval benchmarks
// with social posts mixed in: posts that answer a query mostly score 0.80 to
// 0.93, the best of unrelated ones 0.79 to 0.87.
func matchOf(score float64) string {
	switch {
	case score >= 0.87:
		return "close"
	case score >= 0.84:
		return "related"
	}
	return "loose"
}

func (a *App) Discover(ctx context.Context, q DiscoverQuery) (*Discovered, error) {
	query := strings.TrimSpace(q.Query)
	switch {
	case q.Random && (query != "" || q.Since != ""):
		return nil, invalid("random takes neither a query nor since")
	case !q.Random && query == "":
		return nil, invalid("say what to look for in 'query', or ask for random posts")
	}
	var since time.Time
	if q.Since != "" {
		var err error
		if since, err = time.Parse(time.RFC3339, q.Since); err != nil {
			return nil, invalid("since must be an RFC 3339 time, such as 2024-05-01T12:00:00Z")
		}
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	d, ctx, done := a.useDiscovery(ctx)
	defer done()
	if d == nil {
		return nil, &Error{Status: http.StatusConflict, Message: "discovery is off; the owner can turn it on in the settings"}
	}
	if !d.ready() {
		return nil, &Error{Status: http.StatusServiceUnavailable, Message: "discovery is still being set up; try again in a few minutes"}
	}
	var found []discovery.Found
	var err error
	if q.Random {
		found, err = d.service.Wander(ctx, wanderTopics, a.now().Add(-wanderRecent), q.Limit)
	} else {
		found, err = d.service.Search(ctx, discovery.TextOf("", query, nil), since, q.Limit)
	}
	if err != nil {
		return nil, err
	}

	// What was found becomes a copy like any other, so that it can be opened,
	// replied to and reacted to.
	var authors sync.WaitGroup
	asked := map[string]bool{}
	var groups []string
	ids := make([]string, 0, len(found))
	scores := map[string]float64{}
	for _, f := range found {
		ids = append(ids, a.itemURLAt(f.Domain, f.Post.ID))
		scores[ids[len(ids)-1]] = f.Score
		if a.isSelf(f.Domain) {
			continue
		}
		item := f.Post.Source.(*wire.Item)
		if err := a.storeRemoteItem(ctx, f.Domain, item, false, nil); err != nil {
			return nil, err
		}
		if item.Atoll != nil && item.Atoll.Group != "" && !slices.Contains(groups, item.Atoll.Group) {
			groups = append(groups, item.Atoll.Group)
		}
		if !asked[f.Domain] {
			asked[f.Domain] = true
			authors.Go(func() { a.peer(ctx, f.Domain, peerDocMaxAge) })
		}
	}
	authors.Go(func() { a.learnGroups(ctx, groups) })
	authors.Wait()
	byID, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := &Discovered{Posts: []DiscoveredPost{}}
	var listed []*ListedPost
	for _, id := range ids {
		if p := byID[id]; p != nil && !p.Deleted {
			l := &ListedPost{Post: *p}
			listed = append(listed, l)
			post := DiscoveredPost{ListedPost: l}
			if !q.Random {
				post.Score, post.Match = math.Round(scores[id]*1000)/1000, matchOf(scores[id])
			}
			out.Posts = append(out.Posts, post)
		}
	}
	return out, a.attachParents(ctx, listed)
}
