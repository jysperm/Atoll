package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/jysperm/Atoll/internal/wire"
)

// A link in a post is shown as a card with what its page says of itself in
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

	// For the owner choosing a link while writing.
	maxLinkChoices = 10
	previewWait    = 5 * time.Second
)

// LinkPreview is what the page behind a post's link says of itself.
type LinkPreview struct {
	URL         string `json:"url" jsonschema:"the link in the post"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty" jsonschema:"the page's own picture, on its site"`
	Site        string `json:"site,omitempty" jsonschema:"the site's name, or the host the link leads to"`
}

// previewLink returns the link of a post that gets a card: the one its
// author chose, or by default the first web link in the text. By default,
// articles and posts with attachments have something else to show, so they
// get none. A post that quotes something shows that instead, whatever the
// author chose.
func previewLink(typ, content string, hasMedia bool, refs []wire.Ref, chosen *string) string {
	for _, r := range refs {
		if r.Rel == wire.RelQuote {
			return ""
		}
	}
	links := contentLinks(content)
	if chosen != nil {
		if *chosen == "" || slices.Contains(links, *chosen) {
			return *chosen
		}
		// Not one of the links: as if the author had not chosen.
	}
	if typ == "article" || hasMedia || len(links) == 0 {
		return ""
	}
	return links[0]
}

// contentLinks returns the web links in Markdown text, in order, without
// those of images, code or mentions.
func contentLinks(content string) []string {
	if content == "" {
		return nil
	}
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	var links []string
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest string
		switch n := n.(type) {
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			dest = string(n.Destination)
		case *ast.AutoLink:
			if n.AutoLinkType == ast.AutoLinkURL {
				dest = string(n.URL(source))
			}
		default:
			return ast.WalkContinue, nil
		}
		if link := normalLink(dest); link != "" && !slices.Contains(links, link) {
			links = append(links, link)
		}
		return ast.WalkSkipChildren, nil
	})
	return links
}

// normalLink returns a web link as links are compared, or "" for anything else.
func normalLink(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > maxPreviewLink {
		return ""
	}
	return u.String()
}

func itemPreviewLink(item *wire.Item) string {
	meta := item.Meta()
	if meta.Deleted || item.ContentText == nil {
		return ""
	}
	return previewLink(meta.Type, *item.ContentText, len(item.Attachments) > 0, meta.Refs, meta.Preview)
}

// LinkChoice is a link in text being written, with its card when its page has one.
type LinkChoice struct {
	URL     string       `json:"url"`
	Preview *LinkPreview `json:"preview,omitempty"`
}

// ContentLinks gives the links in text the owner is writing, with their
// cards, so that they can choose which one has the card. Pages not looked at
// lately are fetched, waiting a little for them.
func (a *App) ContentLinks(ctx context.Context, content string) []LinkChoice {
	links := contentLinks(content)
	if len(links) > maxLinkChoices {
		links = links[:maxLinkChoices]
	}
	_, stale := a.knownPreviews(ctx, links)
	if done := a.fetchPreviews(stale); done != nil {
		select {
		case <-done:
		case <-time.After(previewWait):
		case <-ctx.Done():
		}
	}
	known, _ := a.knownPreviews(ctx, links)
	out := make([]LinkChoice, len(links))
	for i, link := range links {
		out[i] = LinkChoice{URL: link, Preview: known[link]}
	}
	return out
}

// attachPreviews gives posts the cards of their links that are known, and
// fetches the others in the background, to be shown next time.
func (a *App) attachPreviews(ctx context.Context, posts []*Post) {
	byLink := map[string][]*Post{}
	var links []string
	for _, p := range posts {
		if p.Deleted {
			continue
		}
		link := previewLink(p.Type, p.Content, len(p.Media) > 0, p.Refs, p.PreviewLink)
		if link == "" {
			continue
		}
		if byLink[link] == nil {
			links = append(links, link)
		}
		byLink[link] = append(byLink[link], p)
	}
	known, stale := a.knownPreviews(ctx, links)
	for link, preview := range known {
		for _, p := range byLink[link] {
			p.Preview = preview
		}
	}
	a.fetchPreviews(stale)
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

// prefetchPreviews fetches the cards of newly received items in the background.
func (a *App) prefetchPreviews(ctx context.Context, items []wire.Item) {
	var links []string
	for i := range items {
		if link := itemPreviewLink(&items[i]); link != "" {
			links = append(links, link)
		}
	}
	_, stale := a.knownPreviews(ctx, links)
	a.fetchPreviews(stale)
}

// fetchPreviews fetches pages in the background. A page that could not be
// reached is asked again only after a while. The channel returned, nil when
// nothing is fetched, is closed when it is done.
func (a *App) fetchPreviews(links []string) <-chan struct{} {
	var claimed []string
	for _, link := range links {
		if a.claim("preview "+link, previewRetry) {
			claimed = append(claimed, link)
		}
	}
	if len(claimed) == 0 {
		return nil
	}
	return a.refreshInBackground(func(ctx context.Context) {
		a.parallel(claimed, func(link string) {
			p, err := a.fetchPreview(ctx, link)
			if err != nil {
				return
			}
			found := p != nil
			if !found {
				p = &LinkPreview{}
			}
			a.db.ExecContext(ctx, `
				INSERT INTO link_previews (url, found, title, description, image, site, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (url) DO UPDATE SET found = excluded.found, title = excluded.title, description = excluded.description,
					image = excluded.image, site = excluded.site, fetched_at = excluded.fetched_at`,
				link, found, p.Title, p.Description, p.Image, p.Site, a.nowMs())
		})
	})
}

// fetchPreview reads what a page says of itself. It returns nil when the
// page says nothing usable, and an error when it should be asked again soon.
func (a *App) fetchPreview(ctx context.Context, link string) (*LinkPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	res, err := a.do(withRedirects(ctx), request{url: link, accept: "text/html"})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New(http.StatusText(res.StatusCode))
	}
	contentType := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK || !strings.Contains(contentType, "html") {
		return nil, nil
	}
	body, err := charset.NewReader(io.LimitReader(res.Body, maxHTMLSize), contentType)
	if err != nil {
		return nil, nil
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
	if p.Title == "" {
		return nil, nil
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
	return p, nil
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
