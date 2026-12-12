package app

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

const feedPageSize = 50

type FeedQuery struct {
	// Requester is the verified signer, or "" for an anonymous request.
	Requester string
	Groups    []string
	// Since is an RFC 3339 time; see newSince.
	Since  string
	Before string
	ID     string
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
		HomePageURL: a.HomeURL(),
		FeedURL:     a.cfg.BaseURL() + wire.PathFeed,
		Description: profile.Summary,
		Icon:        profile.Avatar,
		Authors:     []wire.Author{{Name: profile.Name, URL: a.HomeURL(), Avatar: profile.Avatar}},
		Items:       []wire.Item{},
	}

	visible, args := visibleTo(q.Requester)

	if q.ID != "" {
		localID, ok := a.localItemID(q.ID)
		if !ok {
			return nil, ErrNotFound
		}
		posts, err := a.loadOwn(ctx, `WHERE i.id = ? AND `+visible, append([]any{localID}, args...)...)
		if err != nil {
			return nil, err
		}
		if len(posts) == 0 {
			return nil, ErrNotFound
		}
		item := a.wireItem(posts[0])
		if !posts[0].Deleted {
			replies, err := a.replyList(ctx, posts[0].ID, q.Requester)
			if err != nil {
				return nil, err
			}
			item.Atoll.Replies = replies
		}
		feed.Items = append(feed.Items, item)
		return feed, nil
	}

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

	where := `WHERE ` + scope + ` AND ` + visible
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
	posts, err := a.loadOwn(ctx, where+` ORDER BY i.published_at DESC, i.id DESC LIMIT ?`, append(args, feedPageSize+1)...)
	if err != nil {
		return nil, err
	}
	if len(posts) > feedPageSize {
		posts = posts[:feedPageSize]
		last := posts[feedPageSize-1]
		localID, _ := a.localItemID(last.ID)
		query.Set("before", pageCursor(last.publishedMs, localID))
		feed.NextURL = a.cfg.BaseURL() + wire.PathFeed + "?" + query.Encode()
	}
	for _, p := range posts {
		feed.Items = append(feed.Items, a.wireItem(p))
	}
	return feed, nil
}

func (a *App) wireItem(p *Post) wire.Item {
	item := wire.Item{
		ID:           p.ID,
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
	item.ContentHTML, _ = a.renderMarkdown(p.Content)
	item.DatePublished = p.PublishedAt
	for _, m := range p.Media {
		item.Attachments = append(item.Attachments, wire.Attachment{URL: m.URL, MimeType: m.Mime, Title: m.Alt})
		if item.Image == "" && strings.HasPrefix(m.Mime, "image/") {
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
	return item
}

func (a *App) replyList(ctx context.Context, target, requester string) ([]wire.Reply, error) {
	var replies []wire.Reply
	err := a.each(ctx, `
		SELECT m.source, m.rel, m.external, m.title, m.published_at FROM mentions m
		WHERE m.target = ? AND m.status = 'visible' AND (m.visibility = 'public' OR (m.group_url <> '' AND EXISTS (
			SELECT 1 FROM group_members gm WHERE gm.group_url = m.group_url AND gm.domain = ? AND gm.status = 'active')))
		ORDER BY m.published_at ASC, m.id ASC LIMIT 500`, []any{target, requester}, func(s scanner) error {
		var r wire.Reply
		var external bool
		var published int64
		if err := s.Scan(&r.URL, &r.Rel, &external, &r.Title, &published); err != nil {
			return err
		}
		if !external {
			r.Title = ""
		}
		r.Date = wire.FormatTime(published)
		replies = append(replies, r)
		return nil
	})
	return replies, err
}

func (a *App) GroupDocument(ctx context.Context, id, requester string) (*wire.Group, error) {
	g, err := a.group(ctx, id)
	if err != nil || !g.Mine {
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
	if g.MembersPublic || isMember {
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
	u := a.origin(domain) + wire.PathFeed
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	return u
}
