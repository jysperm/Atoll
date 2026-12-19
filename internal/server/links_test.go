package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	xhtml "golang.org/x/net/html"
)

func TestLinksToAtollAreMarked(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	_, err := alice.app.DB().Exec(`UPDATE peers SET profile = 'https://bob.test/updates' WHERE domain = 'bob.test'`)
	check(t, err)

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "ask @bob.test and @nobody.test about " +
		"[a post](https://bob.test/posts/abc123), [a group](https://bob.test/groups/club), [his page](https://bob.test/updates), " +
		"[mine](https://alice.test/posts/xyz), [a blog](https://blog.test/posts/hello), [a search](https://bob.test/posts/abc123?q=1), " +
		"[his website](https://bob.test), [my page](https://alice.test/)"}))
	wantLinks(t, must[*app.Thread](t)(alice.app.Thread(ctx, post.URL)).Post.HTML, map[string]string{
		// A mention leads to the person's profile page, wherever that is.
		"@bob.test": "https://bob.test/updates person",
		// Nobody knows whether it runs Atoll.
		"@nobody.test": "https://nobody.test/",
		"a post":       "https://bob.test/posts/abc123 post",
		"a group":      "https://bob.test/groups/club group",
		"his page":     "https://bob.test/updates person",
		"mine":         "https://alice.test/posts/xyz post",
		// Elsewhere a /posts/... is just a page.
		"a blog":   "https://blog.test/posts/hello",
		"a search": "https://bob.test/posts/abc123?q=1",
		// Bob's profile is elsewhere, so the root of his domain is another website.
		"his website": "https://bob.test",
		"my page":     "https://alice.test/ person",
	})
}

func TestMentionedPeopleAreIdentified(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave", "erin")
	w.hosts["plain.test"] = http.NotFoundHandler()
	alice, bob, dave := w.get("alice"), w.get("bob"), w.get("dave")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	followed := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "with @carol.test and @plain.test"}))
	// Alice does not follow Dave, but opens his post.
	other := must[*app.Post](t)(dave.app.CreatePost(ctx, app.PostInput{Content: "with @erin.test"}))
	wantLinks(t, must[*app.Thread](t)(alice.app.Thread(ctx, other.URL)).Post.HTML, map[string]string{"@erin.test": "https://erin.test/"})
	w.settle()

	// Alice had nothing to do with any of them before these posts.
	wantLinks(t, must[*app.Thread](t)(alice.app.Thread(ctx, followed.URL)).Post.HTML, map[string]string{
		"@carol.test": "https://carol.test/ person",
		"@plain.test": "https://plain.test/",
	})
	wantLinks(t, must[*app.Thread](t)(alice.app.Thread(ctx, other.URL)).Post.HTML, map[string]string{"@erin.test": "https://erin.test/ person"})
}

// wantLinks checks where each link in rendered HTML, by its text, leads and
// how it is marked.
func wantLinks(t *testing.T, rendered string, want map[string]string) {
	t.Helper()
	links := map[string]string{}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "a" {
			var href, kind string
			for _, at := range n.Attr {
				switch at.Key {
				case "href":
					href = at.Val
				case "data-atoll":
					kind = at.Val
				}
			}
			links[n.FirstChild.Data] = strings.TrimSpace(href + " " + kind)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(must[*xhtml.Node](t)(xhtml.Parse(strings.NewReader(rendered))))
	for text, w := range want {
		if links[text] != w {
			t.Errorf("%q links to %q, want %q", text, links[text], w)
		}
	}
}
