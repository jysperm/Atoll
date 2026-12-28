package server

import (
	"context"
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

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
	if r.URL.Path == "/" && s.cfg.ProfilePath != "/" {
		http.NotFound(w, r)
		return
	}
	if s.cfg.ProfilePath != "/" && r.URL.Path == s.cfg.ProfilePath+"/" {
		target := s.cfg.ProfilePath
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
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
			if name == "assets/sw.js" {
				w.Header().Set("Cache-Control", "no-cache")
			} else if strings.HasPrefix(name, "assets/") {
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

	index, owner := s.index, s.isOwner(r)
	if !owner {
		// To visitors this is the owner's site, to the owner it is Atoll.
		if tab, home, err := s.app.OwnerIcons(r.Context()); err != nil {
			s.log.Warn("making the icon of the site", "error", err)
		} else {
			index = strings.NewReplacer(`"/icon-64.png"`, `"`+tab+`"`, `"/icon-192.png"`, `"`+home+`"`).Replace(index)
		}
	}
	head, root, found := s.pageContent(r.Context(), r.URL.Path, r.URL.Query(), owner)
	if root != "" {
		head += staticStyle
	}
	page := strings.Replace(index, headSlot, head, 1)
	// The interface reads its language from here.
	page = strings.Replace(page, `<html lang="en">`, `<html lang="`+s.app.Language(r.Context())+`">`, 1)
	page = strings.Replace(page, rootSlot, root, 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Add("Link", `<`+s.cfg.BaseURL()+`/webmention>; rel="webmention"`)
	// What a visitor cannot see looks the same as what does not exist. The
	// owner's interface can show more than is known here.
	if !found && !owner {
		w.WriteHeader(http.StatusNotFound)
	}
	w.Write([]byte(page))
}

func (s *Server) handleLanguageSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Language string `json:"language"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)
	if err := s.app.SetLanguage(r.Context(), in.Language); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"language": in.Language})
}

// appPages are the first parts of the paths that the interface in web/ shows
// something at, besides those that pageContent knows more about.
var appPages = []string{"timeline", "notifications", "groups", "manage-groups", "people", "insights", "settings", "login", "setup",
	// The consent page of OAuth, at /oauth/authorize.
	"oauth"}

type pageMeta struct {
	site        string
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
	tag("property", "og:site_name", m.site)
	card := "summary"
	if m.image != "" && m.kind == "article" {
		card = "summary_large_image"
	}
	tag("name", "twitter:card", card)
	if m.url != "" {
		b.WriteString(`<link rel="canonical" href="` + e(m.url) + `">` + "\n")
	}
	// application/json too, as JSON Feed 1.0 had it: NetNewsWire and other
	// older readers do not take application/feed+json for a feed.
	for _, kind := range []string{wire.FeedContentType, "application/json"} {
		b.WriteString(`<link rel="alternate" type="` + kind + `" title="Feed" href="` + e(feedURL) + `">` + "\n")
	}
	return b.String()
}

// pageContent returns what goes into the page at a path, and whether there is
// anything public there or it is one of the interface's own pages. Of the
// query it reads tab, the tab of the owner's page that the interface shows,
// and before, for further pages of a list: the interface loads those itself,
// but readers without JavaScript need a link.
func (s *Server) pageContent(ctx context.Context, urlPath string, query url.Values, owner bool) (head, root string, found bool) {
	profile := s.app.Profile(ctx)
	feedURL := s.cfg.BaseURL() + "/feed.json"
	meta := pageMeta{site: s.cfg.Domain, title: s.cfg.Domain, kind: "website"}
	if owner {
		meta.title = "Atoll"
	}

	switch {
	case urlPath == s.cfg.ProfilePath:
		found = true
		meta.title = profile.Name + " (@" + profile.Domain + ")"
		meta.description = s.app.PlainText(ctx, profile.Summary)
		meta.image = profile.Avatar
		meta.kind = "profile"
		tab, page := query.Get("tab"), url.Values{}
		if tab != "replies" {
			tab = "posts"
		} else {
			page.Set("tab", tab)
		}
		var b strings.Builder
		b.WriteString(`<main class="h-feed">` + authorCard(profile, s.app.RenderSummary(ctx, profile.Summary), s.app.ProfileDocument(ctx, "").Details, s.cfg.ProfilePath))
		if list, err := s.app.PublicCollections(ctx); err == nil && len(list) > 0 {
			b.WriteString(`<h2>Collections</h2><ul>`)
			for _, c := range list {
				b.WriteString(`<li><a href="` + html.EscapeString(c.URL) + `">` + html.EscapeString(c.Name) + `</a></li>`)
			}
			b.WriteString(`</ul>`)
		}
		b.WriteString(`<h2>` + tabHeadings[tab] + `</h2>`)
		if list, err := s.app.PublicTimeline(ctx, tab, query.Get("before"), 20); err == nil {
			for _, p := range list.Posts {
				b.WriteString(staticPost(&p.Post, entry{}))
			}
			b.WriteString(olderLink(s.cfg.ProfileURL(), page, list.Next))
		}
		b.WriteString(`</main>`)
		root = b.String()
		if before := query.Get("before"); before != "" {
			page.Set("before", before)
		}
		meta.url = withQuery(s.cfg.ProfileURL(), page)

	case strings.HasPrefix(urlPath, "/posts/"):
		thread, err := s.app.PublicThread(ctx, strings.TrimPrefix(urlPath, "/posts/"))
		if err != nil {
			// Not public, or not there: say nothing either way. The owner's
			// own interface loads it through the API.
			break
		}
		found = true
		p := thread.Post
		text := strings.Join(strings.Fields(s.app.PlainText(ctx, p.Content)), " ")
		if p.Warning != "" {
			text = app.WarningText(p.Warning)
		}
		meta.title = profile.Name + ": " + excerpt(text, 70)
		if p.Title != "" {
			meta.title = p.Title + " · " + profile.Name
			meta.kind = "article"
		}
		meta.description = clipString(text, 300)
		meta.url = p.URL
		for _, m := range p.Media {
			if p.Warning == "" && strings.HasPrefix(m.Mime, "image/") {
				meta.image = shownImage(m)
				meta.kind = "article"
				break
			}
		}
		var replies strings.Builder
		if len(thread.Replies) > 0 {
			replies.WriteString(`<section><h2>Replies</h2>`)
		}
		for _, r := range thread.Replies {
			if r.Post == nil {
				// A page outside Atoll, or a reply whose content is not here.
				title := r.Title
				if title == "" {
					title = r.URL
				}
				replies.WriteString(`<article class="p-comment h-cite"><a class="u-url p-name" href="` + html.EscapeString(r.URL) + `">` +
					html.EscapeString(title) + `</a></article>`)
				continue
			}
			var nested strings.Builder
			for _, n := range r.Replies {
				nested.WriteString(staticPost(n, entry{reply: true}))
			}
			if r.More > 0 {
				nested.WriteString(`<p class="meta"><a href="` + html.EscapeString(r.Post.URL) + `">` + plural(r.More, "more reply", "more replies") + `</a></p>`)
			}
			replies.WriteString(staticPost(r.Post, entry{reply: true, inner: nested.String()}))
		}
		if len(thread.Replies) > 0 {
			replies.WriteString(`</section>`)
		}
		root = `<main>` + staticPost(p, entry{page: true, inner: replies.String()}) + `</main>`

	case strings.HasPrefix(urlPath, "/groups/"):
		slug, about := strings.CutSuffix(strings.TrimPrefix(urlPath, "/groups/"), "/about")
		before := ""
		if !about {
			before = query.Get("before")
		}
		g, err := s.app.PublicGroup(ctx, slug, before)
		if err != nil {
			break
		}
		found = true
		meta.title = g.Group.Name + " · a group by " + profile.Name
		meta.description = s.app.PlainText(ctx, g.Group.Summary)
		meta.image = g.Group.Icon
		meta.url = g.Group.URL
		var b strings.Builder
		b.WriteString(`<main class="h-feed"><header><h1 class="p-name">` + html.EscapeString(g.Group.Name) + `</h1>`)
		if g.Group.SummaryHTML != "" {
			b.WriteString(`<div class="p-summary">` + g.Group.SummaryHTML + `</div>`)
		}
		b.WriteString(`<p class="meta">A group by <a rel="author" href="` + html.EscapeString(s.cfg.ProfileURL()) + `">` + html.EscapeString(profile.Name) + `</a></p></header>`)
		for _, p := range g.Posts {
			b.WriteString(staticPost(&p.Post, entry{inGroup: true}))
		}
		b.WriteString(olderLink(g.Group.URL, url.Values{}, g.Next))
		b.WriteString(`</main>`)
		root = b.String()

	case strings.HasPrefix(urlPath, "/collections/"):
		after := query.Get("after")
		page, err := s.app.PublicCollection(ctx, strings.TrimPrefix(urlPath, "/collections/"), after, 0)
		if err != nil {
			break
		}
		found = true
		c := page.Collection
		meta.title = c.Name + " · " + profile.Name
		meta.description = s.app.PlainText(ctx, c.Summary)
		if meta.description == "" {
			meta.description = strings.Join(c.Titles, " · ")
		}
		if len(c.Images) > 0 {
			meta.image = c.Images[0]
			meta.kind = "article"
		}
		meta.url = c.URL
		if after != "" {
			meta.url = withQuery(c.URL, url.Values{"after": {after}})
		}
		feedURL = c.URL + ".json"
		var b strings.Builder
		b.WriteString(`<main class="h-feed"><header><h1 class="p-name">` + html.EscapeString(c.Name) + `</h1>`)
		if c.SummaryHTML != "" {
			b.WriteString(`<div class="p-summary">` + c.SummaryHTML + `</div>`)
		}
		b.WriteString(`<p class="meta">A collection by <a rel="author" href="` + html.EscapeString(s.cfg.ProfileURL()) + `">` + html.EscapeString(profile.Name) + `</a></p></header>`)
		for _, p := range page.Posts {
			b.WriteString(staticPost(&p.Post, entry{}))
		}
		if page.Next != "" {
			b.WriteString(`<p><a rel="next" href="` + html.EscapeString(withQuery(c.URL, url.Values{"after": {page.Next}})) + `">More posts</a></p>`)
		}
		b.WriteString(`</main>`)
		root = b.String()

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

var detailNames = map[string]string{"alt-name": "Also known as", "gender": "Gender", "birthday": "Birthday",
	"location": "Lives in", "hometown": "From", "timezone": "Time zone", "job-title": "Job title", "company": "Company",
	"school": "School", "major": "Studied", "language": "Speaks", "link": "Link"}

func authorCard(profile app.Profile, summary string, details []wire.Detail, profilePath string) string {
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<header class="p-author h-card">`)
	if profile.Avatar != "" {
		b.WriteString(`<img class="u-photo" src="` + e(profile.Avatar) + `" alt="" width="96" height="96">`)
	}
	b.WriteString(`<h1><a class="p-name u-url" rel="author" href="` + e(profilePath) + `">` + e(profile.Name) + `</a></h1>`)
	if summary != "" {
		b.WriteString(`<div class="p-note">` + summary + `</div>`)
	}
	if len(details) > 0 {
		b.WriteString(`<ul class="meta">`)
		for _, d := range details {
			name := detailNames[d.Field]
			if name == "" {
				name = d.Label
			}
			b.WriteString(`<li>` + e(name) + `: `)
			if d.Field == "link" {
				// Other sites check with rel="me" that a link to here is the owner's.
				b.WriteString(`<a class="u-url" rel="me" href="` + e(d.Value) + `">` + e(shortURL(d.Value)) + `</a>`)
			} else {
				b.WriteString(e(d.Value))
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</header>`)
	return b.String()
}

var tabHeadings = map[string]string{"posts": "Posts", "replies": "Replies"}

func olderLink(base string, query url.Values, next string) string {
	if next == "" {
		return ""
	}
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("before", next)
	return `<p><a rel="next" href="` + html.EscapeString(withQuery(base, q)) + `">Older posts</a></p>`
}

func withQuery(base string, query url.Values) string {
	if len(query) == 0 {
		return base
	}
	return base + "?" + query.Encode()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// refClasses maps relations to the microformats2 properties that Webmention
// receivers outside Atoll look for.
var refClasses = map[string]string{
	wire.RelReply: "u-in-reply-to",
	// Outside Atoll a reaction is a reply whose content is an emoji.
	wire.RelReaction: "u-in-reply-to",
	wire.RelQuote:    "u-quotation-of",
}

var refWords = map[string]string{wire.RelReply: "Replying to", wire.RelQuote: "Quoting"}

// entry says where a post is written. Static copies are plain HTML, marked
// up with microformats2 for Webmention receivers outside Atoll.
type entry struct {
	page    bool   // the post the page is about, whose title is the page's heading
	reply   bool   // under the post it replies to, which need not be named again
	inGroup bool   // on the page of its group, which need not be named again
	inner   string // what goes inside the post's entry, such as its replies
}

// shownImage is the address of the copy that the interface shows. The browser
// starts on the images of the static copy before the interface takes its
// place, and should not load two of each.
func shownImage(m app.Media) string {
	if m.Thumbnail != "" {
		return m.Thumbnail
	}
	return m.URL
}

func staticPost(p *app.Post, at entry) string {
	e := html.EscapeString
	var b strings.Builder
	class := "h-entry"
	if at.reply {
		class = "p-comment h-entry"
	}
	b.WriteString(`<article class="` + class + `">`)
	heading := "h2"
	if at.page {
		heading = "h1"
	}
	if p.Title != "" {
		b.WriteString(`<` + heading + ` class="p-name">` + e(p.Title) + `</` + heading + `>`)
	}
	name := p.Author.Name
	if name == "" {
		name = p.Author.Domain
	}
	authorURL := p.Author.Profile
	if authorURL == "" {
		authorURL = homeOf(p.URL)
	}
	b.WriteString(`<p class="meta"><a class="p-author h-card" rel="author" href="` + e(authorURL) + `">` + e(name) + `</a> · ` +
		`<a class="u-url" href="` + e(p.URL) + `"><time class="dt-published" datetime="` + e(p.PublishedAt) + `">` + e(dateOf(p.PublishedAt)) + `</time></a>`)
	if p.Group != nil && !at.inGroup {
		group := p.Group.Name
		if group == "" {
			group = p.Group.URL
		}
		b.WriteString(` · in <a href="` + e(p.Group.URL) + `">` + e(group) + `</a>`)
	}
	if p.Location != nil {
		b.WriteString(` · <span class="p-location">` + e(p.Location.Label) + `</span>`)
	}
	b.WriteString(`</p>`)
	var folded strings.Builder
	for _, ref := range p.Refs {
		word := refWords[ref.Rel]
		if ref.Rel == wire.RelReply && at.reply {
			continue
		}
		class := refClasses[ref.Rel]
		if class == "" {
			class = "u-mention"
			word = "Mentions"
			// Someone mentioned in the text is linked there already. The link
			// is all a Webmention receiver outside Atoll checks for.
			if strings.Contains(p.HTML, `href="`+e(ref.URL)+`"`) {
				continue
			}
		}
		out := &b
		if p.Warning != "" && ref.Rel == wire.RelQuote {
			out = &folded
		}
		out.WriteString(`<p class="meta">` + word + ` <a class="` + class + `" href="` + e(ref.URL) + `">` + e(shortURL(ref.URL)) + `</a></p>`)
	}
	if p.Warning != "" {
		b.WriteString(`<details><summary>` + e(app.WarningText(p.Warning)) + `</summary>` + folded.String())
	}
	b.WriteString(`<div class="e-content">` + p.HTML + `</div>`)
	for _, m := range p.Media {
		if strings.HasPrefix(m.Mime, "image/") {
			b.WriteString(`<img class="u-photo" loading="lazy" src="` + e(shownImage(m)) + `" alt="` + e(m.Alt) + `">`)
		}
	}
	if p.Warning != "" {
		b.WriteString(`</details>`)
	}
	b.WriteString(at.inner + `</article>`)
	return b.String()
}

func homeOf(postURL string) string {
	if u, err := url.Parse(postURL); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host + "/"
	}
	return "/"
}

func shortURL(s string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
}

func dateOf(t string) string {
	if d, err := time.Parse(time.RFC3339, t); err == nil {
		return d.UTC().Format("2 Jan 2006")
	}
	return t
}

// staticStyle makes the static copy readable for people without
// JavaScript. The interface's own styles reset what browsers do by default.
const staticStyle = `<style>
#root>main{max-width:40rem;margin:0 auto;padding:2rem 1rem;line-height:1.55}
#root>main h1{font-size:1.6rem;font-weight:700;line-height:1.25;margin:.5rem 0}
#root>main h2{font-size:1.2rem;font-weight:600;margin:1.25rem 0 .5rem}
#root>main a{text-decoration:underline;text-underline-offset:2px}
#root>main p,#root>main pre,#root>main blockquote{margin:.5rem 0}
#root>main ul{list-style:disc;padding-left:1.5rem}
#root>main ol{list-style:decimal;padding-left:1.5rem}
#root>main img{max-width:100%;height:auto;border-radius:.5rem;margin:.5rem 0}
#root>main header img{border-radius:50%}
#root>main article{border-top:1px solid rgb(128 128 128/.3);padding:1rem 0}
#root>main article article{margin-left:1.5rem;padding-bottom:0}
#root>main .meta{font-size:.875rem;opacity:.7;margin:.25rem 0}
#root>main>article:first-child{border-top:0;padding-top:0}
#root>main h1 a{text-decoration:none}
#root>main .e-content :is(h1,h2,h3,h4){font-size:1rem;font-weight:600;margin:1rem 0 .25rem}
</style>
`
