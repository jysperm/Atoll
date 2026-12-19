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
	// The author chooses: another link, none, or one in an article.
	second := "https://shop.test/plain"
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "two: https://shop.test/plain https://shop.test/r", PreviewLink: new("https://shop.test/r")}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "none: https://shop.test/r", PreviewLink: new("")}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Type: "article", Title: "A piece", Content: "chosen: https://shop.test/r", PreviewLink: new("https://shop.test/r")}))
	if _, err := alice.app.CreatePost(ctx, app.PostInput{Content: "https://shop.test/r", PreviewLink: &second}); err == nil {
		t.Error("a link that is not in the content was accepted")
	}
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
	for _, content := range []string{"two: https://shop.test/plain https://shop.test/r", "chosen: https://shop.test/r"} {
		if p := got[content]; p == nil || p.URL != "https://shop.test/r" {
			t.Errorf("%q has %+v, want the chosen link's card", content, p)
		}
	}
	if p := got["none: https://shop.test/r"]; p != nil {
		t.Errorf("a post without a card has %+v", p)
	}
}

func TestPreviewChoiceFollowsEdits(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "https://a.test/ and https://b.test/", PreviewLink: new("https://b.test/")}))
	// Edited without a word about the card, the choice stays while its link does.
	post = must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: new("https://a.test/, then https://b.test/")}))
	if post.PreviewLink == nil || *post.PreviewLink != "https://b.test/" {
		t.Errorf("the choice became %v", post.PreviewLink)
	}
	post = must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: new("only https://a.test/ now")}))
	if post.PreviewLink != nil {
		t.Errorf("the choice of a link edited away stayed: %q", *post.PreviewLink)
	}
	links := alice.app.ContentLinks(ctx, "see [a](https://a.test/x) and <https://b.test/> and ![img](https://c.test/i.png)")
	if len(links) != 2 || links[0].URL != "https://a.test/x" || links[1].URL != "https://b.test/" {
		t.Errorf("links = %+v", links)
	}
}
