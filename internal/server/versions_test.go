package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/config"
	"github.com/jysperm/Atoll/internal/wire"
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
				if got := r.Header.Get("User-Agent"); got != "Atoll (jysperm/Atoll)" {
					t.Errorf("release check sent User-Agent %q", got)
				}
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

func TestUserAgentAndPoweredBy(t *testing.T) {
	const wantImpl = "Atoll (jysperm/Atoll)"
	wantProtocol := fmt.Sprintf("%s protocol/%d", wantImpl, wire.Version)

	w := newWorld(t, "alice")
	alice := w.get("alice")

	var doc wire.Instance
	res := w.fetch("GET", "https://alice.test/.well-known/atoll", "", "")
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if doc.Atoll != wire.Version || doc.PoweredBy != wantImpl {
		t.Errorf("instance document has atoll=%d powered_by=%q, want %d %q", doc.Atoll, doc.PoweredBy, wire.Version, wantImpl)
	}

	var mu sync.Mutex
	seen := map[string]string{}
	record := func(key string, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen[key] = r.Header.Get("User-Agent")
	}

	w.hosts["peer.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		record("peer:"+r.URL.Path, r)
		switch r.URL.Path {
		case "/.well-known/atoll":
			json.NewEncoder(rw).Encode(wire.Instance{Atoll: wire.Version, Domain: "peer.test", Name: "Peer"})
		case "/feed.json":
			json.NewEncoder(rw).Encode(wire.Feed{Version: wire.JSONFeedVersion, Title: "Peer"})
		case "/webmention":
			rw.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(rw, r)
		}
	})
	w.hosts["outside.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		record("outside:"+r.URL.Path, r)
		switch r.URL.Path {
		case "/.well-known/atoll":
			http.NotFound(rw, r)
		case "/article":
			rw.Header().Set("Content-Type", "text/html")
			rw.Header().Set("Link", `<https://outside.test/wm>; rel="webmention"`)
			io.WriteString(rw, `<html><body>hello</body></html>`)
		case "/wm":
			rw.WriteHeader(http.StatusAccepted)
		case "/meta.json":
			io.WriteString(rw, `{}`)
		default:
			http.NotFound(rw, r)
		}
	})

	must[*app.Connection](t)(alice.app.Follow(ctx, "peer.test", nil))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "referencing outside",
		Refs:    []wire.Ref{{Rel: wire.RelReply, URL: "https://outside.test/article"}},
	}))
	w.settle()

	var meta map[string]any
	if err := alice.app.FetchJSON(ctx, "https://outside.test/meta.json", &meta); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"peer:/.well-known/atoll", "peer:/feed.json", "peer:/webmention", "outside:/.well-known/atoll"} {
		if got := seen[key]; got != wantProtocol {
			t.Errorf("%s saw User-Agent %q, want %q", key, got, wantProtocol)
		}
	}
	for _, key := range []string{"outside:/article", "outside:/wm", "outside:/meta.json"} {
		if got := seen[key]; got != wantImpl {
			t.Errorf("%s saw User-Agent %q, want %q", key, got, wantImpl)
		}
	}
}

// The session tells the owner, and only the owner, what updates this copy of
// Atoll, so the notice can say how.
func TestManagedBy(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	alice.srv.cfg.ManagedBy = "apt"
	var session struct {
		ManagedBy string `json:"managed_by"`
	}
	_, body := alice.call(t, "GET", "/api/session", bearer(alice.token(t)), "")
	check(t, json.Unmarshal([]byte(body), &session))
	if session.ManagedBy != "apt" {
		t.Errorf("the owner's session has managed_by %q, want apt", session.ManagedBy)
	}
	if _, body := alice.call(t, "GET", "/api/session", nil, ""); strings.Contains(body, "managed_by") {
		t.Errorf("a visitor's session tells what manages the instance: %s", body)
	}
}
