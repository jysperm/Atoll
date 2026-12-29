package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/jysperm/Atoll/internal/wire"
)

// A quoted web page is shown as a card with what its page says of itself in
// Open Graph or Twitter tags. Each reader's instance fetches the page itself,
// when it receives the post or first shows it, and keeps what it found; the
// image is left on the linked site.
const (
	previewFoundAge   = 7 * 24 * time.Hour
	previewMissingAge = 24 * time.Hour
	previewRetry      = 10 * time.Minute
	previewTimeout    = 10 * time.Second
	previewKeep       = 30 * 24 * time.Hour

	maxPreviewTitle       = 200
	maxPreviewDescription = 300
	maxPreviewSite        = 100
	maxPreviewImage       = 2000
	maxPreviewLink        = 2000

	// How long quote_preview waits for an uncached target while writing.
	previewWait = 5 * time.Second

	// X only serves Open Graph metadata to a fixed list of preview crawlers and
	// returns a bare app shell to other User-Agents. YouTube asks servers with
	// other User-Agents to prove that they are no bot, though not every time.
	// Google Maps names the place only to such crawlers.
	// All match Discordbot/2.0 as a substring, allowing Atoll to keep
	// identifying itself first.
	crawlerUserAgent = "Atoll (jysperm/Atoll; like Discordbot/2.0)"
)

// emptyTitles are those of pages that answer 200 but could not show what was
// asked for: YouTube's check for bots, and X when it fails to load a post.
var emptyTitles = []string{"- YouTube", "X on X"}

// LinkPreview is what the page behind a quoted link says of itself.
type LinkPreview struct {
	URL         string `json:"url" jsonschema:"the quoted link"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty" jsonschema:"the page's own picture, on its site"`
	Site        string `json:"site,omitempty" jsonschema:"the site's name, or the host the link leads to"`
}

// QuotedPost is the part of a quoted Atoll post shown in its card.
// Kept separate from Post so the schema stays acyclic and leaves out
// owner-only fields such as audience and reactions.
type QuotedPost struct {
	URL         string    `json:"url"`
	Author      Person    `json:"author"`
	Mine        bool      `json:"mine"`
	Type        string    `json:"type"`
	Title       string    `json:"title,omitempty"`
	Content     string    `json:"content"`
	HTML        string    `json:"html,omitempty"`
	Warning     string    `json:"warning,omitempty" jsonschema:"what its author warns of; the content is hidden until a reader asks for it"`
	Media       []Media   `json:"media,omitempty"`
	Visibility  string    `json:"visibility"`
	Group       *GroupRef `json:"group,omitempty"`
	PublishedAt string    `json:"published_at"`
	Deleted     bool      `json:"deleted,omitempty"`
	// For the owner alone, unlike the rest.
	Translation *Translation `json:"translation,omitempty"`
}

func quotedPost(p *Post) *QuotedPost {
	if !isQuotablePost(p) {
		return nil
	}
	var translation *Translation
	if p.Annotation != nil {
		translation = p.Annotation.Translation
	}
	return &QuotedPost{
		URL:         p.URL,
		Author:      p.Author,
		Mine:        p.Mine,
		Type:        p.Type,
		Title:       p.Title,
		Content:     p.Content,
		HTML:        p.HTML,
		Warning:     p.Warning,
		Media:       p.Media,
		Visibility:  p.Visibility,
		Group:       p.Group,
		PublishedAt: p.PublishedAt,
		Deleted:     p.Deleted,
		Translation: translation,
	}
}

// Quote is something a post quotes, as far as this instance holds it:
// another Atoll post, a web page's preview card, or only the URL.
// Error is populated only by PreviewQuote so the composer can tell the writer
// why no card was loaded (such as 404 Not Found).
type Quote struct {
	URL     string       `json:"url"`
	Post    *QuotedPost  `json:"post,omitempty"`
	Preview *LinkPreview `json:"preview,omitempty"`
	Error   string       `json:"error,omitempty"`
}

type noQuotesKey struct{}
type publicOnlyKey struct{}

// withPublicOnly marks a read as serving an unauthenticated visitor: quote
// loading uses only what is already held locally and triggers no fetches.
func withPublicOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, publicOnlyKey{}, true)
}

// normalLink returns a normalized http(s) URL, or "" for anything else.
func normalLink(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > maxPreviewLink {
		return ""
	}
	return u.String()
}

// looksLikePost reports whether raw has the address shape of an Atoll post.
func (a *App) looksLikePost(raw string) (domain string, local bool, ok bool) {
	if _, ok := a.localItemID(raw); ok {
		return a.cfg.Domain, true, true
	}
	host := a.hostOf(raw)
	if host == "" {
		return "", false, false
	}
	if _, ok := a.remoteItemID(host, raw); ok {
		return host, false, true
	}
	return "", false, false
}

func isQuotablePost(p *Post) bool {
	return p != nil && p.Type != typeReaction && p.Type != typeFollow
}

// PreviewQuote resolves a URL the owner wants to quote while writing: an Atoll
// post if it is one, otherwise its page's preview card, or just the URL.
func (a *App) PreviewQuote(ctx context.Context, rawURL string) (*Quote, error) {
	u := normalLink(strings.TrimSpace(rawURL))
	if u == "" {
		return nil, invalid("%q is not a web address", rawURL)
	}
	noQuotes := context.WithValue(ctx, noQuotesKey{}, true)
	domain, local, isPost := a.looksLikePost(u)
	if isPost {
		if posts, err := a.postsByID(noQuotes, []string{u}); err == nil {
			if qp := quotedPost(posts[u]); qp != nil {
				return &Quote{URL: u, Post: qp}, nil
			}
		}
		if local {
			return &Quote{URL: u, Error: "404 Not Found"}, nil
		}
		fetchCtx, cancel := context.WithTimeout(ctx, previewWait)
		_, err := a.fetchItem(fetchCtx, domain, u)
		cancel()
		if err == nil {
			if posts, err := a.postsByID(noQuotes, []string{u}); err == nil {
				if qp := quotedPost(posts[u]); qp != nil {
					return &Quote{URL: u, Post: qp}, nil
				}
			}
			return &Quote{URL: u, Error: "No preview available"}, nil
		}
		// An Atoll instance answered 404 (deleted or not shared with us):
		// do not fall back to scraping HTML for it.
		if errors.Is(err, ErrNotFound) {
			return &Quote{URL: u, Error: "404 Not Found"}, nil
		}
	}

	known, _ := a.knownPreviews(ctx, []string{u})
	if pr := known[u]; pr != nil {
		return &Quote{URL: u, Preview: pr}, nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, previewWait)
	defer cancel()
	p, status, err := a.fetchPreviewInfo(fetchCtx, u)
	if err != nil {
		if status >= 400 {
			return &Quote{URL: u, Error: fmt.Sprintf("HTTP %d", status)}, nil
		}
		return &Quote{URL: u, Error: "Could not reach page"}, nil
	}
	a.savePreview(ctx, u, p)
	if p != nil {
		return &Quote{URL: u, Preview: p}, nil
	}
	if status == http.StatusNotFound {
		return &Quote{URL: u, Error: "404 Not Found"}, nil
	}
	if status >= 400 {
		return &Quote{URL: u, Error: fmt.Sprintf("HTTP %d", status)}, nil
	}
	return &Quote{URL: u, Error: "No preview available"}, nil
}

// attachQuotes fills Quotes on posts from what this instance already holds
// (own or cached Atoll posts and cached page previews), and fetches missing
// targets in the background when serving the owner.
func (a *App) attachQuotes(ctx context.Context, posts []*Post) {
	if ctx.Value(noQuotesKey{}) != nil {
		return
	}
	var postURLs, checkURLs []string
	seenPost := map[string]bool{}
	seenCheck := map[string]bool{}
	perPost := make([][]string, len(posts))
	anyQuote := false
	for i, p := range posts {
		if p.Deleted {
			continue
		}
		for _, r := range p.Refs {
			if r.Rel != wire.RelQuote {
				continue
			}
			anyQuote = true
			perPost[i] = append(perPost[i], r.URL)
			if _, _, ok := a.looksLikePost(r.URL); ok && !seenPost[r.URL] {
				seenPost[r.URL] = true
				postURLs = append(postURLs, r.URL)
			}
		}
	}
	if !anyQuote {
		return
	}

	knownPosts, _ := a.postsByID(context.WithValue(ctx, noQuotesKey{}, true), postURLs)
	for u, p := range knownPosts {
		if !isQuotablePost(p) {
			delete(knownPosts, u)
		}
	}
	for _, urls := range perPost {
		for _, u := range urls {
			if knownPosts[u] != nil || seenCheck[u] {
				continue
			}
			if _, local, ok := a.looksLikePost(u); ok && local {
				continue
			}
			seenCheck[u] = true
			checkURLs = append(checkURLs, u)
		}
	}
	knownPrev, stale := a.knownPreviews(ctx, checkURLs)

	for i, p := range posts {
		urls := perPost[i]
		if len(urls) == 0 {
			continue
		}
		p.Quotes = make([]Quote, len(urls))
		for j, u := range urls {
			q := Quote{URL: u}
			if qp := quotedPost(knownPosts[u]); qp != nil {
				q.Post = qp
			} else if pr := knownPrev[u]; pr != nil {
				q.Preview = pr
			}
			p.Quotes[j] = q
		}
	}

	if ctx.Value(publicOnlyKey{}) == nil {
		a.fetchQuoteTargets(stale)
	}
}

// knownPreviews returns the cards kept for links, and the links not looked
// at lately.
func (a *App) knownPreviews(ctx context.Context, links []string) (known map[string]*LinkPreview, stale []string) {
	known = map[string]*LinkPreview{}
	if len(links) == 0 {
		return known, nil
	}
	fresh := map[string]bool{}
	now := a.now()
	a.each(ctx, `SELECT url, found, title, description, image, site, fetched_at FROM link_previews WHERE url IN (`+placeholders(len(links))+`)`,
		anys(links), func(s scanner) error {
			p := &LinkPreview{}
			var found bool
			var fetchedAt int64
			if err := s.Scan(&p.URL, &found, &p.Title, &p.Description, &p.Image, &p.Site, &fetchedAt); err != nil {
				return err
			}
			if found {
				known[p.URL] = p
			}
			maxAge := previewMissingAge
			if found {
				maxAge = previewFoundAge
			}
			fresh[p.URL] = now.Sub(time.UnixMilli(fetchedAt)) < maxAge
			return nil
		})
	for _, link := range links {
		if !fresh[link] {
			stale = append(stale, link)
		}
	}
	return known, stale
}

// prefetchQuotes fetches what newly received items quote in the background.
func (a *App) prefetchQuotes(ctx context.Context, items []wire.Item) {
	var postURLs, urls []string
	seen := map[string]bool{}
	for i := range items {
		meta := items[i].Meta()
		if meta.Deleted {
			continue
		}
		for _, r := range meta.Refs {
			if r.Rel != wire.RelQuote || seen[r.URL] {
				continue
			}
			u := normalLink(r.URL)
			if u == "" {
				continue
			}
			seen[r.URL] = true
			if _, local, ok := a.looksLikePost(u); ok {
				if local {
					continue
				}
				postURLs = append(postURLs, u)
			}
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return
	}
	knownPosts, _ := a.postsByID(context.WithValue(ctx, noQuotesKey{}, true), postURLs)
	var remaining []string
	for _, u := range urls {
		if !isQuotablePost(knownPosts[u]) {
			remaining = append(remaining, u)
		}
	}
	_, stale := a.knownPreviews(ctx, remaining)
	a.fetchQuoteTargets(stale)
}

// fetchQuoteTargets resolves quoted URLs in the background: URLs shaped like
// Atoll posts are fetched as items first, falling back to page preview metadata
// when the host is not an Atoll instance.
func (a *App) fetchQuoteTargets(urls []string) <-chan struct{} {
	var claimed []string
	for _, u := range urls {
		if a.claim("preview "+u, previewRetry) {
			claimed = append(claimed, u)
		}
	}
	if len(claimed) == 0 {
		return nil
	}
	return a.refreshInBackground(func(ctx context.Context) {
		a.parallel(claimed, func(u string) {
			if domain, local, isPost := a.looksLikePost(u); isPost {
				if local {
					return
				}
				_, err := a.fetchItem(ctx, domain, u)
				if err == nil || errors.Is(err, ErrNotFound) {
					return
				}
			}
			a.storePreview(ctx, u)
		})
	})
}

func (a *App) storePreview(ctx context.Context, link string) {
	asked := a.now()
	p, _, err := a.fetchPreviewInfo(ctx, link)
	if p == nil {
		// A card outlives its page: it stays as it is, and the page is asked
		// again as soon as one without a card would be.
		res, dbErr := a.db.ExecContext(ctx, `UPDATE link_previews SET fetched_at = ? WHERE url = ? AND found`,
			asked.Add(previewMissingAge-previewFoundAge).UnixMilli(), link)
		if dbErr != nil {
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return
		}
	}
	if err != nil {
		return
	}
	a.savePreview(ctx, link, p)
}

func (a *App) savePreview(ctx context.Context, link string, p *LinkPreview) {
	found := p != nil
	if !found {
		p = &LinkPreview{}
	}
	a.db.ExecContext(ctx, `
		INSERT INTO link_previews (url, found, title, description, image, site, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (url) DO UPDATE SET found = excluded.found, title = excluded.title, description = excluded.description,
			image = excluded.image, site = excluded.site, fetched_at = excluded.fetched_at`,
		link, found, p.Title, p.Description, p.Image, p.Site, a.nowMs())
}

var googleHost = regexp.MustCompile(`^(www\.|maps\.)?google\.[a-z]{2,3}(\.[a-z]{2})?$`)

func isGoogleMaps(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	if host == "maps.app.goo.gl" {
		return true
	}
	return googleHost.MatchString(host) &&
		(strings.HasPrefix(host, "maps.") || u.Path == "/maps" || strings.HasPrefix(u.Path, "/maps/"))
}

func (a *App) previewRequest(ctx context.Context, link string) request {
	r := request{url: link, accept: "text/html"}
	u, err := url.Parse(link)
	if err != nil {
		return r
	}
	switch strings.ToLower(u.Hostname()) {
	case "x.com", "www.x.com", "mobile.x.com", "twitter.com", "www.twitter.com", "mobile.twitter.com",
		"youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
		r.userAgent = crawlerUserAgent
	}
	if isGoogleMaps(u) {
		r.userAgent = crawlerUserAgent
		// Without a language, Google uses that of the country the server is in.
		// It does the same for "en" and "en-US", but not for "en-GB".
		language := a.Language(ctx)
		if language == "en" {
			language = "en-GB"
		}
		r.header = http.Header{"Accept-Language": {language}}
	}
	return r
}

// fetchPreviewInfo reads what a page says of itself along with its HTTP status.
// It returns a nil preview and nil error when the page gave nothing usable, and
// a non-nil error when it should be asked again soon.
func (a *App) fetchPreviewInfo(ctx context.Context, link string) (*LinkPreview, int, error) {
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	res, err := a.do(withRedirects(ctx), a.previewRequest(ctx, link))
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return nil, res.StatusCode, errors.New(http.StatusText(res.StatusCode))
	}
	contentType := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK || !strings.Contains(contentType, "html") {
		return nil, res.StatusCode, nil
	}
	body, err := charset.NewReader(io.LimitReader(res.Body, maxHTMLSize), contentType)
	if err != nil {
		return nil, res.StatusCode, nil
	}
	tags, title := pageMeta(body)
	first := func(names ...string) string {
		for _, name := range names {
			if v := oneLine(tags[name]); v != "" {
				return v
			}
		}
		return ""
	}
	p := &LinkPreview{
		URL:         link,
		Title:       clip(first("og:title", "twitter:title"), maxPreviewTitle),
		Description: clip(first("og:description", "twitter:description", "description"), maxPreviewDescription),
		Site:        clip(first("og:site_name"), maxPreviewSite),
	}
	if p.Title == "" {
		p.Title = clip(oneLine(title), maxPreviewTitle)
	}
	if p.Title == "" || slices.Contains(emptyTitles, p.Title) {
		return nil, res.StatusCode, nil
	}
	final := res.Request.URL
	if p.Site == "" {
		p.Site = strings.TrimPrefix(final.Hostname(), "www.")
	}
	if image := first("og:image", "og:image:url", "og:image:secure_url", "twitter:image", "twitter:image:src"); image != "" {
		if u, err := final.Parse(image); err == nil && (u.Scheme == "https" || u.Scheme == "http") && len(u.String()) <= maxPreviewImage {
			p.Image = u.String()
		}
	}
	return p, res.StatusCode, nil
}

// pageMeta reads the <meta> tags and the title in a page's head. The first
// of each name counts.
func pageMeta(r io.Reader) (tags map[string]string, title string) {
	tags = map[string]string{}
	z := xhtml.NewTokenizer(r)
	inTitle := false
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return tags, title
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "body":
				return tags, title
			case "title":
				inTitle = title == ""
			case "meta":
				var name, content string
				for _, at := range t.Attr {
					switch at.Key {
					case "property", "name":
						if name == "" {
							name = strings.ToLower(strings.TrimSpace(at.Val))
						}
					case "content":
						content = at.Val
					}
				}
				if _, ok := tags[name]; name != "" && !ok {
					tags[name] = content
				}
			}
		case xhtml.TextToken:
			if inTitle {
				title += string(z.Text())
			}
		case xhtml.EndTagToken:
			switch t := z.Token(); t.Data {
			case "title":
				inTitle = false
			case "head":
				return tags, title
			}
		}
	}
}
