package app

import (
	"bytes"
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

// Content is stored and exchanged as Markdown and becomes HTML only when it
// is shown, so every rendering goes through the sanitizer: other instances'
// Markdown can carry raw HTML.
var sanitizer = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs(atollAttr).Matching(atollAttrValues).OnElements("a")
	return p
}()

// What a summary may look like: a few lines beside a name, not a post.
var summarySanitizer = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowStandardURLs()
	p.AllowElements("p", "br", "strong", "em", "del", "code", "ul", "ol", "li")
	p.AllowAttrs("href").OnElements("a")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs(atollAttr).Matching(atollAttrValues).OnElements("a")
	p.AddSpaceWhenStrippingTag(true)
	return p
}()

func sanitizeHTML(s string) string { return strings.TrimSpace(sanitizer.Sanitize(s)) }

var (
	mentionPattern      = regexp.MustCompile(`(^|[\s(\[{>])@((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63})\b`)
	localMentionPattern = regexp.MustCompile(`(^|[\s(\[{>])@([a-z0-9][a-z0-9.-]*[a-z0-9](?::\d{1,5})?)`)
)

// renderMarkdown turns Markdown into HTML, linking each "@domain", and
// returns the domains mentioned.
func (a *App) renderMarkdown(ctx context.Context, source string) (rendered string, mentions []string) {
	if source == "" {
		return "", nil
	}
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(source), &buf); err != nil {
		return sanitizeHTML(xhtml.EscapeString(source)), nil
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(&buf, root)
	if err != nil {
		return sanitizeHTML(buf.String()), nil
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}

	pattern := mentionPattern
	if a.cfg.DebugLocalhost {
		pattern = localMentionPattern
	}
	var links, mentionLinks []*xhtml.Node
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.DataAtom == atom.A {
			links = append(links, n)
			return
		}
		if n.Type == xhtml.ElementNode && (n.DataAtom == atom.Code || n.DataAtom == atom.Pre) {
			return
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == xhtml.TextNode {
				mentionLinks = append(mentionLinks, linkMentions(n, c, pattern)...)
			} else {
				walk(c)
			}
			c = next
		}
	}
	walk(root)

	seen := map[string]bool{}
	for _, link := range mentionLinks {
		if domain := attr(link, atollAttr); !seen[domain] {
			seen[domain] = true
			mentions = append(mentions, domain)
		}
	}
	a.markAtollLinks(ctx, links, mentionLinks)

	var out bytes.Buffer
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		xhtml.Render(&out, c)
	}
	return sanitizeHTML(out.String()), mentions
}

// RenderSummary renders the summary of a person, a group or a collection. Of
// formatting that has no place there, the text is left.
func (a *App) RenderSummary(ctx context.Context, source string) string {
	if ctx.Value(markdownOnlyKey{}) != nil {
		return ""
	}
	rendered, _ := a.renderMarkdown(ctx, source)
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(rendered), root)
	if err != nil {
		return ""
	}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch n.DataAtom {
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Pre, atom.Tr:
				n.Data, n.DataAtom = "p", atom.P
			case atom.Img:
				*n = xhtml.Node{Type: xhtml.TextNode, Data: attr(n, "alt"), Parent: n.Parent, PrevSibling: n.PrevSibling, NextSibling: n.NextSibling}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	var out bytes.Buffer
	for _, n := range nodes {
		walk(n)
		xhtml.Render(&out, n)
	}
	return strings.TrimSpace(summarySanitizer.Sanitize(out.String()))
}

// linkMentions replaces each "@domain" in text with a link, returning the
// links, which carry the domain in atollAttr until markAtollLinks sets them.
func linkMentions(parent, text *xhtml.Node, pattern *regexp.Regexp) []*xhtml.Node {
	matches := pattern.FindAllStringSubmatchIndex(text.Data, -1)
	if len(matches) == 0 {
		return nil
	}
	var links []*xhtml.Node
	data, last := text.Data, 0
	for _, m := range matches {
		domain := data[m[4]:m[5]]
		start := m[4] - 1 // the "@"
		if start > last {
			parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:start]}, text)
		}
		link := &xhtml.Node{Type: xhtml.ElementNode, Data: "a", DataAtom: atom.A,
			Attr: []xhtml.Attribute{{Key: atollAttr, Val: domain}}}
		link.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: "@" + domain})
		parent.InsertBefore(link, text)
		links = append(links, link)
		last = m[5]
	}
	if last < len(data) {
		parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:]}, text)
	}
	parent.RemoveChild(text)
	return links
}

// atollAttr marks a link to a person, post, group or collection on an Atoll instance,
// which the owner's interface opens within itself instead of on the other
// site. Only links to domains known to run Atoll are marked, since a blog's
// /posts/... looks the same; identifyMentioned learns about the people
// mentioned in what the owner reads.
const atollAttr = "data-atoll"

var atollAttrValues = regexp.MustCompile(`^(person|post|group|collection)$`)

// markAtollLinks marks the links to Atoll instances, mentions included, and
// points mentions at each person's profile page, from what this instance already knows of the
// domains, without fetching anything.
func (a *App) markAtollLinks(ctx context.Context, links, mentionLinks []*xhtml.Node) {
	parsed := make([]*url.URL, len(links))
	var domains []string
	for i, link := range links {
		setAttr(link, atollAttr, "") // one written in the content means nothing
		if u, err := url.Parse(attr(link, "href")); err == nil && u.Scheme == a.cfg.Scheme() && u.Host != "" {
			u.Host = strings.ToLower(u.Host)
			parsed[i] = u
			domains = append(domains, u.Host)
		}
	}
	for _, link := range mentionLinks {
		domains = append(domains, attr(link, atollAttr))
	}
	profiles := a.atollProfiles(ctx, domains)

	for _, link := range mentionLinks {
		domain := attr(link, atollAttr)
		profile, ok := profiles[domain]
		if profile == "" {
			profile = a.homeOf(domain)
		}
		setAttr(link, "href", profile)
		setAttr(link, atollAttr, "")
		if ok {
			setAttr(link, atollAttr, "person")
		}
	}
	for i, link := range links {
		u := parsed[i]
		if u == nil || u.RawQuery != "" || u.Fragment != "" {
			continue
		}
		profile, ok := profiles[u.Host]
		if !ok {
			continue
		}
		kind := ""
		switch parts := strings.Split(strings.Trim(u.Path, "/"), "/"); {
		// The root is someone's page only when their profile is there: with
		// it elsewhere, the domain's root is another website.
		case profile == "" && (u.Path == "" || u.Path == "/"), profile != "" && strings.TrimSuffix(u.String(), "/") == strings.TrimSuffix(profile, "/"):
			kind = "person"
		case len(parts) == 2 && parts[0] == "posts" && itemIDPattern.MatchString(parts[1]):
			kind = "post"
		case len(parts) == 2 && parts[0] == "groups" && itemIDPattern.MatchString(parts[1]):
			kind = "group"
		case len(parts) == 2 && parts[0] == "collections" && itemIDPattern.MatchString(parts[1]):
			kind = "collection"
		}
		setAttr(link, atollAttr, kind)
	}
}

// atollProfiles returns, for each of the domains known to run Atoll, its
// profile page, or "" when that is at "/".
func (a *App) atollProfiles(ctx context.Context, domains []string) map[string]string {
	out := map[string]string{}
	var others []string
	for _, d := range domains {
		if a.isSelf(d) {
			out[d] = ""
			if a.cfg.ProfilePath != "/" {
				out[d] = a.cfg.ProfileURL()
			}
		} else if _, ok := out[d]; !ok {
			others = append(others, d)
		}
	}
	if len(others) == 0 {
		return out
	}
	// A link that is not marked still works, so an error leaves it at that.
	_ = a.each(ctx, `SELECT domain, profile FROM peers WHERE atoll > 0 AND domain IN (`+placeholders(len(others))+`)`, anys(others),
		func(s scanner) error {
			var d, profile string
			if err := s.Scan(&d, &profile); err != nil {
				return err
			}
			out[d] = profile
			return nil
		})
	return out
}

// setAttr sets an attribute, or removes it when val is "".
func setAttr(n *xhtml.Node, key, val string) {
	for i, at := range n.Attr {
		if at.Key == key {
			if val == "" {
				n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
			} else {
				n.Attr[i].Val = val
			}
			return
		}
	}
	if val != "" {
		n.Attr = append(n.Attr, xhtml.Attribute{Key: key, Val: val})
	}
}

var blockAtoms = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.Li: true, atom.Blockquote: true, atom.Pre: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Tr: true,
}

// plainText reduces HTML to readable text, for previews.
func plainText(s string) string {
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == xhtml.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style) {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == xhtml.ElementNode && blockAtoms[n.DataAtom] {
			b.WriteString("\n")
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	lines := strings.Split(b.String(), "\n")
	out := lines[:0]
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// PlainText is content as text without markup, for previews.
func (a *App) PlainText(ctx context.Context, content string) string {
	rendered, _ := a.renderMarkdown(ctx, content)
	return plainText(rendered)
}
