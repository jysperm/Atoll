package server

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func TestLocationsAndWarningsTravelWithThePost(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	latitude, longitude := 35.3192, 139.5467
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "he was dead all along", Warning: " Ending of\nthe film ",
		Location: &wire.Location{Label: " Kamakura ", Latitude: &latitude, Longitude: &longitude}}))
	w.settle()

	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	if l := item.Meta().Location; l == nil || l.Label != "Kamakura" || !l.Placed() || *l.Latitude != latitude {
		t.Errorf("the location in the item is %+v", l)
	}
	if got := item.Meta().Warning; got != "Ending of the film" {
		t.Errorf("the warning in the item is %q", got)
	}
	if !strings.HasPrefix(item.ContentHTML, "<details><summary>Ending of the film</summary>") {
		t.Errorf("content_html is not folded: %s", item.ContentHTML)
	}
	seen := func() *app.Post { return must[*app.Thread](t)(bob.app.Thread(ctx, post.URL)).Post }
	if p := seen(); p.Warning != "Ending of the film" || p.Location == nil || p.Location.Label != "Kamakura" || *p.Location.Longitude != longitude {
		t.Errorf("bob sees the warning %q and the location %+v", p.Warning, p.Location)
	}

	// An edit of something else keeps both.
	content := "edited"
	if p := must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: &content})); p.Warning == "" || p.Location == nil {
		t.Errorf("an edit of the text left the warning %q and the location %+v", p.Warning, p.Location)
	}
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Warning: new(""), Location: &wire.Location{}}))
	w.settle()
	if p := seen(); p.Warning != "" || p.Location != nil {
		t.Errorf("after removing both bob sees %q and %+v", p.Warning, p.Location)
	}

	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Location: &wire.Location{Latitude: &latitude, Longitude: &longitude}}))
	w.settle()
	if p := seen(); p.Location == nil || p.Location.Label != "" || !p.Location.Placed() {
		t.Errorf("of the coordinates alone bob sees %+v", p.Location)
	}

	far := 91.0
	for name, in := range map[string]app.PostInput{
		"a long label":          {Content: "x", Location: &wire.Location{Label: strings.Repeat("a", 101)}},
		"one coordinate":        {Content: "x", Location: &wire.Location{Label: "a", Latitude: &latitude}},
		"an impossible place":   {Content: "x", Location: &wire.Location{Label: "a", Latitude: &far, Longitude: &longitude}},
		"a long warning":        {Content: "x", Warning: strings.Repeat("a", 101)},
		"nothing but a warning": {Warning: "spoiler", Location: &wire.Location{Label: "a"}},
	} {
		if _, err := alice.app.CreatePost(ctx, in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// What a post warns of must not get out where only a part of it is shown.
func TestWarningsHoldEverywhere(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	phone := newDevice(t, w, "push.test")
	phone.subscribe(alice, bearer(alice.token(t)))

	photo := must[*app.Media](t)(bob.app.SaveMedia(ctx, bytes.NewReader(photo(t, 400, 300, 1)), ""))
	mine := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "seen it?"}))
	post := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "the secret", Warning: "spoiler", Media: []string{photo.ID},
		Refs: []wire.Ref{{Rel: wire.RelReply, URL: mine.URL}, {Rel: wire.RelQuote, URL: "https://site.test/the-secret"}}}))
	quoting := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Refs: []wire.Ref{{Rel: wire.RelQuote, URL: post.URL}}}))
	w.settle()

	pushed := phone.take(alice)
	if len(pushed) != 1 || pushed[0].Excerpt != "" || pushed[0].Warning != "spoiler" {
		t.Errorf("pushed %+v, want the warning alone", pushed)
	}

	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	if item.Image != "" || len(item.Attachments) != 1 {
		t.Errorf("the item has the image %q and %d attachments", item.Image, len(item.Attachments))
	}

	_, page := bob.call(t, "GET", strings.TrimPrefix(post.URL, "https://bob.test"), nil, "")
	head, body, _ := strings.Cut(page, "</head>")
	if strings.Contains(head, "the secret") || strings.Contains(head, photo.ID) || !strings.Contains(head, "Spoiler") {
		t.Errorf("the head of the page gives it away: %s", head)
	}
	before, folded, _ := strings.Cut(body, "<details><summary>Spoiler</summary>")
	folded, after, _ := strings.Cut(folded, "</details>")
	for _, s := range []string{"the secret", photo.ID, "site.test/the-secret"} {
		if strings.Contains(before+after, s) || !strings.Contains(folded, s) {
			t.Errorf("%q is not folded on the page", s)
		}
	}

	list := must[*app.Collection](t)(bob.app.CreateCollection(ctx, app.CollectionInput{Name: "Films", Posts: []string{post.URL, quoting.URL}}))
	if len(list.Titles) != 0 || len(list.Images) != 0 {
		t.Errorf("the cover has %q and %q", list.Titles, list.Images)
	}
	q := must[*app.Quote](t)(bob.app.PreviewQuote(ctx, post.URL))
	if q.Post == nil || q.Post.Warning != "spoiler" {
		t.Errorf("the quoted post is %+v", q.Post)
	}
}
