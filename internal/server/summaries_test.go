package server

import (
	"io"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
)

func TestSummariesAreSimpleMarkdown(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	source := "# Big\n\nSee [the site](https://site.test/a), **bold** `code` and @bob.test\nhttps://bare.test\n\n- one\n\n> quoted\n\n" +
		"![a picture](https://site.test/p.png)\n\n<b onclick=x>raw</b> [bad](javascript:alert(1))"

	must[app.Profile](t)(alice.app.UpdateProfile(ctx, app.ProfileUpdate{Summary: &source}))
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "g", Name: "G", Summary: source, Visibility: "public"}))
	post := publish(t, alice, app.PostInput{Content: "x"})
	c := must[*app.Collection](t)(alice.app.CreateCollection(ctx, app.CollectionInput{Name: "C", Summary: source, Posts: []string{post}}))

	static := func(url string) string {
		body, _ := io.ReadAll(w.fetch("GET", url, "", "").Body)
		_, main, _ := strings.Cut(string(body), "<main")
		return main
	}
	for name, got := range map[string]string{
		"person":               must[*app.Connection](t)(bob.app.LookupPerson(ctx, "alice.test")).SummaryHTML,
		"group":                must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)).SummaryHTML,
		"collection":           must[*app.CollectionPage](t)(bob.app.Collection(ctx, c.URL, "", 0)).Collection.SummaryHTML,
		"own collection":       must[*app.CollectionPage](t)(alice.app.Collection(ctx, c.URL, "", 0)).Collection.SummaryHTML,
		"page of a person":     static("https://alice.test/"),
		"page of a group":      static(group.URL),
		"page of a collection": static(c.URL),
	} {
		for _, want := range []string{`<p>Big</p>`, `href="https://site.test/a"`, `<strong>bold</strong>`, `<code>code</code>`, `href="https://bob.test/"`,
			`href="https://bare.test"`, `<li>one</li>`, `quoted`, `a picture`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s in %s", name, want, got)
			}
		}
		for _, bad := range []string{`p.png`, `<blockquote`, `onclick`, `javascript:`} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: %s in %s", name, bad, got)
			}
		}
	}
	if got := must[*app.Group](t)(bob.app.GroupDetail(app.MarkdownOnly(ctx), group.URL)); got.SummaryHTML != "" || got.Summary != source {
		t.Errorf("an agent gets %+v", got)
	}
	head, _ := io.ReadAll(w.fetch("GET", c.URL, "", "").Body)
	if before, _, _ := strings.Cut(string(head), "<main"); strings.Contains(before, "**") || !strings.Contains(before, "bold code") {
		t.Errorf("the description has markup: %s", before)
	}
}
