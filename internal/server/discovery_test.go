package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/discovery"
)

// topics is a stand-in for the language model: it knows a few words of each
// of a few topics.
type topics struct{}

var topicWords = [][]string{{"climb", "rock", "boulder"}, {"bread", "dough", "oven"}, {"sail", "boat", "harbour"}, {"piano", "chord", "melody"}}

func (topics) Model() string { return "topics" }

func (topics) Embed(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = make([]float32, len(topicWords)+1)
		out[i][len(topicWords)] = 0.1
		for t, words := range topicWords {
			for _, w := range words {
				out[i][t] += float32(strings.Count(strings.ToLower(text), w))
			}
		}
	}
	return out, nil
}

// slowTopics has to be downloaded, which fails the first time.
type slowTopics struct {
	topics
	attempts int
}

func (m *slowTopics) Ready() bool       { return m.attempts > 1 }
func (m *slowTopics) Progress() float64 { return float64(min(m.attempts, 2)) / 2 }
func (m *slowTopics) Download(context.Context) error {
	if m.attempts++; m.attempts == 1 {
		return errors.New("no route to host")
	}
	return nil
}

// enableDiscovery reopens the instances with the stand-in and turns
// discovery on, with the first as the seed of the others.
func (w *world) enableDiscovery(names ...string) {
	w.t.Helper()
	w.enableDiscoveryWith(topics{}, names...)
}

func (w *world) enableDiscoveryWith(model discovery.Embedder, names ...string) {
	w.t.Helper()
	var cells [][]float32
	for i := range topicWords {
		c := make([]float32, len(topicWords)+1)
		c[i] = 1
		cells = append(cells, c)
	}
	network := discovery.NewNetwork("topics", 2, cells)
	for _, name := range names {
		in := w.get(name)
		cfg := in.app.Config()
		cfg.Seeds = []string{names[0] + ".test"}
		check(w.t, in.app.Close())
		quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
		in.app = must[*app.App](w.t)(app.Open(cfg, app.Options{Transport: w, Logger: quiet, Now: w.clock,
			DiscoveryModel: model, DiscoveryNetworks: []*discovery.Network{network}}))
		w.t.Cleanup(func() { in.app.Close() })
		in.srv = must[*Server](w.t)(New(in.app, testIndex, quiet))
		in.handler = in.srv.Handler()
		w.mu.Lock()
		w.hosts[in.domain] = in.handler
		w.mu.Unlock()
		must[*app.DiscoveryState](w.t)(in.app.SetDiscovery(ctx, true))
	}
}

func (w *world) stepDiscovery(rounds int, names ...string) {
	for range rounds {
		for _, name := range names {
			w.get(name).app.StepDiscovery(ctx)
		}
		w.advance(time.Minute)
	}
}

func discover(t *testing.T, in *instance, query string) []string {
	t.Helper()
	found := must[*app.Discovered](t)(in.app.Discover(ctx, app.DiscoverQuery{Query: query}))
	var texts []string
	for _, p := range found.Posts {
		texts = append(texts, p.Content)
	}
	return texts
}

func TestDiscovery(t *testing.T) {
	names := []string{"alice", "bob", "carol", "dave"}
	w := newWorld(t, names...)
	w.enableDiscovery(names...)
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "A new boulder problem on the rock"}))
	photo := must[*app.Media](t)(bob.app.SaveMedia(ctx, strings.NewReader("\x89PNG\r\n\x1a\n rest of the file"), "Sailing boat in the harbour"))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "Saturday", Media: []string{photo.ID}}))
	must[*app.Post](t)(carol.app.CreatePost(ctx, app.PostInput{Content: "My dough never rises"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Who may know that I climb?", Audience: "following"}))
	must[*app.OwnReaction](t)(bob.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: "🔥"}))
	w.stepDiscovery(6, names...)

	// Dave follows nobody and has never heard of Alice.
	got := discover(t, dave, "where to climb")
	if len(got) == 0 || got[0] != post.Content {
		t.Fatalf("searching for climbing found %q", got)
	}
	if p := must[*app.Discovered](t)(dave.app.Discover(ctx, app.DiscoverQuery{Query: "rock"})).Posts[0]; p.Score < 0.9 || p.Match != "close" {
		t.Errorf("the climbing post scored %v, %q", p.Score, p.Match)
	}
	if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "may know") }) {
		t.Errorf("a restricted post can be found: %q", got)
	}
	found := must[*app.Discovered](t)(dave.app.Discover(ctx, app.DiscoverQuery{Query: "a boat", Limit: 1}))
	if p := found.Posts[0]; p.Content != "Saturday" || p.Author.Domain != "bob.test" || len(p.Media) != 1 || p.Media[0].Alt != "Sailing boat in the harbour" {
		t.Errorf("searching for boats found %+v", p.Post)
	}
	// A small network has every public post near any topic.
	random := must[*app.Discovered](t)(dave.app.Discover(ctx, app.DiscoverQuery{Random: true}))
	if len(random.Posts) != 3 || random.Posts[0].Match != "" || random.Posts[0].Score != 0 {
		t.Errorf("at random: %+v", random.Posts)
	}
	if _, err := dave.app.Discover(ctx, app.DiscoverQuery{Random: true, Query: "rock"}); err == nil {
		t.Error("random took a query")
	}
	// What was found is not on the timeline, but can be opened.
	if texts := timelineTexts(t, dave, app.TimelineQuery{}); len(texts) != 0 {
		t.Errorf("the timeline shows what was found: %q", texts)
	}

	must[*app.Thread](t)(dave.app.Thread(ctx, post.URL))
	// Reading posts for the index and for searches is anonymous.
	reach := must[*app.PostInsights](t)(alice.app.PostInsights(ctx, post.URL)).Reach
	if *reach.Visitors != 2 || reach.Requests <= 2 {
		t.Errorf("reach = %d visitors, %d requests; want Bob, who reacted, and Dave, who opened it", *reach.Visitors, reach.Requests)
	}

	// An edit moves a post; a deletion takes it out.
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: new("A chord and a melody")}))
	w.stepDiscovery(3, names...)
	if got := discover(t, dave, "piano"); len(got) == 0 || got[0] != "A chord and a melody" {
		t.Errorf("searching for the edited post found %q", got)
	}
	check(t, alice.app.DeletePost(ctx, post.URL))
	w.stepDiscovery(3, names...)
	if got := discover(t, dave, "piano"); slices.Contains(got, "A chord and a melody") {
		t.Errorf("a deleted post can be found: %q", got)
	}
}

// The model is downloaded even if there is nothing to index yet.
func TestDiscoveryDownload(t *testing.T) {
	w := newWorld(t, "alice")
	w.enableDiscoveryWith(&slowTopics{}, "alice")
	alice := w.get("alice").app
	w.stepDiscovery(1, "alice")
	if st := must[*app.DiscoveryState](t)(alice.Discovery(ctx)); st.Ready || st.Progress != 0.5 || st.Problem != "no route to host" {
		t.Errorf("after a failure: %+v", st)
	}
	w.stepDiscovery(1, "alice")
	if st := must[*app.DiscoveryState](t)(alice.Discovery(ctx)); !st.Ready || st.Progress != 1 || st.Problem != "" {
		t.Errorf("after the second attempt: %+v", st)
	}
}

func TestDiscoverySwitch(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	nodes := "https://alice.test/discovery/nodes.json?near=" + strings.Repeat("0", 64)
	if res := w.fetch("GET", nodes, "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("while off, the index answered %d", res.StatusCode)
	}
	if _, err := alice.app.Discover(ctx, app.DiscoverQuery{Query: "x"}); err == nil {
		t.Error("searching worked while discovery is off")
	}
	w.enableDiscovery("alice", "bob")
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "bread"}))
	w.stepDiscovery(4, "alice", "bob")
	if res := w.fetch("GET", nodes, "", ""); res.StatusCode != http.StatusOK {
		t.Errorf("while on, the index answered %d", res.StatusCode)
	}
	if st := must[*app.DiscoveryState](t)(alice.app.Discovery(ctx)); !st.Enabled || !st.Ready || st.Instances != 1 || st.Own != 1 {
		t.Errorf("state = %+v", st)
	}
	if st := must[*app.DiscoveryState](t)(w.get("bob").app.Discovery(ctx)); st.Kept != 1 {
		t.Errorf("bob's state = %+v", st)
	}

	if st := must[*app.DiscoveryState](t)(alice.app.SetDiscovery(ctx, false)); !reflect.DeepEqual(*st, app.DiscoveryState{}) {
		t.Errorf("state after turning off = %+v", st)
	}
	alice.app.StepDiscovery(ctx)
	if res := w.fetch("GET", nodes, "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("after turning off, the index answered %d", res.StatusCode)
	}
	if st := must[*app.DiscoveryState](t)(alice.app.SetDiscovery(ctx, true)); st.Instances != 1 || st.Own != 1 {
		t.Errorf("state after turning on again = %+v", st)
	}
}

// A post found in a public group the reader is not in shows the group's name.
func TestDiscoveredGroupPostsShowTheirGroup(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	w.enableDiscovery("alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "crag", Name: "Crag days", Visibility: "public"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Who is up for the rock on Sunday?", Group: group.URL}))
	w.stepDiscovery(4, "alice", "bob")

	found := must[*app.Discovered](t)(bob.app.Discover(ctx, app.DiscoverQuery{Query: "climbing"}))
	if len(found.Posts) != 1 || found.Posts[0].Group == nil || found.Posts[0].Group.Name != "Crag days" {
		t.Fatalf("found %+v", found.Posts)
	}
	// Bob is not a member for knowing its name.
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "" || g.Name != "Crag days" {
		t.Errorf("the group is %+v", g)
	}
	if list := must[[]*app.Group](t)(bob.app.Groups(ctx)); len(list) != 0 {
		t.Errorf("bob's groups: %+v", list)
	}
}
