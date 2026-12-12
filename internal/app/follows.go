package app

import (
	"context"
	"database/sql"
	"errors"
	"net/url"

	"github.com/jysperm/Atoll/internal/wire"
)

type Connection struct {
	Person
	Atoll      bool   `json:"atoll" jsonschema:"the domain runs an Atoll instance"`
	Self       bool   `json:"self,omitempty"`
	Following  bool   `json:"following" jsonschema:"the owner follows this person"`
	Silent     bool   `json:"silent,omitempty" jsonschema:"the owner follows them without having told them"`
	FollowsYou bool   `json:"follows_you" jsonschema:"this person has announced that they follow the owner"`
	LastError  string `json:"last_error,omitempty" jsonschema:"why their feed could not be pulled last time, if it failed"`
}

func (a *App) connection(ctx context.Context, p Person, atoll bool) Connection {
	c := Connection{Person: p, Atoll: atoll, Self: a.isSelf(p.Domain)}
	if a.db.QueryRowContext(ctx, `SELECT silent FROM follows WHERE domain = ?`, p.Domain).Scan(&c.Silent) == nil {
		c.Following = true
	}
	a.db.QueryRowContext(ctx, `SELECT active FROM followers WHERE domain = ?`, p.Domain).Scan(&c.FollowsYou)
	a.db.QueryRowContext(ctx, `SELECT last_error FROM sources WHERE domain = ? AND group_url = ''`, p.Domain).Scan(&c.LastError)
	return c
}

func (a *App) LookupPerson(ctx context.Context, domain string) (*Connection, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	peer, err := a.peer(ctx, domain, peerDocMaxAge)
	if err != nil {
		return nil, &Error{Status: 502, Message: "could not reach " + domain}
	}
	c := a.connection(ctx, Person{Domain: domain, Name: peer.Name, Avatar: peer.Avatar, Summary: peer.Summary}, peer.Atoll)
	return &c, nil
}

// Follow subscribes to a person's feed. Unless silent, they are told.
func (a *App) Follow(ctx context.Context, domain string, silent bool) (*Connection, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if a.isSelf(domain) {
		return nil, invalid("you cannot follow yourself")
	}
	if _, err := a.requirePeer(ctx, domain); err != nil {
		return nil, err
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var wasSilent bool
		err := tx.QueryRowContext(ctx, `SELECT silent FROM follows WHERE domain = ?`, domain).Scan(&wasSilent)
		already := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if already && (silent || !wasSilent) {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO follows (domain, silent, created_at) VALUES (?, ?, ?)
			ON CONFLICT (domain) DO UPDATE SET silent = excluded.silent`, domain, silent, a.nowMs()); err != nil {
			return err
		}
		if err := ensureSource(ctx, tx, domain, ""); err != nil {
			return err
		}
		// Content of theirs that was only cached for a thread now belongs in the timeline.
		if _, err := tx.ExecContext(ctx, `UPDATE remote_items SET in_timeline = 1 WHERE domain = ? AND group_url = ''`, domain); err != nil {
			return err
		}
		if silent {
			return nil
		}
		return a.actionItem(ctx, tx, domain, "Followed "+domain+".", wire.Ref{Rel: wire.RelFollow, URL: a.homeOf(domain)})
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeSync)
	wake(a.wakeOutbox)
	return a.LookupPerson(ctx, domain)
}

// Unfollow stops pulling a person's feed. They are told only if they had
// been told about the follow.
func (a *App) Unfollow(ctx context.Context, domain string) error {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return err
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var silent bool
		err := tx.QueryRowContext(ctx, `SELECT silent FROM follows WHERE domain = ?`, domain).Scan(&silent)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, stmt := range []string{
			`DELETE FROM follows WHERE domain = ?`,
			`DELETE FROM sources WHERE domain = ? AND group_url = ''`,
			`UPDATE remote_items SET in_timeline = 0 WHERE domain = ? AND group_url = ''`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, domain); err != nil {
				return err
			}
		}
		if silent {
			return nil
		}
		return a.actionItem(ctx, tx, domain, "Unfollowed "+domain+".", wire.Ref{Rel: wire.RelUnfollow, URL: a.homeOf(domain)})
	})
	if err != nil {
		return err
	}
	wake(a.wakeOutbox)
	return nil
}

func (a *App) connections(ctx context.Context, query string) ([]Connection, error) {
	var domains []string
	err := a.each(ctx, query, nil, func(s scanner) error {
		var d string
		if err := s.Scan(&d); err != nil {
			return err
		}
		domains = append(domains, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(domains))
	for _, d := range domains {
		out = append(out, a.connection(ctx, people[d], true))
	}
	return out, nil
}

func (a *App) Following(ctx context.Context) ([]Connection, error) {
	return a.connections(ctx, `SELECT domain FROM follows ORDER BY created_at DESC`)
}

// Followers lists the people who have announced that they follow the owner.
func (a *App) Followers(ctx context.Context) ([]Connection, error) {
	return a.connections(ctx, `SELECT domain FROM followers WHERE active = 1 ORDER BY event_at DESC`)
}

// PersonPosts lists a person's content as far as this instance has it. For
// someone the owner does not follow it looks at their feed first.
func (a *App) PersonPosts(ctx context.Context, domain, before string, limit int) (*PostList, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if a.isSelf(domain) {
		return a.OwnPosts(ctx, before, limit, false)
	}
	limit = clampLimit(limit)
	var following int
	a.db.QueryRowContext(ctx, `SELECT 1 FROM follows WHERE domain = ?`, domain).Scan(&following)
	if following == 0 && before == "" {
		if feed, status, err := a.getFeed(ctx, a.feedURL(domain, url.Values{})); err == nil && status == 200 {
			empty := ""
			for i := range feed.Items {
				a.storeRemoteItem(ctx, domain, &feed.Items[i], false, &empty)
			}
		}
	}
	where := `WHERE r.domain = ? AND r.group_url = '' AND r.listed = 1 AND r.deleted = 0`
	args := []any{domain}
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		where += ` AND (r.published_at, r.id) < (?, ?)`
		args = append(args, t, id)
	}
	posts, err := a.loadRemote(ctx, where+` ORDER BY r.published_at DESC, r.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: posts}
	if len(posts) > limit {
		out.Posts = posts[:limit]
		last := out.Posts[limit-1]
		out.Next = pageCursor(last.publishedMs, last.ID)
	}
	if out.Posts == nil {
		out.Posts = []*Post{}
	}
	return out, nil
}
