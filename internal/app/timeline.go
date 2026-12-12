package app

import (
	"context"
	"sort"
	"time"
)

type TimelineQuery struct {
	View   string `json:"view,omitempty" jsonschema:"curated (default) applies the agent's cards and annotations; chronological is everything in time order with nothing merged"`
	Scope  string `json:"scope,omitempty" jsonschema:"all (default), following (only content outside groups) or groups (only group content)"`
	Group  string `json:"group,omitempty" jsonschema:"only content posted in this group"`
	Since  string `json:"since,omitempty" jsonschema:"only content published after this RFC 3339 time"`
	Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100"`
}

type TimelineEntry struct {
	Kind string `json:"kind" jsonschema:"post or card"`
	Post *Post  `json:"post,omitempty"`
	Card *Card  `json:"card,omitempty"`
}

type Timeline struct {
	Entries []TimelineEntry `json:"entries"`
	Next    string          `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

type timelineRow struct {
	id        string
	published int64
}

// Timeline is what the owner reads: their own content and everything pulled
// from the people they follow and the groups they are in.
func (a *App) Timeline(ctx context.Context, q TimelineQuery) (*Timeline, error) {
	limit := clampLimit(q.Limit)
	own := `i.deleted_at IS NULL AND i.listed = 1`
	// A repost of the owner's own item with nothing added would only show
	// them their own post again; they are told about it as a notification.
	remote := `r.in_timeline = 1 AND r.deleted = 0 AND r.listed = 1
		AND NOT (r.content_text = '' AND r.title = '' AND r.attachments = '[]' AND EXISTS (
			SELECT 1 FROM remote_refs rr WHERE rr.item_id = r.id AND rr.rel = 'repost' AND substr(rr.url, 1, length(?)) = ?))`
	ownPrefix := a.cfg.BaseURL() + "/p/"
	var ownArgs []any
	remoteArgs := []any{ownPrefix, ownPrefix}
	switch {
	case q.Group != "":
		own += ` AND i.group_url = ?`
		remote += ` AND r.group_url = ?`
		ownArgs, remoteArgs = append(ownArgs, q.Group), append(remoteArgs, q.Group)
	case q.Scope == "following":
		own += ` AND i.group_url = ''`
		remote += ` AND r.group_url = ''`
	case q.Scope == "groups":
		own += ` AND i.group_url <> ''`
		remote += ` AND r.group_url <> ''`
	case q.Scope != "" && q.Scope != "all":
		return nil, invalid("scope must be all, following or groups")
	}
	if q.View != "" && q.View != "curated" && q.View != "chronological" {
		return nil, invalid("view must be curated or chronological")
	}

	args := append([]any{a.cfg.BaseURL() + "/p/"}, ownArgs...)
	args = append(args, remoteArgs...)
	where := ` WHERE 1 = 1`
	if q.Since != "" {
		t, err := time.Parse(time.RFC3339, q.Since)
		if err != nil {
			return nil, invalid("since must be an RFC 3339 time")
		}
		where += ` AND published_at > ?`
		args = append(args, t.UnixMilli())
	}
	if q.Before != "" {
		t, id, err := parsePageCursor(q.Before)
		if err != nil {
			return nil, err
		}
		where += ` AND (published_at, id) < (?, ?)`
		args = append(args, t, id)
	}
	var rows []timelineRow
	err := a.each(ctx, `
		SELECT id, published_at FROM (
			SELECT ? || i.id AS id, i.published_at AS published_at FROM items i WHERE `+own+`
			UNION ALL
			SELECT r.id, r.published_at FROM remote_items r WHERE `+remote+`
		)`+where+` ORDER BY published_at DESC, id DESC LIMIT ?`, append(args, limit+1), func(s scanner) error {
		var row timelineRow
		if err := s.Scan(&row.id, &row.published); err != nil {
			return err
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := &Timeline{Entries: []TimelineEntry{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = pageCursor(rows[limit-1].published, rows[limit-1].id)
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.id
	}
	posts, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}

	var cardOf map[string]*Card
	if q.View != "chronological" {
		if cardOf, err = a.cardsFor(ctx, ids); err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		post := posts[r.id]
		if post == nil {
			continue
		}
		if card := cardOf[r.id]; card != nil {
			// A card sits where its newest item would, and its other items
			// do not appear on their own.
			if card.newest == r.id {
				out.Entries = append(out.Entries, TimelineEntry{Kind: "card", Card: card})
			}
			continue
		}
		out.Entries = append(out.Entries, TimelineEntry{Kind: "post", Post: post})
	}
	return out, nil
}

func (a *App) cardsFor(ctx context.Context, ids []string) (map[string]*Card, error) {
	out := map[string]*Card{}
	if len(ids) == 0 {
		return out, nil
	}
	cardIDs := map[string]bool{}
	err := a.each(ctx, `SELECT DISTINCT card_id FROM card_items WHERE item_id IN (`+placeholders(len(ids))+`)`, anys(ids),
		func(s scanner) error {
			var id string
			if err := s.Scan(&id); err != nil {
				return err
			}
			cardIDs[id] = true
			return nil
		})
	if err != nil {
		return nil, err
	}
	for id := range cardIDs {
		card, err := a.card(ctx, id)
		if err != nil {
			return nil, err
		}
		// A card with fewer than two items left has nothing to merge.
		if len(card.Posts) < 2 && card.Style != cardDigest {
			continue
		}
		for _, p := range card.Posts {
			out[p.ID] = card
		}
	}
	return out, nil
}

// PublicTimeline is what a visitor sees on the owner's site: the owner's
// public content outside groups.
func (a *App) PublicTimeline(ctx context.Context, before string, limit int) (*PostList, error) {
	limit = clampLimit(limit)
	where := `WHERE i.deleted_at IS NULL AND i.listed = 1 AND i.audience = 'public' AND i.group_url = ''`
	args := []any{}
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		where += ` AND (i.published_at, i.id) < (?, ?)`
		args = append(args, t, id)
	}
	posts, err := a.loadOwn(ctx, where+` ORDER BY i.published_at DESC, i.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: posts}
	if len(posts) > limit {
		out.Posts = posts[:limit]
		last := out.Posts[limit-1]
		localID, _ := a.localItemID(last.ID)
		out.Next = pageCursor(last.publishedMs, localID)
	}
	if out.Posts == nil {
		out.Posts = []*Post{}
	}
	for _, p := range out.Posts {
		publicView(p)
	}
	return out, nil
}

func publicView(p *Post) {
	p.Source, p.Audience, p.Annotation = "", nil, nil
	p.Liked, p.Reposted = false, false
}

func (a *App) GroupPosts(ctx context.Context, groupURL, before string, limit int) (*PostList, error) {
	tl, err := a.Timeline(ctx, TimelineQuery{View: "chronological", Group: groupURL, Before: before, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: []*Post{}, Next: tl.Next}
	for _, e := range tl.Entries {
		out.Posts = append(out.Posts, e.Post)
	}
	return out, nil
}

func sortPosts(posts []*Post) {
	sort.SliceStable(posts, func(i, j int) bool { return posts[i].publishedMs < posts[j].publishedMs })
}
