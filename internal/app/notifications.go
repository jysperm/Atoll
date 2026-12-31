package app

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/jysperm/Atoll/internal/wire"
)

type Notification struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind" jsonschema:"reply, reaction, quote, mention, follow, invite (to a group), join_request, member_joined, member_left, group_joined (the owner was admitted), moved (someone the owner follows now has another domain), outside_mention (a page outside Atoll, awaiting approval) or agent_draft (what an agent of the owner would answer to the post awaits their review; see agent_draft_list)"`
	Actor Person `json:"actor" jsonschema:"who did it; on reactions, the first of reactors"`
	// All reactions to one item are told together.
	Reactors  []Reactor `json:"reactors,omitempty" jsonschema:"who reacted to the target, public reactions first"`
	Post      *Post     `json:"post,omitempty" jsonschema:"what the actor wrote"`
	Agents    string    `json:"agents,omitempty" jsonschema:"on a reply or mention, ask: it asks the owner's agent, which may answer; none: its author wants the owner to answer in person"`
	Target    *Post     `json:"target,omitempty" jsonschema:"the owner's post it refers to"`
	URL       string    `json:"url,omitempty" jsonschema:"the page, for a mention from outside Atoll"`
	Group     *GroupRef `json:"group,omitempty"`
	MovedTo   string    `json:"moved_to,omitempty" jsonschema:"on moved, the new domain; following it is up to the owner"`
	CreatedAt string    `json:"created_at"`
	Read      bool      `json:"read"`
}

// notify records a notification once. The same event reported again, as
// happens when a Webmention is re-sent after an edit, does not notify twice.
func (a *App) notify(ctx context.Context, kind, domain, source, target, group string) {
	a.record(ctx, domain, `
		INSERT OR IGNORE INTO notifications (kind, domain, source, target, group_url, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		kind, domain, source, target, group)
}

const recordAgain = `
	INSERT INTO notifications (kind, domain, source, target, group_url, created_at) VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT (kind, domain, source, target, group_url) DO UPDATE SET created_at = excluded.created_at, read_at = NULL`

// notifyAgain is for events that can truly happen more than once, such as
// someone following again: it brings the notification back as unread.
func (a *App) notifyAgain(ctx context.Context, kind, domain, source, target, group string) {
	a.record(ctx, domain, recordAgain, kind, domain, source, target, group)
}

// notifyReaction is the same for reactions. Those to one item share a
// notification, which names nobody.
func (a *App) notifyReaction(ctx context.Context, from, target string) {
	a.record(ctx, from, recordAgain, wire.RelReaction, "", "", target, "")
}

// record stores a notification with the given statement and has it pushed,
// unless the statement left everything as it was. actor is who caused it.
func (a *App) record(ctx context.Context, actor, insert, kind, domain, source, target, group string) {
	var id int64
	err := a.db.QueryRowContext(ctx, insert+` RETURNING id`, kind, domain, source, target, group, a.nowMs()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err == nil {
		err = a.queuePush(ctx, id, kind, actor)
	}
	if err != nil {
		a.log.Warn("recording notification", "error", err)
	}
}

type NotificationList struct {
	Notifications []Notification `json:"notifications"`
	Unread        int            `json:"unread"`
	Next          string         `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

func (a *App) Notifications(ctx context.Context, before string, limit int) (*NotificationList, error) {
	limit = clampLimit(limit)
	where, args := ``, []any{}
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		n, _ := strconv.ParseInt(id, 10, 64)
		where = `WHERE (created_at, id) < (?, ?)`
		args = append(args, t, n)
	}
	type row struct {
		n                     Notification
		source, target, group string
		created               int64
	}
	var rows []row
	err := a.each(ctx, `
		SELECT id, kind, domain, source, target, group_url, created_at, read_at IS NOT NULL
		FROM notifications `+where+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit+1), func(s scanner) error {
		var r row
		if err := s.Scan(&r.n.ID, &r.n.Kind, &r.n.Actor.Domain, &r.source, &r.target, &r.group, &r.created, &r.n.Read); err != nil {
			return err
		}
		r.n.CreatedAt = wire.FormatTime(r.created)
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &NotificationList{Notifications: []Notification{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		out.Next = pageCursor(last.created, strconv.FormatInt(last.n.ID, 10))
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
		if n.Kind == wire.RelReaction {
			if n.Reactors, err = a.allOwnReactors(ctx, r.target); err != nil {
				return nil, err
			}
			if len(n.Reactors) == 0 {
				continue
			}
			n.Actor = n.Reactors[0].Person
		}
		if n.Kind == "moved" {
			a.db.QueryRowContext(ctx, `SELECT moved_to FROM peers WHERE domain = ?`, n.Actor.Domain).Scan(&n.MovedTo)
		}
		if n.Kind == "outside_mention" {
			n.URL = r.source
		} else {
			n.Post = posts[r.source]
		}
		if n.Post != nil && (n.Kind == wire.RelReply || n.Kind == wire.RelMention) {
			n.Agents = a.statedFor(ctx, n.Post)
		}
		n.Target = posts[r.target]
		if r.group != "" {
			n.Group = &GroupRef{URL: r.group}
			a.db.QueryRowContext(ctx, `SELECT name, icon FROM groups WHERE url = ?`, r.group).Scan(&n.Group.Name, &n.Group.Icon)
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
	_, err := a.db.ExecContext(ctx, `UPDATE notifications SET read_at = ?, pushed_at = NULL WHERE read_at IS NULL`, a.nowMs())
	return err
}
