package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func publish(t *testing.T, in *instance, input app.PostInput) string {
	t.Helper()
	return must[*app.Post](t)(in.app.CreatePost(ctx, input)).URL
}

func pageTexts(page *app.CollectionPage) string {
	var out []string
	for _, p := range page.Posts {
		out = append(out, p.Content)
	}
	return strings.Join(out, " ")
}

func TestCollections(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	// Alice follows Bob, so Bob sees what is for the people she follows.
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	w.settle()

	one := publish(t, alice, app.PostInput{Content: "one", PublishedAt: "2024-01-01T00:00:00Z"})
	two := publish(t, alice, app.PostInput{Content: "two", PublishedAt: "2025-01-01T00:00:00Z", Audience: "following"})
	three := publish(t, alice, app.PostInput{Content: "three", PublishedAt: "2026-01-01T00:00:00Z"})
	other := publish(t, bob, app.PostInput{Content: "not hers"})

	if _, err := alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Bad", Posts: []string{other}}); err == nil {
		t.Error("took someone else's post")
	}
	if _, err := alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Bad", Layout: "mosaic"}); err == nil {
		t.Error("took an unknown layout")
	}
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Numbers", Summary: "Some of them", Layout: "cards", Posts: []string{one, three, two}}))
	secret := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Secret", Posts: []string{two}}))
	must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Empty"}))
	if c.Count != 3 || c.Order != "manual" || strings.Join(c.Titles, " ") != "one three two" {
		t.Errorf("created %+v", c)
	}

	names := func(list []*app.Collection) string {
		var out []string
		for _, c := range list {
			out = append(out, c.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names(must[[]*app.Collection](t)(alice.app.Collections(ctx, two))); got != "Numbers Secret Empty" {
		t.Errorf("alice has %q", got)
	}
	if got := names(must[[]*app.Collection](t)(alice.app.PublicCollections(ctx))); got != "Numbers" {
		t.Errorf("visitors see %q", got)
	}
	if got := names(must[[]*app.Collection](t)(bob.app.PersonCollections(ctx, "alice.test"))); got != "Numbers Secret" {
		t.Errorf("bob sees %q", got)
	}
	theirs := must[[]*app.Collection](t)(carol.app.PersonCollections(ctx, "alice.test"))
	if names(theirs) != "Numbers" || theirs[0].Count != 2 || theirs[0].Layout != "cards" || theirs[0].Order != "" || theirs[0].Owner.Domain != "alice.test" {
		t.Errorf("carol sees %+v", theirs)
	}

	if got := pageTexts(must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, "", 0))); got != "one three two" {
		t.Errorf("bob reads %q", got)
	}
	if got := pageTexts(must[*app.CollectionPage](t)(carol.app.Collection(ctx, c.URL, "", 0))); got != "one three" {
		t.Errorf("carol reads %q", got)
	}
	if _, err := carol.app.Collection(ctx, secret.URL, "", 0); err != app.ErrNotFound {
		t.Errorf("a collection carol may see nothing of answered %v", err)
	}
	if got := timelineTexts(t, bob, app.TimelineQuery{}); contains(got, "one") {
		t.Error("looking at a collection put its posts on the timeline")
	}
	for _, id := range []string{secret.URL, "https://alice.test/collections/nothing"} {
		res := w.fetch("GET", id+".json", "", "")
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusNotFound || !strings.Contains(string(body), `"collection `) {
			t.Errorf("%s answered %d %s", id, res.StatusCode, body)
		}
		if res := w.fetch("GET", id, "", ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("the page of %s answered %d", id, res.StatusCode)
		}
	}

	feed := readJSON[wire.Feed](t, w.fetch("GET", c.URL+".json", "", ""))
	if len(feed.Items) != 2 || feed.Title != "Numbers" || feed.Atoll.Collection.Layout != "cards" || feed.HomePageURL != c.URL {
		t.Errorf("the feed is %+v", feed)
	}
	page, _ := io.ReadAll(w.fetch("GET", c.URL, "", "").Body)
	if !strings.Contains(string(page), "Some of them") || strings.Contains(string(page), "two") {
		t.Errorf("the page is\n%s", page)
	}
	page, _ = io.ReadAll(w.fetch("GET", "https://alice.test/", "", "").Body)
	if !strings.Contains(string(page), c.URL) || strings.Contains(string(page), "Secret") {
		t.Errorf("the profile page is\n%s", page)
	}

	// Sorted by time, then by hand again from there.
	newest, manual := "newest", "manual"
	must[*app.Collection](t)(alice.app.UpdateCollection(ctx, app.CollectionUpdate{URL: c.URL, Order: &newest}))
	if got := pageTexts(must[*app.CollectionPage](t)(alice.app.Collection(ctx, c.URL, "", 0))); got != "three two one" {
		t.Errorf("newest first is %q", got)
	}
	must[*app.Collection](t)(alice.app.UpdateCollection(ctx, app.CollectionUpdate{URL: c.URL, Order: &manual}))
	four := publish(t, alice, app.PostInput{Content: "four", Collections: []string{c.URL}})
	must[*app.Collection](t)(alice.app.AddToCollection(ctx, c.URL, []string{one}))
	first := must[*app.CollectionPage](t)(alice.app.Collection(ctx, c.URL, "", 3))
	rest := must[*app.CollectionPage](t)(alice.app.Collection(ctx, c.URL, first.Next, 3))
	if pageTexts(first) != "four three two" || pageTexts(rest) != "one" || rest.Next != "" {
		t.Errorf("by hand it is %q, then %q", pageTexts(first), pageTexts(rest))
	}

	check(t, alice.app.DeletePost(ctx, four))
	must[*app.Collection](t)(alice.app.RemoveFromCollection(ctx, c.URL, []string{three}))
	if got := pageTexts(must[*app.CollectionPage](t)(alice.app.Collection(ctx, c.URL, "", 0))); got != "two one" {
		t.Errorf("after deleting and removing it is %q", got)
	}
	list := must[[]*app.Collection](t)(alice.app.ArrangeCollections(ctx, []string{secret.URL}))
	if names(list) != "Secret Numbers Empty" {
		t.Errorf("arranged as %q", names(list))
	}
	check(t, alice.app.DeleteCollection(ctx, c.URL))
	if _, err := alice.app.Collection(ctx, c.URL, "", 0); err != app.ErrNotFound {
		t.Errorf("the deleted collection answered %v", err)
	}
	must[*app.Post](t)(alice.app.OwnPost(ctx, one))
}

// A public post stays public when its group turns private, but listing it
// would give the group away.
func TestCollectionWithGroupPosts(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	g := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "reef", Name: "Reef", Visibility: "public"}))
	post := publish(t, alice, app.PostInput{Content: "in the group", Group: g.URL})
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Diving", Posts: []string{post}}))
	if got := pageTexts(must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, "", 0))); got != "in the group" {
		t.Errorf("bob reads %q", got)
	}
	private := "private"
	must[*app.Group](t)(alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: g.URL, Visibility: &private}))
	if _, err := bob.app.Collection(ctx, c.URL, "", 0); err != app.ErrNotFound {
		t.Errorf("with the group private bob gets %v", err)
	}
}

func TestCollectionPagesBetweenInstances(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	var posts []string
	for range 60 {
		posts = append(posts, publish(t, alice, app.PostInput{Content: "x"}))
	}
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Many", Posts: posts}))
	first := must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, "", 0))
	rest := must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, first.Next, 0))
	var got []string
	for _, p := range append(first.Posts, rest.Posts...) {
		got = append(got, p.URL)
	}
	if strings.Join(got, " ") != strings.Join(posts, " ") || rest.Next != "" {
		t.Errorf("read %d and %d posts, then %q", len(first.Posts), len(rest.Posts), rest.Next)
	}
	if _, err := bob.app.Collection(ctx, c.URL, "https://elsewhere.test/?after=1", 0); err == nil {
		t.Error("followed a cursor to another site")
	}
}

func TestCollectionThumbnails(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	small := must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(photo(t, 400, 300, 1)), ""))
	large := must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(photo(t, 3200, 1600, 6)), ""))
	post := publish(t, alice, app.PostInput{Media: []string{large.ID, small.ID}})
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Photos", Layout: "photos", Posts: []string{post}}))
	if len(c.Images) != 2 || c.Images[0] != large.Thumbnail || c.Images[1] != small.URL {
		t.Errorf("the cover is %v", c.Images)
	}
	static, _ := io.ReadAll(w.fetch("GET", c.URL, "", "").Body)
	if !strings.Contains(string(static), large.Thumbnail) || strings.Contains(string(static), large.URL) {
		t.Error("the static page has the original image")
	}
	page := must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, "", 0))
	if m := page.Posts[0].Media[0]; m.Thumbnail != large.Thumbnail || m.Width != 1600 || m.Height != 3200 {
		t.Errorf("bob gets %+v", m)
	}
}

func TestCollectionKeepsWhatItQuotes(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	picture := must[*app.Media](t)(bob.app.SaveMedia(ctx, bytes.NewReader(photo(t, 400, 300, 1)), ""))
	theirs := publish(t, bob, app.PostInput{Content: "worth quoting", Media: []string{picture.ID}})
	must[*app.Quote](t)(alice.app.PreviewQuote(ctx, theirs))
	post := publish(t, alice, app.PostInput{Refs: []wire.Ref{{Rel: wire.RelQuote, URL: theirs}}})
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "Quotes", Posts: []string{post}}))
	if strings.Join(c.Titles, " ") != "worth quoting" || strings.Join(c.Images, " ") != picture.URL {
		t.Errorf("the cover has %v and %v", c.Titles, c.Images)
	}

	shown := func() bool {
		page := must[*app.CollectionPage](t)(alice.app.PublicCollection(ctx, c.URL[strings.LastIndex(c.URL, "/")+1:], "", 0))
		return page.Posts[0].Quotes[0].Post != nil
	}
	housekeeping := func() func() {
		w.advance(31 * 24 * time.Hour)
		running, stop := context.WithCancel(ctx)
		go alice.app.Run(running)
		return stop
	}
	if !shown() {
		t.Fatal("a visitor does not see the quoted post")
	}
	fetches := func() (n int) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, r := range w.requests {
			if r == "GET "+strings.TrimPrefix(theirs, "https://")+".json" {
				n++
			}
		}
		return n
	}
	before := fetches()
	stop := housekeeping()
	eventually(t, "the quoted post is fetched again", func() bool { return fetches() > before && shown() })
	stop()

	if err := bob.app.DeletePost(ctx, theirs); err != nil {
		t.Fatal(err)
	}
	stop = housekeeping()
	defer stop()
	eventually(t, "a deleted one is gone", func() bool { return !shown() })
}
