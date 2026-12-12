package app

import (
	"bytes"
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

// sanitizer is applied to everything shown as HTML: the owner's own rendered
// Markdown and, above all, content received from other instances.
var sanitizer = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

func sanitizeHTML(s string) string { return strings.TrimSpace(sanitizer.Sanitize(s)) }

var (
	mentionPattern    = regexp.MustCompile(`(^|[\s(\[{>])@((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63})\b`)
	devMentionPattern = regexp.MustCompile(`(^|[\s(\[{>])@([a-z0-9][a-z0-9.-]*[a-z0-9](?::\d{1,5})?)`)
)

// renderMarkdown turns the owner's Markdown into HTML and returns the domains
// mentioned in it as "@domain".
func (a *App) renderMarkdown(source string) (rendered string, mentions []string) {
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
	if a.cfg.Dev {
		pattern = devMentionPattern
	}
	seen := map[string]bool{}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && (n.DataAtom == atom.A || n.DataAtom == atom.Code || n.DataAtom == atom.Pre) {
			return
		}
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == xhtml.TextNode {
				a.linkMentions(n, c, pattern, seen, &mentions)
			} else {
				walk(c)
			}
			c = next
		}
	}
	walk(root)

	var out bytes.Buffer
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		xhtml.Render(&out, c)
	}
	return sanitizeHTML(out.String()), mentions
}

func (a *App) linkMentions(parent, text *xhtml.Node, pattern *regexp.Regexp, seen map[string]bool, mentions *[]string) {
	matches := pattern.FindAllStringSubmatchIndex(text.Data, -1)
	if len(matches) == 0 {
		return
	}
	data, last := text.Data, 0
	for _, m := range matches {
		domain := data[m[4]:m[5]]
		if a.isSelf(domain) {
			continue
		}
		start := m[4] - 1 // the "@"
		if start > last {
			parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:start]}, text)
		}
		link := &xhtml.Node{Type: xhtml.ElementNode, Data: "a", DataAtom: atom.A,
			Attr: []xhtml.Attribute{{Key: "href", Val: a.homeOf(domain)}}}
		link.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: "@" + domain})
		parent.InsertBefore(link, text)
		last = m[5]
		if !seen[domain] {
			seen[domain] = true
			*mentions = append(*mentions, domain)
		}
	}
	if last == 0 {
		return
	}
	if last < len(data) {
		parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:]}, text)
	}
	parent.RemoveChild(text)
}

var blockAtoms = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Br: true, atom.Li: true, atom.Blockquote: true, atom.Pre: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Tr: true,
}

// plainText reduces HTML to readable text, for feed readers and previews.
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

func escapeHTML(s string) string { return xhtml.EscapeString(s) }

func excerpt(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(clip(s, n)) + "…"
}
