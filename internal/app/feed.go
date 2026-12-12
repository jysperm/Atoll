package app

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/jysperm/Atoll/internal/wire"
)

const feedPageSize = 50

type FeedQuery struct {
	// Requester is the verified signer, or "" for an anonymous request.
	Requester string
	Groups    []string
	Since     string
	Before    string
	ID        string
}

// ErrCursorGone tells a subscriber its cursor can no longer be used and it
// must start over.
var ErrCursorGone = &Error{Status: 410, Message: "cursor is no longer valid"}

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

func syncCursor(seq int64) string { return "c" + strconv.FormatInt(seq, 36) }

func parseSyncCursor(s string) (int64, bool) {
	rest, ok := strings.CutPrefix(s, "c")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(rest, 36, 64)
	return n, err == nil && n >= 0
}

func (a *App) currentSeq(ctx context.Context) int64 {
	n, _ := strconv.ParseInt(a.setting(ctx, "seq"), 10, 64)
	return n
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
		for _, g := range q.Groups {
			if a.servesGroupTo(ctx, g, q.Requester) {
				allowed = append(allowed, g)
				query.Add("group", g)
			}
		}
		if len(allowed) == 0 {
			// Unknown groups and groups the requester may not read look the
			// same as groups with nothing posted.
			feed.Atoll = &wire.FeedMeta{Cursor: syncCursor(a.currentSeq(ctx))}
			return feed, nil
		}
		scope = `i.group_url IN (` + placeholders(len(allowed)) + `)`
		args = append(anys(allowed), args...)
	}
	if len(query) > 0 {
		feed.FeedURL += "?" + query.Encode()
	}
	seqNow := a.currentSeq(ctx)

	if q.Since != "" {
		since, ok := parseSyncCursor(q.Since)
		if !ok || since > seqNow {
			return nil, ErrCursorGone
		}
		tail := `WHERE ` + scope + ` AND ` + visible + ` AND i.seq > ? ORDER BY i.seq ASC LIMIT ?`
		rows, err := a.db.QueryContext(ctx, `SELECT i.id, i.seq FROM items i `+tail, append(args, since, feedPageSize+1)...)
		if err != nil {
			return nil, err
		}
		var ids []string
		var seqs []int64
		for rows.Next() {
			var id string
			var seq int64
			if err := rows.Scan(&id, &seq); err != nil {
				rows.Close()
				return nil, err
			}
			ids, seqs = append(ids, id), append(seqs, seq)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		feed.Atoll = &wire.FeedMeta{Cursor: syncCursor(seqNow)}
		if len(ids) > feedPageSize {
			ids = ids[:feedPageSize]
			feed.Atoll.More = true
			feed.Atoll.Cursor = syncCursor(seqs[feedPageSize-1])
		}
		if len(ids) == 0 {
			return feed, nil
		}
		posts, err := a.loadOwn(ctx, `WHERE i.id IN (`+placeholders(len(ids))+`) ORDER BY i.seq ASC`, anys(ids)...)
		if err != nil {
			return nil, err
		}
		for _, p := range posts {
			feed.Items = append(feed.Items, a.wireItem(p))
		}
		return feed, nil
	}

	// A plain request is also what ordinary feed readers make, so it leaves
	// out deletion markers and items that are not meant to be read.
	where := `WHERE ` + scope + ` AND ` + visible + ` AND i.deleted_at IS NULL AND i.listed = 1`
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
	feed.Atoll = &wire.FeedMeta{Cursor: syncCursor(seqNow)}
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
	item.ContentHTML = p.HTML
	item.DatePublished = p.PublishedAt
	// JSON Feed wants one of the two content fields on every item.
	if p.Text != "" || p.HTML == "" {
		text := p.Text
		item.ContentText = &text
	}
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
