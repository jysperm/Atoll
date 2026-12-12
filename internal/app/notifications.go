package app

import (
	"context"

	"github.com/jysperm/Atoll/internal/wire"
)

type Notification struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind" jsonschema:"reply, like, repost, quote, mention, follow, invite (to a group), join_request, member_joined, member_left, group_joined (the owner was admitted) or outside_mention (a page outside Atoll, awaiting approval)"`
	Actor     Person    `json:"actor"`
	Post      *Post     `json:"post,omitempty" jsonschema:"what the actor wrote"`
	Target    *Post     `json:"target,omitempty" jsonschema:"the owner's item it refers to"`
	URL       string    `json:"url,omitempty" jsonschema:"the page, for a mention from outside Atoll"`
	Group     *GroupRef `json:"group,omitempty"`
	CreatedAt string    `json:"created_at"`
	Read      bool      `json:"read"`
}

// notify records a notification once. The same event reported again, as
// happens when a Webmention is re-sent after an edit, does not notify twice.
func (a *App) notify(ctx context.Context, kind, domain, source, target, group string) {
	_, err := a.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO notifications (kind, domain, source, target, group_url, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		kind, domain, source, target, group, a.nowMs())
	if err != nil {
		a.log.Warn("recording notification", "error", err)
	}
}

// notifyAgain is for events that can truly happen more than once, such as
// someone following again: it brings the notification back as unread.
func (a *App) notifyAgain(ctx context.Context, kind, domain, source, target, group string) {
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO notifications (kind, domain, source, target, group_url, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, domain, source, target, group_url) DO UPDATE SET created_at = excluded.created_at, read_at = NULL`,
		kind, domain, source, target, group, a.nowMs())
	if err != nil {
		a.log.Warn("recording notification", "error", err)
	}
}

type NotificationList struct {
	Notifications []Notification `json:"notifications"`
	Unread        int            `json:"unread"`
	Next          int64          `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

func (a *App) Notifications(ctx context.Context, before int64, limit int) (*NotificationList, error) {
	limit = clampLimit(limit)
	where, args := ``, []any{}
	if before > 0 {
		where = `WHERE id < ?`
		args = append(args, before)
	}
	type row struct {
		n                     Notification
		source, target, group string
	}
	var rows []row
	err := a.each(ctx, `
		SELECT id, kind, domain, source, target, group_url, created_at, read_at IS NOT NULL
		FROM notifications `+where+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit+1), func(s scanner) error {
		var r row
		var created int64
		if err := s.Scan(&r.n.ID, &r.n.Kind, &r.n.Actor.Domain, &r.source, &r.target, &r.group, &created, &r.n.Read); err != nil {
			return err
		}
		r.n.CreatedAt = wire.FormatTime(created)
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &NotificationList{Notifications: []Notification{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = rows[limit-1].n.ID
	}

	var postIDs, domains []string
	for _, r := range rows {
		domains = append(domains, r.n.Actor.Domain)
		for _, id := range []string{r.source, r.target} {
			if id != "" {
				postIDs = append(postIDs, id)
			}
		}
	}
	posts, err := a.postsByID(ctx, postIDs)
	if err != nil {
		return nil, err
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		n := r.n
		n.Actor = people[n.Actor.Domain]
		if n.Kind == "outside_mention" {
			n.URL = r.source
		} else {
			n.Post = posts[r.source]
		}
		n.Target = posts[r.target]
		if r.group != "" {
			n.Group = &GroupRef{URL: r.group}
			a.db.QueryRowContext(ctx, `SELECT name FROM groups WHERE url = ?`, r.group).Scan(&n.Group.Name)
		}
		out.Notifications = append(out.Notifications, n)
	}
	out.Unread = a.UnreadNotifications(ctx)
	return out, nil
}

func (a *App) UnreadNotifications(ctx context.Context) int {
	var n int
	a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE read_at IS NULL`).Scan(&n)
	return n
}

func (a *App) MarkNotificationsRead(ctx context.Context) error {
	_, err := a.db.ExecContext(ctx, `UPDATE notifications SET read_at = ? WHERE read_at IS NULL`, a.nowMs())
	return err
}
