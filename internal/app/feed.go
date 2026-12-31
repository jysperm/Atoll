package app

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

const (
	feedPageSize = 50
	// A page also ends once it is this large, whatever the number of items:
	// long articles and long reply lists must not make a response that
	// readers refuse for its size (see maxDocumentSize).
	feedPageBytes = 1 << 20
	// The most replies and reactions listed for one item.
	maxListedReplies = 1000
)

type FeedQuery struct {
	// Requester is the verified signer, or "" for an anonymous request.
	Requester string
	Groups    []string
	// Since is an RFC 3339 time; see newSince.
	Since  string
	Before string
}

func pageCursor(publishedAt int64, id string) string {
	return strconv.FormatInt(publishedAt, 36) + "." + id
}

func parsePageCursor(s string) (int64, string, error) {
	t, id, ok := strings.Cut(s, ".")
	n, err := strconv.ParseInt(t, 36, 64)
	if !ok || err != nil {
		return 0, "", invalid("invalid page cursor")
	}
	return n, id, nil
}

func (a *App) Feed(ctx context.Context, q FeedQuery) (*wire.Feed, error) {
	profile := a.Profile(ctx)
	feed := &wire.Feed{
		Version:     wire.JSONFeedVersion,
		Title:       profile.Name,
		HomePageURL: a.cfg.ProfileURL(),
		FeedURL:     a.cfg.BaseURL() + "/feed.json",
		Description: a.PlainText(ctx, profile.Summary),
		Icon:        profile.Avatar,
		Authors:     []wire.Author{{Name: profile.Name, URL: a.cfg.ProfileURL(), Avatar: profile.Avatar}},
		Items:       []wire.Item{},
	}

	visible, args := visibleTo(q.Requester)

	// Without a group the feed is the owner's own timeline; with groups it is
	// what the owner posted in them.
	scope := `i.group_url = ''`
	query := url.Values{}
	if len(q.Groups) > 0 {
		var allowed []string
		query["group"] = q.Groups
		feed.FeedURL += "?" + query.Encode()
		for _, g := range q.Groups {
			if a.servesGroupTo(ctx, g, q.Requester) {
				allowed = append(allowed, g)
			}
		}
		if len(allowed) == 0 {
			// Unknown groups and groups the requester may not read look the
			// same as groups with nothing posted.
			return feed, nil
		}
		scope = `i.group_url IN (` + placeholders(len(allowed)) + `)`
		args = append(anys(allowed), args...)
	}

	// Follows are public, but for the one followed and those who check the
	// list of followers, not for readers.
	where := `WHERE ` + scope + ` AND ` + visible + ` AND i.type <> 'follow'`
	if q.Since != "" {
		since, err := time.Parse(time.RFC3339, q.Since)
		if err != nil {
			return nil, invalid("since must be an RFC 3339 time, such as 2026-12-12T09:30:00Z")
		}
		query.Set("since", q.Since)
		cond, condArgs := newSince(q.Requester, since.UnixMilli())
		where += ` AND ` + cond
		args = append(args, condArgs...)
	} else {
		// A plain request is also what ordinary feed readers make, so it leaves
		// out deletion markers and items that are not meant to be read.
		where += ` AND i.deleted_at IS NULL AND i.listed = 1`
	}
	if q.Before != "" {
		t, id, err := parsePageCursor(q.Before)
		if err != nil {
			return nil, err
		}
		where += ` AND (i.published_at, i.id) < (?, ?)`
		args = append(args, t, id)
	}
	posts, err := a.loadOwn(context.WithValue(ctx, noQuotesKey{}, true), where+` ORDER BY i.published_at DESC, i.id DESC LIMIT ?`, append(args, feedPageSize+1)...)
	if err != nil {
		return nil, err
	}
	more := len(posts) > feedPageSize
	posts = posts[:min(len(posts), feedPageSize)]
	items, full, err := a.wireItems(ctx, posts, q.Requester)
	if err != nil {
		return nil, err
	}
	feed.Items = append(feed.Items, items...)
	more = more || full
	if more {
		last := posts[len(feed.Items)-1]
		localID, _ := a.localItemID(last.URL)
		query.Set("before", pageCursor(last.publishedMs, localID))
		feed.NextURL = a.cfg.BaseURL() + "/feed.json?" + query.Encode()
	}
	return feed, nil
}

// wireItems returns posts as the items of a feed's page. full means that the
// page got too large and the last ones were left out.
func (a *App) wireItems(ctx context.Context, posts []*Post, requester string) (items []wire.Item, full bool, err error) {
	replies, err := a.replyLists(ctx, posts, requester)
	if err != nil {
		return nil, false, err
	}
	size := 0
	for i, p := range posts {
		item := a.wireItem(ctx, p)
		if !p.Deleted {
			item.Atoll.Replies = replies[p.URL]
		}
		items = append(items, item)
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, false, err
		}
		if size += len(encoded); size > feedPageBytes && i < len(posts)-1 {
			return items, true, nil
		}
	}
	return items, false, nil
}

// Item returns one of the owner's items as a requester may see it.
func (a *App) Item(ctx context.Context, id, requester string) (*wire.Item, error) {
	visible, args := visibleTo(requester)
	// A public reaction to an item limited to some people is in no feed,
	// since only the item's author knows who they are. Those who may know
	// of it get its id from the author's reply list, and ids cannot be
	// guessed, so whoever asks by id is answered.
	posts, err := a.loadOwn(context.WithValue(ctx, noQuotesKey{}, true), `WHERE i.id = ? AND (`+visible+`
		OR (i.type = 'reaction' AND i.disclosed = 1 AND i.audience = 'direct'))`, append([]any{id}, args...)...)
	if err != nil {
		return nil, err
	}
	if len(posts) == 0 {
		return nil, ErrNotFound
	}
	item := a.wireItem(ctx, posts[0])
	if !posts[0].Deleted {
		replies, err := a.replyLists(ctx, posts, requester)
		if err != nil {
			return nil, err
		}
		item.Atoll.Replies = replies[posts[0].URL]
	}
	return &item, nil
}

func (a *App) wireItem(ctx context.Context, p *Post) wire.Item {
	localID, _ := a.localItemID(p.URL)
	item := wire.Item{
		ID:           localID,
		URL:          p.URL,
		DateModified: p.ModifiedAt,
		Atoll:        &wire.ItemMeta{},
	}
	if p.Deleted {
		empty := ""
		item.ContentText = &empty
		item.Atoll.Deleted = true
		if item.DateModified == "" {
			item.DateModified = p.PublishedAt
		}
		return item
	}
	item.Title = p.Title
	content := p.Content
	item.ContentText = &content
	// For feed readers that do not know Atoll. Atoll reads the Markdown.
	item.ContentHTML, _ = a.renderMarkdown(ctx, p.Content)
	item.ContentHTML += mediaHTML(p) + quoteHTML(p)
	if p.Warning != "" {
		item.ContentHTML = `<details><summary>` + html.EscapeString(WarningText(p.Warning)) + `</summary>` + item.ContentHTML + `</details>`
	}
	item.DatePublished = p.PublishedAt
	for _, m := range p.Media {
		at := wire.Attachment{URL: m.URL, MimeType: m.Mime, Title: m.Alt}
		if m.Width > 0 && m.Height > 0 {
			at.Atoll = &wire.AttachmentMeta{Width: m.Width, Height: m.Height}
			if m.Thumbnail != "" {
				at.Atoll.Thumbnails = []wire.Thumbnail{{URL: m.Thumbnail, Size: thumbnailSize}}
			}
		}
		item.Attachments = append(item.Attachments, at)
		// Feed readers may show it beside the title.
		if p.Warning == "" && item.Image == "" && strings.HasPrefix(m.Mime, "image/") {
			item.Image = m.URL
		}
	}
	if p.Type != typeNote {
		item.Atoll.Type = p.Type
	}
	if p.Visibility == wire.VisibilityRestricted {
		item.Atoll.Visibility = wire.VisibilityRestricted
	}
	if p.Group != nil {
		item.Atoll.Group = p.Group.URL
	}
	item.Atoll.Refs = p.Refs
	item.Atoll.Disclosed = p.disclosed
	if p.Assisted {
		item.Atoll.Assisted = &wire.Assisted{By: p.AssistedBy}
	}
	item.Atoll.Location = p.Location
	item.Atoll.Warning = p.Warning
	item.Atoll.Agents = p.Agents
	return item
}

// WarningText says a warning in English, for what is read outside the
// interface. The interface has the defined ones in its own languages.
func WarningText(warning string) string {
	switch warning {
	case "spoiler":
		return "Spoiler"
	case "nudity":
		return "Nudity or adult content"
	case "violence":
		return "Blood or violence"
	case "sensitive":
		return "Sensitive content"
	}
	return warning
}

// mediaHTML renders the attachments the text does not already show, for
// content_html: feed readers such as NetNewsWire show only that, not
// attachments or image.
func mediaHTML(p *Post) string {
	var b strings.Builder
	for _, m := range p.Media {
		if strings.Contains(p.Content, m.URL) {
			continue
		}
		src, alt := html.EscapeString(m.URL), html.EscapeString(m.Alt)
		switch {
		case strings.HasPrefix(m.Mime, "image/"):
			fmt.Fprintf(&b, `<p><img src="%s" alt="%s"></p>`, src, alt)
		case strings.HasPrefix(m.Mime, "video/"):
			fmt.Fprintf(&b, `<p><video src="%s" title="%s" controls></video></p>`, src, alt)
		case strings.HasPrefix(m.Mime, "audio/"):
			fmt.Fprintf(&b, `<p><audio src="%s" title="%s" controls></audio></p>`, src, alt)
		}
	}
	return b.String()
}

// quoteHTML adds quoted URLs that the text does not already mention, for feed
// readers that do not know _atoll.refs.
func quoteHTML(p *Post) string {
	var b strings.Builder
	for _, ref := range p.Refs {
		if ref.Rel != wire.RelQuote || strings.Contains(p.Content, ref.URL) {
			continue
		}
		u := html.EscapeString(ref.URL)
		fmt.Fprintf(&b, `<p>Quoting <a href="%s">%s</a></p>`, u, u)
	}
	return b.String()
}

// replyLists collects what a requester may know of the replies and reactions
// to the owner's items, keyed by item id.
func (a *App) replyLists(ctx context.Context, posts []*Post, requester string) (map[string][]wire.Reply, error) {
	out := map[string][]wire.Reply{}
	if len(posts) == 0 {
		return out, nil
	}
	ids := make([]string, len(posts))
	for i, p := range posts {
		ids[i] = p.URL
	}
	listed, args := listedTo(requester)
	err := a.each(ctx, `
		SELECT m.target, m.source, m.rel, m.emoji, m.external, m.title, m.published_at FROM mentions m
		WHERE m.target IN (`+placeholders(len(ids))+`) AND `+listed+`
		ORDER BY m.rel = 'reaction', m.published_at ASC, m.id ASC`, append(anys(ids), args...), func(s scanner) error {
		var r wire.Reply
		var target string
		var external bool
		var published int64
		if err := s.Scan(&target, &r.URL, &r.Rel, &r.Emoji, &external, &r.Title, &published); err != nil {
			return err
		}
		if !external {
			r.Title = ""
		}
		r.Date = wire.FormatTime(published)
		if len(out[target]) < maxListedReplies {
			out[target] = append(out[target], r)
		}
		return nil
	})
	return out, err
}

// GroupDocument answers ErrNotFound only when it is certain, because members'
// instances then delete the group.
func (a *App) GroupDocument(ctx context.Context, id, requester string) (*wire.Group, error) {
	g, err := a.group(ctx, id)
	if err != nil {
		return nil, err
	}
	known, err := a.mayKnowGroup(ctx, g, requester)
	if err != nil {
		return nil, err
	}
	if !g.Mine || !known {
		return nil, ErrNotFound
	}
	doc := &wire.Group{Atoll: wire.Version, ID: g.URL, Name: g.Name, Summary: g.Summary, Icon: g.Icon,
		Owner: a.cfg.Domain, Visibility: g.Visibility, Join: g.JoinMode}
	members, err := a.activeMembers(ctx, g.URL)
	if err != nil {
		return nil, err
	}
	isMember := false
	for _, m := range members {
		if m == requester {
			isMember = true
		}
	}
	if isMember || (g.MembersPublic && g.Visibility == "public") {
		doc.Members = members
	}
	return doc, nil
}

func (a *App) activeMembers(ctx context.Context, groupURL string) ([]string, error) {
	var members []string
	err := a.each(ctx, `SELECT domain FROM group_members WHERE group_url = ? AND status = 'active' ORDER BY event_at, domain`,
		[]any{groupURL}, func(s scanner) error {
			var d string
			if err := s.Scan(&d); err != nil {
				return err
			}
			members = append(members, d)
			return nil
		})
	return members, err
}

func (a *App) feedURL(domain string, params url.Values) string {
	u := a.origin(domain) + "/feed.json"
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return u
}
