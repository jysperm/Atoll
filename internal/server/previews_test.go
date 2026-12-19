package server

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
)

func TestLinkPreviews(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	w.hosts["shop.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/r": // a short link
			http.Redirect(rw, r, "https://shop.test/replay/2026", http.StatusFound)
		case "/replay/2026":
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(rw, `<html><head><title> Alice&#x27;s REPLAY 2026 </title>
				<meta property="og:description" content="Check out my 2026 Replay">
				<meta property="og:image" content="/share/2026.png"></head>
				<body><meta property="og:title" content="not in the head"></body></html>`)
		case "/plain":
			rw.Header().Set("Content-Type", "text/plain")
			io.WriteString(rw, "no card here")
		default:
			http.NotFound(rw, r)
		}
	})
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "The factory must grow! https://shop.test/r"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "see [this](https://shop.test/plain) and https://shop.test/r"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "`https://shop.test/r` is just code"}))
	w.settle()

	previews := func() map[string]*app.LinkPreview {
		tl := must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological"}))
		out := map[string]*app.LinkPreview{}
		for _, e := range tl.Entries {
			out[e.Post.Content] = e.Post.Preview
		}
		return out
	}
	// Fetched in the background when Bob's instance received the posts.
	var got map[string]*app.LinkPreview
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got = previews(); got["The factory must grow! https://shop.test/r"] != nil {
			break
		}
	}
	want := app.LinkPreview{URL: "https://shop.test/r", Title: "Alice's REPLAY 2026", Description: "Check out my 2026 Replay",
		Image: "https://shop.test/share/2026.png", Site: "shop.test"}
	if p := got["The factory must grow! https://shop.test/r"]; p == nil || *p != want {
		t.Errorf("preview = %+v, want %+v", p, want)
	}
	// Only the first link counts, and a page without a card gives none.
	if p := got["see [this](https://shop.test/plain) and https://shop.test/r"]; p != nil {
		t.Errorf("a plain text page gave %+v", p)
	}
	if p := got["`https://shop.test/r` is just code"]; p != nil {
		t.Errorf("code gave %+v", p)
	}
}
