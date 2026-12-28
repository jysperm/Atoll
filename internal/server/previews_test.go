package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func TestQuoteCards(t *testing.T) {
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
		case "/posts/notes": // a non-Atoll blog whose path looks like an Atoll post
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(rw, `<html><head><meta property="og:title" content="Blog notes"></head></html>`)
		case "/plain":
			rw.Header().Set("Content-Type", "text/plain")
			io.WriteString(rw, "no card here")
		default:
			http.NotFound(rw, r)
		}
	})
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	origin := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Original Atoll post"}))
	// A plain link in content never produces a card; only quotes do.
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Plain link only https://shop.test/r"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "Quoting external + Atoll + blog",
		Refs: []wire.Ref{
			{Rel: wire.RelQuote, URL: "https://shop.test/r"},
			{Rel: wire.RelQuote, URL: origin.URL},
			{Rel: wire.RelQuote, URL: "https://shop.test/posts/notes"},
			{Rel: wire.RelQuote, URL: "https://shop.test/plain"},
		},
	}))
	w.settle()

	quotesByContent := func() map[string][]app.Quote {
		tl := must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological"}))
		out := map[string][]app.Quote{}
		for _, e := range tl.Entries {
			out[e.Post.Content] = e.Post.Quotes
		}
		return out
	}
	// External quote previews are fetched in the background when Bob receives the post.
	var got map[string][]app.Quote
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		got = quotesByContent()
		qs := got["Quoting external + Atoll + blog"]
		if len(qs) == 4 && qs[0].Preview != nil && qs[2].Preview != nil {
			break
		}
	}
	if qs := got["Plain link only https://shop.test/r"]; len(qs) != 0 {
		t.Errorf("plain link post has quotes %+v", qs)
	}
	qs := got["Quoting external + Atoll + blog"]
	if len(qs) != 4 {
		t.Fatalf("got %d quotes, want 4", len(qs))
	}
	want := app.LinkPreview{URL: "https://shop.test/r", Title: "Alice's REPLAY 2026", Description: "Check out my 2026 Replay",
		Image: "https://shop.test/share/2026.png", Site: "shop.test"}
	if qs[0].Preview == nil || *qs[0].Preview != want {
		t.Errorf("quote[0].Preview = %+v, want %+v", qs[0].Preview, want)
	}
	if qs[1].Post == nil || qs[1].Post.URL != origin.URL || qs[1].Post.Content != "Original Atoll post" {
		t.Errorf("quote[1].Post = %+v, want %s", qs[1].Post, origin.URL)
	}
	if qs[2].Preview == nil || qs[2].Preview.Title != "Blog notes" {
		t.Errorf("quote[2].Preview = %+v, want Blog notes", qs[2].Preview)
	}
	if qs[3].Post != nil || qs[3].Preview != nil || qs[3].URL != "https://shop.test/plain" {
		t.Errorf("plain text page quote = %+v, want bare URL", qs[3])
	}

	// PreviewQuote resolves both Atoll posts and external pages for the composer.
	p1 := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, origin.URL))
	if p1.Post == nil || p1.Post.URL != origin.URL {
		t.Errorf("PreviewQuote(Atoll) = %+v", p1)
	}
	p2 := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, "https://shop.test/r"))
	if p2.Preview == nil || *p2.Preview != want {
		t.Errorf("PreviewQuote(web) = %+v", p2)
	}
	p3 := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, "https://shop.test/missing"))
	if p3.Error != "404 Not Found" {
		t.Errorf("PreviewQuote(404) error = %q, want 404 Not Found", p3.Error)
	}
	p4 := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, "https://shop.test/plain"))
	if p4.Error != "No preview available" {
		t.Errorf("PreviewQuote(plain) error = %q, want No preview available", p4.Error)
	}
	p5 := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, "https://alice.test/posts/doesnotexist"))
	if p5.Error != "404 Not Found" {
		t.Errorf("PreviewQuote(missing Atoll post) error = %q, want 404 Not Found", p5.Error)
	}

	// JSON Feed content_html appends quoted URLs not already in the text, for
	// ordinary feed readers that ignore _atoll.refs.
	inText := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "Already linked: https://shop.test/r",
		Refs:    []wire.Ref{{Rel: wire.RelQuote, URL: "https://shop.test/r"}},
	}))
	feed := must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{}))
	byURL := map[string]wire.Item{}
	for _, it := range feed.Items {
		byURL[it.URL] = it
	}
	if h := byURL[inText.URL].ContentHTML; strings.Contains(h, "Quoting ") {
		t.Errorf("feed content_html duplicated a URL already in text: %q", h)
	}
	var quotedItem wire.Item
	for _, it := range feed.Items {
		if it.ContentText != nil && *it.ContentText == "Quoting external + Atoll + blog" {
			quotedItem = it
		}
	}
	if !strings.Contains(quotedItem.ContentHTML, `<p>Quoting <a href="https://shop.test/r">https://shop.test/r</a></p>`) {
		t.Errorf("feed content_html missing quoted URL: %q", quotedItem.ContentHTML)
	}
}

func TestQuoteEdits(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")

	first := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "First post"}))
	second := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "Second post"}))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "Quoting Bob",
		Refs:    []wire.Ref{{Rel: wire.RelQuote, URL: first.URL}},
	}))
	w.settle()

	// Editing text without touching quotes keeps the existing quote.
	post = must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: new("Still quoting Bob")}))
	if len(post.Quotes) != 1 || post.Quotes[0].URL != first.URL {
		t.Fatalf("quotes after text edit = %+v, want [%s]", post.Quotes, first.URL)
	}

	// Replacing quotes updates refs and notifies both old and new targets.
	post = must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{
		URL:    post.URL,
		Quotes: &[]string{second.URL, "https://outside.test/page"},
	}))
	w.settle()
	if len(post.Quotes) != 2 || post.Quotes[0].URL != second.URL || post.Quotes[1].URL != "https://outside.test/page" {
		t.Fatalf("quotes after replace = %+v", post.Quotes)
	}
	if replies := must[*app.Thread](t)(bob.app.Thread(ctx, first.URL)).Replies; len(replies) != 0 {
		t.Errorf("first post still lists removed quote: %+v", replies)
	}
	if replies := must[*app.Thread](t)(bob.app.Thread(ctx, second.URL)).Replies; len(replies) != 1 || replies[0].Rel != wire.RelQuote {
		t.Errorf("second post replies = %+v, want 1 quote", replies)
	}

	// Passing an empty slice removes all quotes.
	post = must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Quotes: &[]string{}}))
	w.settle()
	if len(post.Quotes) != 0 {
		t.Errorf("quotes after clear = %+v, want empty", post.Quotes)
	}
	if replies := must[*app.Thread](t)(bob.app.Thread(ctx, second.URL)).Replies; len(replies) != 0 {
		t.Errorf("second post still lists cleared quote: %+v", replies)
	}
}

func TestPublicQuoteVisibility(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	w.hosts["web.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(rw, `<html><head><meta property="og:title" content="Public Page"></head></html>`)
	})

	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	ownPublic := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Alice public"}))
	ownPrivate := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Alice secret", Audience: "following"}))
	privGroup := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "secret-club", Name: "Secret Club", Visibility: "private"}))
	ownPrivGroup := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "Club secret", Group: privGroup.URL}))

	bobPublic := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "Bob public"}))
	bobSecret := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "Bob secret", Audience: "following"}))

	// Alice adds a private reaction to Bob's public post and an annotation to her own public post.
	must[*app.OwnReaction](t)(alice.app.React(ctx, app.ReactInput{URL: bobPublic.URL, Emoji: "👀"}))
	w.settle()

	// Pre-populate the external preview cache.
	must[*app.Quote](t)(alice.app.PreviewQuote(ctx, "https://web.test/"))

	// Alice publishes a public post quoting all six targets.
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "Quoting everything",
		Refs: []wire.Ref{
			{Rel: wire.RelQuote, URL: ownPublic.URL},
			{Rel: wire.RelQuote, URL: ownPrivate.URL},
			{Rel: wire.RelQuote, URL: ownPrivGroup.URL},
			{Rel: wire.RelQuote, URL: bobPublic.URL},
			{Rel: wire.RelQuote, URL: bobSecret.URL},
			{Rel: wire.RelQuote, URL: "https://web.test/"},
		},
	}))

	// Owner sees all five Atoll posts and the web preview.
	ownerThread := must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if len(ownerThread.Post.Quotes) != 6 {
		t.Fatalf("owner quotes = %d, want 6", len(ownerThread.Post.Quotes))
	}
	for i := 0; i < 5; i++ {
		if ownerThread.Post.Quotes[i].Post == nil {
			t.Errorf("owner missing quote[%d].Post", i)
		}
	}

	// Visitor sees only public Atoll posts (scrubbed) and the public web preview.
	pubThread := must[*app.Thread](t)(alice.app.PublicThread(ctx, post.URL))
	qs := pubThread.Post.Quotes
	if len(qs) != 6 {
		t.Fatalf("visitor quotes = %d, want 6", len(qs))
	}
	if qs[0].Post == nil || qs[0].Post.Content != "Alice public" {
		t.Errorf("visitor ownPublic quote = %+v", qs[0].Post)
	}
	if qs[1].Post != nil || qs[1].Preview != nil {
		t.Errorf("visitor leaked ownPrivate quote: %+v", qs[1])
	}
	if qs[2].Post != nil || qs[2].Preview != nil {
		t.Errorf("visitor leaked ownPrivGroup quote: %+v", qs[2])
	}
	if qs[3].Post == nil || qs[3].Post.Content != "Bob public" {
		t.Errorf("visitor bobPublic quote = %+v", qs[3].Post)
	}
	if qs[4].Post != nil || qs[4].Preview != nil {
		t.Errorf("visitor leaked bobSecret quote: %+v", qs[4])
	}
	if qs[5].Preview == nil || qs[5].Preview.Title != "Public Page" {
		t.Errorf("visitor web quote = %+v", qs[5])
	}

	// PublicTimeline enforces the same rules.
	pubList := must[*app.PostList](t)(alice.app.PublicTimeline(ctx, "posts", "", 20))
	var listed *app.ListedPost
	for _, p := range pubList.Posts {
		if p.URL == post.URL {
			listed = p
		}
	}
	if listed == nil || len(listed.Quotes) != 6 {
		t.Fatalf("listed post missing or wrong quote count")
	}
	if listed.Quotes[1].Post != nil || listed.Quotes[2].Post != nil || listed.Quotes[4].Post != nil {
		t.Errorf("PublicTimeline leaked a restricted quote: %+v", listed.Quotes)
	}
	if listed.Quotes[0].Post == nil || listed.Quotes[3].Post == nil || listed.Quotes[5].Preview == nil {
		t.Errorf("PublicTimeline dropped a public quote: %+v", listed.Quotes)
	}
}

func TestCrawlerUserAgent(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	seen := map[string]string{}
	xHandler := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seen[r.Host] = r.Header.Get("User-Agent")
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		if strings.Contains(r.Header.Get("User-Agent"), "Discordbot/2.0") {
			io.WriteString(rw, `<html><head>
				<meta property="og:site_name" content="X (formerly Twitter)">
				<meta property="og:title" content="someone (@someone) on X">
				<meta property="og:description" content="Post text">
				<meta property="og:image" content="https://pbs.twimg.com/avatar.jpg"></head></html>`)
			return
		}
		io.WriteString(rw, `<html><head><title>X</title></head></html>`)
	})
	w.hosts["x.com"] = xHandler
	w.hosts["twitter.com"] = xHandler
	// YouTube often asks servers to prove they are no bot, on a page that
	// answers 200 with an empty title.
	w.hosts["www.youtube.com"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		if strings.Contains(r.Header.Get("User-Agent"), "Discordbot/2.0") {
			io.WriteString(rw, `<html><head><title>A song - YouTube</title><meta property="og:title" content="A song"></head></html>`)
			return
		}
		io.WriteString(rw, `<html><head><title> - YouTube</title></head></html>`)
	})
	w.hosts["youtu.be"] = http.RedirectHandler("https://www.youtube.com/watch?v=1", http.StatusSeeOther)
	w.hosts["example.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seen[r.Host] = r.Header.Get("User-Agent")
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(rw, `<html><head><meta property="og:title" content="Example"></head></html>`)
	})

	qx := must[*app.Quote](t)(alice.app.PreviewQuote(ctx, "https://x.com/someone/status/123"))
	if qx.Preview == nil || qx.Preview.Title != "someone (@someone) on X" || qx.Preview.Description != "Post text" {
		t.Errorf("x.com preview = %+v", qx.Preview)
	}
	qt := must[*app.Quote](t)(alice.app.PreviewQuote(ctx, "https://twitter.com/someone/status/123"))
	if qt.Preview == nil || qt.Preview.Description != "Post text" {
		t.Errorf("twitter.com preview = %+v", qt.Preview)
	}
	for _, link := range []string{"https://www.youtube.com/watch?v=1", "https://youtu.be/1"} {
		q := must[*app.Quote](t)(alice.app.PreviewQuote(ctx, link))
		if q.Preview == nil || q.Preview.Title != "A song" {
			t.Errorf("%s preview = %+v", link, q.Preview)
		}
	}
	qe := must[*app.Quote](t)(alice.app.PreviewQuote(ctx, "https://example.test/page"))
	if qe.Preview == nil || qe.Preview.Title != "Example" {
		t.Errorf("example.test preview = %+v", qe.Preview)
	}

	const wantX = "Atoll (jysperm/Atoll; like Discordbot/2.0)"
	if seen["x.com"] != wantX || seen["twitter.com"] != wantX {
		t.Errorf("X User-Agents = x.com:%q twitter.com:%q, want %q", seen["x.com"], seen["twitter.com"], wantX)
	}
	if seen["example.test"] != "Atoll (jysperm/Atoll)" {
		t.Errorf("example.test User-Agent = %q, want Atoll (jysperm/Atoll)", seen["example.test"])
	}
}

func TestGoogleMapsCards(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	page := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		title := "Google Maps"
		if strings.Contains(r.Header.Get("User-Agent"), "Discordbot/2.0") {
			title = "A café in " + r.Header.Get("Accept-Language")
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(rw, `<html><head><meta property="og:title" content="`+title+`"></head></html>`)
	})
	for _, host := range []string{"www.google.com", "www.google.co.jp", "maps.google.com"} {
		w.hosts[host] = page
	}
	w.hosts["maps.app.goo.gl"] = http.RedirectHandler("https://www.google.com/maps/place/redirected", http.StatusFound)

	check := func(link, want string) {
		t.Helper()
		q := must[*app.Quote](t)(alice.app.PreviewQuote(ctx, link))
		if q.Preview == nil || q.Preview.Title != want {
			t.Errorf("%s preview = %+v, want the title %q", link, q.Preview, want)
		}
	}
	check("https://www.google.com/maps/place/1", "A café in en-GB")
	if err := alice.app.SetLanguage(ctx, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"https://www.google.com/maps?cid=1", "https://www.google.co.jp/maps/place/1",
		"https://maps.google.com/?cid=1", "https://maps.app.goo.gl/1"} {
		check(link, "A café in zh-CN")
	}
	check("https://www.google.com/mapsearch", "Google Maps")
}

// A card stays as it was when its page can no longer be read, however it fails.
func TestCardOutlivesItsPage(t *testing.T) {
	good := func(rw http.ResponseWriter) {
		rw.Header().Set("Content-Type", "text/html")
		io.WriteString(rw, `<html><head><title>Good title</title></head></html>`)
	}
	status := func(code int) func(http.ResponseWriter) {
		return func(rw http.ResponseWriter) { rw.WriteHeader(code) }
	}
	page := func(head string) func(http.ResponseWriter) {
		return func(rw http.ResponseWriter) {
			rw.Header().Set("Content-Type", "text/html")
			io.WriteString(rw, `<html><head>`+head+`</head></html>`)
		}
	}
	for name, failure := range map[string]func(http.ResponseWriter){
		"403": status(http.StatusForbidden), "404": status(http.StatusNotFound), "503": status(http.StatusServiceUnavailable),
		"not a page": func(rw http.ResponseWriter) { rw.Header().Set("Content-Type", "text/plain") },
		"no title":   page(``), "YouTube's empty title": page(`<title> - YouTube</title>`), "X's empty title": page(`<title>X on X</title>`),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "alice")
			alice := w.get("alice").app
			var mu sync.Mutex
			answer, asked, unseen := good, 0, 0
			w.hosts["news.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == "/a" {
					asked++
					answer(rw)
					return
				}
				unseen++
				good(rw)
			})
			requests := func() int {
				mu.Lock()
				defer mu.Unlock()
				return asked
			}
			must[*app.Quote](t)(alice.PreviewQuote(ctx, "https://news.test/a"))
			must[*app.Quote](t)(alice.PreviewQuote(ctx, "https://news.test/unseen"))
			post := must[*app.Post](t)(alice.CreatePost(ctx, app.PostInput{Content: "q", Refs: []wire.Ref{{Rel: wire.RelQuote, URL: "https://news.test/a"}}}))
			title := func() string {
				if q := must[*app.Thread](t)(alice.Thread(ctx, post.URL)).Post.Quotes[0]; q.Preview != nil {
					return q.Preview.Title
				}
				return ""
			}

			mu.Lock()
			answer = failure
			mu.Unlock()
			// Longer in all than a card that nobody looks at is kept.
			for day := range 40 {
				w.advance(24 * time.Hour)
				before := requests()
				if got := title(); got != "Good title" {
					t.Fatalf("day %d: the card says %q", day, got)
				}
				if day >= 7 {
					eventually(t, "the page is asked again the next day", func() bool { return requests() > before })
				}
			}
			running, stop := context.WithCancel(ctx)
			go alice.Run(running)
			eventually(t, "cards nobody looks at are dropped", func() bool {
				must[*app.Quote](t)(alice.PreviewQuote(ctx, "https://news.test/unseen"))
				mu.Lock()
				defer mu.Unlock()
				return unseen > 1
			})
			stop()
			if got := title(); got != "Good title" {
				t.Fatalf("after housekeeping the card says %q", got)
			}

			mu.Lock()
			answer = page(`<title>New title</title>`)
			mu.Unlock()
			w.advance(24 * time.Hour)
			eventually(t, "the card follows the page once it is back", func() bool { return title() == "New title" })
		})
	}
}

func TestEmptyTitleIsNoCard(t *testing.T) {
	w := newWorld(t, "alice")
	for host, title := range map[string]string{"youtube.test": " - YouTube", "x.test": "X on X"} {
		w.hosts[host] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "text/html")
			io.WriteString(rw, `<html><head><title>`+title+`</title><meta name="description" content="Enjoy"></head></html>`)
		})
		if q := must[*app.Quote](t)(w.get("alice").app.PreviewQuote(ctx, "https://"+host+"/")); q.Preview != nil {
			t.Errorf("%q made a card: %+v", title, q.Preview)
		}
	}
}
