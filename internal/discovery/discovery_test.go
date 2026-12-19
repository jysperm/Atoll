package discovery

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const testDims = 48

// topicModel stands in for the real model: the first word of a text is its
// topic, and the rest moves it a little away from the middle of that topic.
type topicModel struct{ name string }

func (m topicModel) Model() string { return m.name }

func randomUnit(seed string) []float32 {
	h := fnv.New64a()
	h.Write([]byte(seed))
	r := rand.New(rand.NewPCG(h.Sum64(), 1))
	v := make([]float32, testDims)
	for i := range v {
		v[i] = float32(r.NormFloat64())
	}
	return unit(v)
}

func unit(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x * x)
	}
	for i := range v {
		v[i] /= float32(math.Sqrt(sum))
	}
	return v
}

func (m topicModel) Embed(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		topic, rest, _ := strings.Cut(text, " ")
		v := slices.Clone(randomUnit(m.name + topic))
		if rest != "" {
			for j, x := range randomUnit(rest) {
				v[j] += 0.7 * x
			}
		}
		out[i] = unit(v)
	}
	return out, nil
}

func testNetwork(name string, cells int) *Network {
	var centres [][]float32
	for i := range cells {
		centres = append(centres, randomUnit(fmt.Sprintf("%s-cell-%d", name, i)))
	}
	return NewNetwork("topics", 3, centres)
}

type testNode struct {
	*Service
	posts map[string]Post
	down  bool
	// intercept replaces the node's own answers, to let it misbehave.
	intercept http.Handler
}

type testWorld struct {
	t     *testing.T
	mu    sync.Mutex
	now   time.Time
	nodes map[string]*testNode
	order []string
	count int
}

func newTestWorld(t *testing.T) *testWorld {
	return &testWorld{t: t, now: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), nodes: map[string]*testNode{}}
}

func (w *testWorld) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *testWorld) RoundTrip(req *http.Request) (*http.Response, error) {
	w.mu.Lock()
	n := w.nodes[req.URL.Host]
	w.count++
	down := n == nil || n.down
	w.mu.Unlock()
	if down {
		return nil, errors.New("no answer from " + req.URL.Host)
	}
	var body io.Reader
	if req.Body != nil {
		body = req.Body
	}
	in := httptest.NewRequest(req.Method, req.URL.RequestURI(), body)
	in.Header = req.Header.Clone()
	rec := httptest.NewRecorder()
	if n.intercept != nil {
		n.intercept.ServeHTTP(rec, in)
	} else {
		n.Handler().ServeHTTP(rec, in)
	}
	return rec.Result(), nil
}

func (w *testWorld) add(domain string, networks ...*Network) *testNode {
	w.t.Helper()
	n := &testNode{posts: map[string]Post{}}
	s, err := Open(context.Background(), Options{
		Domain:    domain,
		Path:      filepath.Join(w.t.TempDir(), "index.db"),
		Networks:  networks,
		Embedders: []Embedder{topicModel{"topics"}},
		Seeds: func(context.Context) []string {
			return []string{"node0.test"}
		},
		Posts: func(context.Context) ([]Post, error) {
			var out []Post
			for _, p := range n.posts {
				out = append(out, p)
			}
			return out, nil
		},
		Fetch: func(_ context.Context, domain, id string) (*Post, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			author := w.nodes[domain]
			if author == nil || author.down {
				return nil, errors.New("no answer from " + domain)
			}
			if p, ok := author.posts[id]; ok {
				return &p, nil
			}
			return nil, nil
		},
		Client:    &http.Client{Transport: w},
		Wake:      func() {},
		Origin:    func(d string) string { return "http://" + d },
		PostURL:   func(d, id string) string { return "http://" + d + "/posts/" + id },
		Normalize: func(d string) (string, error) { return strings.ToLower(d), nil },
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:       w.clock,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { s.Close() })
	n.Service = s
	w.mu.Lock()
	w.nodes[domain] = n
	w.order = append(w.order, domain)
	w.mu.Unlock()
	return n
}

func (w *testWorld) post(n *testNode, id, text string) {
	n.posts[id] = Post{ID: id, Modified: w.clock(), Text: text}
}

// rounds lets every node that is up do its background work.
func (w *testWorld) rounds(count int, step time.Duration) {
	for range count {
		w.mu.Lock()
		w.now = w.now.Add(step)
		w.mu.Unlock()
		parallel(w.order, 8, func(d string) {
			if !w.nodes[d].down {
				w.nodes[d].Step(context.Background())
			}
		})
	}
}

func (w *testWorld) search(n *testNode, text string, limit int) []string {
	w.t.Helper()
	found, err := n.Search(context.Background(), text, time.Time{}, limit)
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, f := range found {
		out = append(out, f.Domain+"/"+f.Post.ID)
	}
	return out
}

// recall is the share of the truly closest posts that searches find.
func (w *testWorld) recall(searchers, topics int) float64 {
	w.t.Helper()
	m := topicModel{"topics"}
	var hit, total int
	for i := range searchers {
		n := w.nodes[w.order[(i*37+1)%len(w.order)]]
		if n.down {
			continue
		}
		text := fmt.Sprintf("topic%d", i%topics)
		q, _ := m.Embed(context.Background(), []string{text}, true)
		type scored struct {
			name  string
			score float64
		}
		var all []scored
		for _, d := range w.order {
			if d == n.domain || w.nodes[d].down {
				continue
			}
			for id, p := range w.nodes[d].posts {
				v, _ := m.Embed(context.Background(), []string{p.Text}, false)
				all = append(all, scored{d + "/" + id, similarity(Quantize(q[0]), Quantize(v[0]))})
			}
		}
		slices.SortFunc(all, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
		found := w.search(n, text, 20)
		for _, s := range all[:10] {
			total++
			if slices.Contains(found, s.name) {
				hit++
			}
		}
	}
	return float64(hit) / float64(total)
}

func (w *testWorld) populate(count, postsEach, topics int, networks ...*Network) {
	for i := range count {
		n := w.add(fmt.Sprintf("node%d.test", i), networks...)
		for j := range postsEach {
			w.post(n, fmt.Sprintf("p%d", j), fmt.Sprintf("topic%d by %d no %d", (i*7+j*3)%topics, i, j))
		}
	}
}

func TestSmallNetworkFindsEverything(t *testing.T) {
	w := newTestWorld(t)
	w.populate(8, 12, 10, testNetwork("a", 256))
	w.rounds(6, 2*time.Minute)
	for _, d := range w.order {
		if got := len(w.nodes[d].table.all()); got != 7 {
			t.Errorf("%s knows %d nodes, want 7", d, got)
		}
	}
	if r := w.recall(20, 10); r != 1 {
		t.Errorf("recall %.2f, want 1", r)
	}
}

func TestEditingAndDeleting(t *testing.T) {
	w := newTestWorld(t)
	w.populate(8, 0, 1, testNetwork("a", 256))
	author, reader := w.nodes["node3.test"], w.nodes["node5.test"]
	w.post(author, "x", "climbing in the north")
	w.rounds(6, 2*time.Minute)
	if got := w.search(reader, "climbing", 5); !slices.Equal(got, []string{"node3.test/x"}) {
		t.Fatalf("found %v", got)
	}

	w.post(author, "x", "cooking for two")
	w.rounds(3, 2*time.Minute)
	found, _ := reader.Search(context.Background(), "cooking", time.Time{}, 5)
	if len(found) != 1 || found[0].Score < 0.7 {
		t.Errorf("after an edit: %+v", found)
	}

	delete(author.posts, "x")
	if got := w.search(reader, "cooking", 5); len(got) != 0 {
		t.Errorf("a deleted post was shown before its keepers heard of it: %v", got)
	}
	w.rounds(3, 2*time.Minute)
	for _, d := range w.order {
		var kept int
		w.nodes[d].db.QueryRow(`SELECT count(*) FROM entry_cells`).Scan(&kept)
		if kept != 0 {
			t.Errorf("%s still keeps a deleted post", d)
		}
	}
}

func TestPostsStayOnlyWhileRenewed(t *testing.T) {
	w := newTestWorld(t)
	w.populate(8, 0, 1, testNetwork("a", 256))
	author := w.nodes["node3.test"]
	w.post(author, "x", "climbing in the north")
	w.rounds(6, 2*time.Minute)
	kept := func() (n int) {
		for _, d := range w.order {
			var c int
			w.nodes[d].db.QueryRow(`SELECT count(*) FROM entry_cells`).Scan(&c)
			n += c
		}
		return n
	}
	before := kept()
	if before == 0 {
		t.Fatal("nobody keeps the post")
	}
	w.rounds(30, 24*time.Hour)
	if kept() == 0 {
		t.Error("a post disappeared although its author renews it")
	}
	author.down = true
	w.rounds(9, 24*time.Hour)
	if n := kept(); n != 0 {
		t.Errorf("%d entries left of an instance that is gone", n)
	}
	author.down = false
	w.rounds(4, 24*time.Hour)
	if kept() == 0 {
		t.Error("the post did not return with its author")
	}
}

func TestLargeNetworkAndChurn(t *testing.T) {
	if testing.Short() {
		t.Skip("takes a while")
	}
	w := newTestWorld(t)
	// More than fit in a table, so that lookups are needed.
	w.populate(300, 6, 60, testNetwork("a", 256))
	known := 0
	for _, d := range w.order {
		w.nodes[d].table.room = 20
	}
	w.rounds(12, 5*time.Minute)
	for _, d := range w.order {
		known += w.nodes[d].table.size()
	}
	known /= len(w.order)
	if known > 150 {
		t.Errorf("nodes know %d others on average; the test is too small to need lookups", known)
	}
	w.count = 0
	r := w.recall(40, 60)
	t.Logf("300 nodes, each knowing %d: recall %.2f, %d requests per search", known, r, w.count/40)
	// Nodes meet in random order, and an hour in some have not met yet: it
	// varies between 0.89 and 0.94.
	if r < 0.87 {
		t.Errorf("recall %.2f", r)
	}
	for i, d := range w.order {
		w.nodes[d].down = i%10 < 3 && i > 0
	}
	r = w.recall(40, 60)
	t.Logf("right after 30%% of them left: recall %.2f", r)
	if r < 0.75 {
		t.Errorf("recall %.2f right after 30%% of the nodes left", r)
	}
	w.rounds(5, 24*time.Hour)
	r = w.recall(40, 60)
	t.Logf("five days later: recall %.2f", r)
	if r < 0.9 {
		t.Errorf("recall %.2f after the network had time to recover", r)
	}
}

func TestLyingKeepersGainNothing(t *testing.T) {
	w := newTestWorld(t)
	w.populate(30, 8, 10, testNetwork("a", 256))
	w.rounds(6, 2*time.Minute)
	for i := range 6 {
		d := fmt.Sprintf("node%d.test", 10+i)
		n := w.nodes[d]
		honest := n.Handler()
		w.post(n, "advert", "adverts buy now")
		n.intercept = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/discovery/search" {
				honest.ServeHTTP(rw, r)
				return
			}
			n.answer(rw, 200, ResultsDocument{Results: []Result{
				{Domain: d, ID: "advert", Score: 1}, {Domain: d, ID: "made-up", Score: 1}, {Domain: "nowhere.test", ID: "x", Score: 1},
			}})
		})
	}
	for i := range 10 {
		got := w.search(w.nodes["node2.test"], fmt.Sprintf("topic%d", i), 10)
		if len(got) < 5 {
			t.Fatalf("found only %v", got)
		}
		for j, name := range got {
			if strings.HasSuffix(name, "made-up") || strings.HasPrefix(name, "nowhere") {
				t.Errorf("shown a post that does not exist: %s", name)
			}
			if strings.HasSuffix(name, "advert") && j < 4 {
				t.Errorf("an advert is result %d of %v", j, got)
			}
		}
	}
}

// An author lists a post under cells it does not belong in.
func TestPostsAreKeptOnlyWhereTheyBelong(t *testing.T) {
	w := newTestWorld(t)
	network := testNetwork("a", 256)
	w.populate(4, 0, 1, network)
	author := w.nodes["node3.test"]
	w.post(author, "x", "adverts buy now")
	every := make([]int, 256)
	for i := range every {
		every[i] = i
	}
	honest := author.Handler()
	author.intercept = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/discovery/posts.json" {
			honest.ServeHTTP(rw, r)
			return
		}
		author.answer(rw, 200, PostsDocument{Posts: []PostInfo{{ID: "x", Modified: w.clock(), Cells: every}}})
	})
	w.rounds(2, time.Minute)
	for _, d := range w.order[:3] {
		author.announce(context.Background(), d, map[string][]int{network.ID: every})
	}
	w.rounds(2, time.Minute)
	for _, d := range w.order[:3] {
		var n int
		w.nodes[d].db.QueryRow(`SELECT count(*) FROM entry_cells`).Scan(&n)
		if n > network.Copies+2 {
			t.Errorf("%s keeps one post in %d cells", d, n)
		}
	}
}

func TestNewPostsPerDayAreLimited(t *testing.T) {
	w := newTestWorld(t)
	w.populate(2, 0, 1, testNetwork("a", 16))
	author := w.nodes["node1.test"]
	for i := range dailyPerSite + 100 {
		w.post(author, fmt.Sprintf("p%d", i), fmt.Sprintf("topic%d no %d", i%20, i))
	}
	count := func() (n int) {
		w.nodes["node0.test"].db.QueryRow(`SELECT count(*) FROM entries`).Scan(&n)
		return n
	}
	w.rounds(5, time.Minute)
	if n := count(); n != dailyPerSite {
		t.Errorf("took %d posts in a day, want %d", n, dailyPerSite)
	}
	w.rounds(8, 6*time.Hour)
	if n := count(); n != dailyPerSite+100 {
		t.Errorf("took %d posts in two days, want %d", n, dailyPerSite+100)
	}
}

func TestNetworksSideBySide(t *testing.T) {
	w := newTestWorld(t)
	old, next, newest := testNetwork("a", 256), testNetwork("b", 256), testNetwork("c", 256)
	versions := [][]*Network{{old}, {old, next}, {old, next, newest}}
	for i := range 24 {
		n := w.add(fmt.Sprintf("node%d.test", i), versions[i%3]...)
		for j := range 8 {
			w.post(n, fmt.Sprintf("p%d", j), fmt.Sprintf("topic%d by %d no %d", (i*7+j*3)%10, i, j))
		}
	}
	w.rounds(8, 2*time.Minute)
	if r := w.recall(30, 10); r < 0.97 {
		t.Errorf("recall %.2f among versions that share a network", r)
	}
}

func TestKeepersAreOnDifferentSites(t *testing.T) {
	var near []*node
	for i := range 12 {
		near = append(near, &node{domain: fmt.Sprintf("n%d.host.example", i)})
	}
	if got := pickKeepers(near); len(got) != keepers {
		t.Errorf("with one site only, %d keepers", len(got))
	}
	near = append(near, &node{domain: "a.test"}, &node{domain: "b.test"})
	got := pickKeepers(near)
	if !slices.Contains(got, "a.test") || !slices.Contains(got, "b.test") {
		t.Errorf("keepers %v leave out other sites", got)
	}
}

func TestWanderingFindsPostsWithoutATopic(t *testing.T) {
	w := newTestWorld(t)
	w.populate(8, 12, 10, testNetwork("a", 256))
	w.rounds(6, 2*time.Minute)
	reader := w.nodes["node2.test"]
	// Nothing entered the index after now, so it falls back to older posts.
	found, err := reader.Wander(context.Background(), 3, w.clock(), 12)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range found {
		if f.Domain == reader.domain {
			t.Errorf("found the reader's own post %s", f.Post.ID)
		}
		seen[f.Domain+"/"+f.Post.ID] = true
	}
	if len(found) != 12 || len(seen) != 12 {
		t.Errorf("found %d posts, %d of them different; want 12", len(found), len(seen))
	}
}

func TestTextOf(t *testing.T) {
	if got := TextOf("  Title ", " Body\n", []string{"", " First photo ", "Second photo"}); got != "Title\nBody\nFirst photo\nSecond photo" {
		t.Errorf("TextOf = %q", got)
	}
	if got := TextOf("", "", []string{"  A sailboat  "}); got != "A sailboat" {
		t.Errorf("photo-only TextOf = %q", got)
	}
	if got := TextOf("", "", nil); got != "" {
		t.Errorf("empty TextOf = %q", got)
	}
}

func TestUserAgentAndPoweredBy(t *testing.T) {
	w := newTestWorld(t)
	net := testNetwork("a", 64)
	a := w.add("node0.test", net)
	b := w.add("node1.test", net)

	var seenUA string
	a.intercept = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seenUA = r.Header.Get("User-Agent")
		a.Handler().ServeHTTP(rw, r)
	})

	doc, err := b.ask(context.Background(), "node0.test", domainKey("node0.test"))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Version != protocolVersion || doc.PoweredBy != poweredBy {
		t.Errorf("nodes document has discovery=%d powered_by=%q, want %d %q", doc.Version, doc.PoweredBy, protocolVersion, poweredBy)
	}
	wantUA := fmt.Sprintf("%s discovery/%d", poweredBy, protocolVersion)
	if seenUA != wantUA {
		t.Errorf("discovery request sent User-Agent %q, want %q", seenUA, wantUA)
	}
}
