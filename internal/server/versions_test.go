package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/config"
)

// What a later version of the protocol may send is shown as far as possible,
// and never taken for public.
func TestItemsFromALaterVersion(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	w.hosts["future.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/atoll":
			io.WriteString(rw, `{"atoll": 7, "domain": "future.test", "name": "Future"}`)
		case "/feed.json":
			io.WriteString(rw, `{"version": "https://jsonfeed.org/version/1.1", "title": "Future", "items": [
				{"id": "poll", "content_text": "Tea or coffee?", "date_published": "2026-12-12T08:00:00Z",
					"_atoll": {"type": "poll", "options": ["tea", "coffee"], "refs": [{"rel": "sequel", "url": "https://future.test/posts/x"}]}},
				{"id": "empty", "date_published": "2026-12-12T07:00:00Z", "_atoll": {"type": "wave"}},
				{"id": "recipe", "content_text": "Two eggs", "date_published": "2026-12-12T06:30:00Z", "_atoll": {"type": "x-recipe"}},
				{"id": "close", "content_text": "for close friends", "date_published": "2026-12-12T06:00:00Z", "_atoll": {"visibility": "close-friends"}}]}`)
		default:
			http.NotFound(rw, r)
		}
	})
	must[*app.Connection](t)(alice.app.Follow(ctx, "future.test", new(true)))
	w.settle()

	got := map[string]*app.Post{}
	for _, e := range must[*app.Timeline](t)(alice.app.Timeline(ctx, app.TimelineQuery{View: "chronological"})).Entries {
		got[e.Post.URL] = &e.Post.Post
	}
	poll, empty, close := got["https://future.test/posts/poll"], got["https://future.test/posts/empty"], got["https://future.test/posts/close"]
	if poll == nil || empty == nil || close == nil {
		t.Fatalf("not everything is on the timeline: %v", got)
	}
	if !poll.Unsupported || poll.Content != "Tea or coffee?" || !empty.Unsupported {
		t.Errorf("unknown types are shown as %+v and %+v", poll, empty)
	}
	if recipe := got["https://future.test/posts/recipe"]; recipe == nil || recipe.Unsupported {
		t.Errorf("a type of somebody's own is shown as %+v", recipe)
	}
	if close.Unsupported || close.Visibility != "restricted" {
		t.Errorf("an unknown visibility is shown as %+v", close)
	}
	if _, err := alice.app.CreatePost(ctx, app.PostInput{Type: "poll", Content: "x"}); err == nil {
		t.Error("a post of an unknown type was published")
	}
	if p := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Type: "x-recipe", Content: "x"})); p.Type != "x-recipe" {
		t.Errorf("published as %s", p.Type)
	}
}

func TestUpdateNotice(t *testing.T) {
	for _, c := range []struct{ running, latest, want string }{
		{"v0.1.0", "v0.2.0", "0.2.0"},
		{"v0.2.0", "v0.2.0", ""},
		{"v0.9.0", "v0.10.0", "0.10.0"},
		// A build made after the release.
		{"v0.2.1-0.20261214131948-d54b9d735ad1+dirty", "v0.2.0", ""},
		{"(devel)", "v0.2.0", ""},
		{"v0.1.0", "nightly", ""},
	} {
		w := &world{t: t, hosts: map[string]http.Handler{
			"api.github.com": http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				// As GitHub does once a repository has been renamed.
				if r.URL.Path != "/repositories/1/releases/latest" {
					http.Redirect(rw, r, "/repositories/1/releases/latest", http.StatusMovedPermanently)
					return
				}
				json.NewEncoder(rw).Encode(map[string]string{"tag_name": c.latest})
			}),
		}}
		a := must[*app.App](t)(app.Open(&config.Config{Domain: "alice.test", DataDir: t.TempDir()},
			app.Options{Transport: w, Logger: slog.New(slog.DiscardHandler), Version: c.running}))
		a.CheckRelease(ctx)
		if got := a.Update(); got != c.want {
			t.Errorf("running %s with %s released: offered %q, want %q", c.running, c.latest, got, c.want)
		}
		a.Close()
	}
}
