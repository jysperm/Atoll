package server

import (
	"context"
	"html"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// The website is rendered in the browser. For public pages the server adds
// two things to the page it sends: metadata for link previews, and a plain
// static copy of the content. The static copy is what search engines and
// Webmention receivers outside Atoll read, and what a browser shows until
// the interface has loaded; it is marked up with microformats2.

const (
	headSlot = "<!--atoll:head-->"
	rootSlot = "<!--atoll:root-->"
)

const contentSecurityPolicy = "default-src 'self'; img-src * data: blob:; media-src * blob:; " +
	"style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.static == nil || s.index == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("This Atoll instance was built without its web interface. The protocol, the API and MCP are available.\n"))
		return
	}

	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" && name != "index.html" {
		if info, err := fs.Stat(s.static, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				// Build output is named by content hash.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.static, name)
			return
		}
		// Only a top-level name is taken for a file by its extension: deeper
		// paths end in a domain, as in /people/alice.example.
		if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" && !strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
	}

	head, root, found := s.pageContent(r.Context(), r.URL.Path, r.URL.Query().Get("tab"))
	page := strings.Replace(s.index, headSlot, head, 1)
	page = strings.Replace(page, rootSlot, root, 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Add("Link", `<`+s.cfg.BaseURL()+`/webmention>; rel="webmention"`)
	// What a visitor cannot see looks the same as what does not exist. The
	// owner's interface can show more than is known here.
	if !found && !s.isOwner(r) {
		w.WriteHeader(http.StatusNotFound)
	}
	w.Write([]byte(page))
}

// appPages are the first parts of the paths that the interface in web/ shows
// something at, besides those that pageContent knows more about.
var appPages = []string{"timeline", "notifications", "groups", "manage-groups", "people", "insights", "settings", "login", "setup"}

type pageMeta struct {
	title       string
	description string
	image       string
	url         string
	kind        string
}

func (m pageMeta) html(feedURL string) string {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString("<title>" + e(m.title) + "</title>\n")
	tag := func(attr, name, content string) {
		if content != "" {
			b.WriteString(`<meta ` + attr + `="` + name + `" content="` + e(content) + `">` + "\n")
		}
	}
	tag("name", "description", m.description)
	tag("property", "og:title", m.title)
	tag("property", "og:description", m.description)
	tag("property", "og:type", m.kind)
	tag("property", "og:url", m.url)
	tag("property", "og:image", m.image)
	tag("property", "og:site_name", "Atoll")
	card := "summary"
	if m.image != "" && m.kind == "article" {
		card = "summary_large_image"
	}
	tag("name", "twitter:card", card)
	if m.url != "" {
		b.WriteString(`<link rel="canonical" href="` + e(m.url) + `">` + "\n")
	}
	b.WriteString(`<link rel="alternate" type="` + wire.FeedContentType + `" title="Feed" href="` + e(feedURL) + `">` + "\n")
	return b.String()
}

// pageContent returns what goes into the page at a path, and whether there is
// anything public there or it is one of the interface's own pages. tab is the
// tab of the owner's page that the interface shows.
func (s *Server) pageContent(ctx context.Context, urlPath, tab string) (head, root string, found bool) {
	profile := s.app.Profile(ctx)
	feedURL := s.cfg.BaseURL() + "/feed.json"
	meta := pageMeta{title: "Atoll", kind: "website"}

	switch {
	case urlPath == "/":
		found = true
		meta.title = profile.Name + " (@" + profile.Domain + ")"
		meta.description = profile.Summary
		meta.image = profile.Avatar
		meta.url = s.app.HomeURL()
		meta.kind = "profile"
		if tab != "groups" && tab != "replies" {
			tab = "posts"
		} else {
			meta.url += "?tab=" + tab
		}
		var b strings.Builder
		b.WriteString(`<div class="h-feed">` + authorCard(profile, true))
		if list, err := s.app.PublicTimeline(ctx, tab, "", 20); err == nil {
			for _, p := range list.Posts {
				b.WriteString(staticPost(&p.Post, profile))
			}
		}
		b.WriteString(`</div>`)
		root = b.String()

	case strings.HasPrefix(urlPath, "/posts/"):
		thread, err := s.app.PublicThread(ctx, strings.TrimPrefix(urlPath, "/posts/"))
		if err != nil {
			// Not public, or not there: say nothing either way. The owner's
			// own interface loads it through the API.
			break
		}
		found = true
		p := thread.Post
		text := strings.Join(strings.Fields(s.app.PlainText(p.Content)), " ")
		meta.title = profile.Name + ": " + excerpt(text, 70)
		if p.Title != "" {
			meta.title = p.Title + " · " + profile.Name
			meta.kind = "article"
		}
		meta.description = clipString(text, 300)
		meta.url = p.URL
		meta.image = profile.Avatar
		for _, m := range p.Media {
			if strings.HasPrefix(m.Mime, "image/") {
				meta.image = m.URL
				meta.kind = "article"
				break
			}
		}
		root = staticPost(p, profile)

	case strings.HasPrefix(urlPath, "/groups/"):
		g, err := s.app.PublicGroup(ctx, strings.TrimSuffix(strings.TrimPrefix(urlPath, "/groups/"), "/about"), "")
		if err != nil {
			break
		}
		found = true
		meta.title = g.Group.Name + " · a group by " + profile.Name
		meta.description = g.Group.Summary
		meta.image = g.Group.Icon
		meta.url = g.Group.URL
		root = `<h1>` + html.EscapeString(g.Group.Name) + `</h1><p>` + html.EscapeString(g.Group.Summary) + `</p>`

	default:
		first, _, _ := strings.Cut(strings.TrimPrefix(urlPath, "/"), "/")
		found = slices.Contains(appPages, first)
	}
	return meta.html(feedURL), root, found
}

func excerpt(text string, n int) string {
	if text == "" {
		return "a post"
	}
	if len(text) > n {
		for n > 0 && text[n]&0xC0 == 0x80 {
			n--
		}
		return text[:n] + "…"
	}
	return text
}

func authorCard(profile app.Profile, full bool) string {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<div class="h-card">`)
	if profile.Avatar != "" && full {
		b.WriteString(`<img class="u-photo" src="` + e(profile.Avatar) + `" alt="" width="96" height="96">`)
	}
	b.WriteString(`<a class="p-name u-url" href="/">` + e(profile.Name) + `</a>`)
	if full && profile.Summary != "" {
		b.WriteString(`<p class="p-note">` + e(profile.Summary) + `</p>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// refClasses maps relations to the microformats2 properties that Webmention
// receivers outside Atoll look for.
var refClasses = map[string]string{
	wire.RelReply: "u-in-reply-to",
	// Outside Atoll a reaction is a reply whose content is an emoji.
	wire.RelReaction: "u-in-reply-to",
	wire.RelQuote:    "u-quotation-of",
}

func staticPost(p *app.Post, profile app.Profile) string {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<article class="h-entry"><div class="p-author">` + authorCard(profile, false) + `</div>`)
	if p.Title != "" {
		b.WriteString(`<h1 class="p-name">` + e(p.Title) + `</h1>`)
	}
	for _, ref := range p.Refs {
		class := refClasses[ref.Rel]
		if class == "" {
			class = "u-mention"
		}
		b.WriteString(`<p><a class="` + class + `" href="` + e(ref.URL) + `">` + e(ref.URL) + `</a></p>`)
	}
	b.WriteString(`<div class="e-content">` + p.HTML + `</div>`)
	for _, m := range p.Media {
		if strings.HasPrefix(m.Mime, "image/") {
			b.WriteString(`<img class="u-photo" src="` + e(m.URL) + `" alt="` + e(m.Alt) + `">`)
		}
	}
	b.WriteString(`<a class="u-url" href="` + e(p.URL) + `"><time class="dt-published" datetime="` + e(p.PublishedAt) + `">` +
		e(p.PublishedAt) + `</time></a></article>`)
	return b.String()
}
