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
	SummaryHTML string `json:"summary_html,omitempty" jsonschema:"in person_lookup only"`
	Atoll       bool   `json:"atoll" jsonschema:"the domain runs an Atoll instance"`
	Self        bool   `json:"self,omitempty"`
	Following   bool   `json:"following" jsonschema:"the owner follows this person"`
	Silent      bool   `json:"silent,omitempty" jsonschema:"the owner follows them without telling anyone"`
	FollowsYou  bool   `json:"follows_you" jsonschema:"this person has said that they follow the owner"`
	MovedTo     string `json:"moved_to,omitempty" jsonschema:"the domain this person says they have moved to; following them there is up to the owner"`
	LastError   string `json:"last_error,omitempty" jsonschema:"why their feed could not be pulled last time, if it failed"`
}

func (a *App) follows(ctx context.Context, domain string) bool {
	var one int
	return a.db.QueryRowContext(ctx, `SELECT 1 FROM follows WHERE domain = ?`, domain).Scan(&one) == nil
}

func (a *App) connection(ctx context.Context, p Person, atoll bool) Connection {
	c := Connection{Person: p, Atoll: atoll, Self: a.isSelf(p.Domain)}
	if a.db.QueryRowContext(ctx, `SELECT silent FROM follows WHERE domain = ?`, p.Domain).Scan(&c.Silent) == nil {
		c.Following = true
	}
	a.db.QueryRowContext(ctx, `SELECT 1 FROM followers WHERE domain = ?`, p.Domain).Scan(&c.FollowsYou)
	a.db.QueryRowContext(ctx, `SELECT moved_to FROM peers WHERE domain = ?`, p.Domain).Scan(&c.MovedTo)
	a.db.QueryRowContext(ctx, `SELECT last_error FROM sources WHERE domain = ? AND group_url = ''`, p.Domain).Scan(&c.LastError)
	return c
}

// LookupPerson finds out who is behind a domain. A domain that redirects
// stands for the one it redirects to, so the result can have another domain;
// someone the owner already follows is shown as they are.
func (a *App) LookupPerson(ctx context.Context, domain string) (*Connection, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	var peer *Peer
	if a.follows(ctx, domain) {
		peer, err = a.peer(ctx, domain, peerDocMaxAge)
	} else {
		peer, err = a.resolvePeer(ctx, domain)
	}
	if err != nil {
		var known *Error
		if errors.As(err, &known) {
			return nil, err
		}
		return nil, &Error{Status: 502, Message: "could not reach " + domain}
	}
	c := a.connection(ctx, Person{Domain: peer.Domain, Name: peer.Name, Avatar: peer.Avatar, Summary: peer.Summary, Profile: peer.Profile}, peer.Atoll != 0)
	c.SummaryHTML = a.RenderSummary(ctx, c.Summary)
	return &c, nil
}

// Follow subscribes to a person's feed. Unless silent, the owner says so
// publicly and the person is told. For someone already followed it changes
// between the two, but only when silent is given: asking once more to follow
// someone must not make a silent follow public.
func (a *App) Follow(ctx context.Context, domain string, want *bool) (*Connection, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if !a.follows(ctx, domain) {
		peer, err := a.requirePeer(ctx, domain)
		if err != nil {
			return nil, err
		}
		domain = peer.Domain
	}
	if a.isSelf(domain) {
		return nil, invalid("you cannot follow yourself")
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var wasSilent bool
		err := tx.QueryRowContext(ctx, `SELECT silent FROM follows WHERE domain = ?`, domain).Scan(&wasSilent)
		already := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		silent := want != nil && *want
		if already && (want == nil || silent == wasSilent) {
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
			return a.withdrawFollow(ctx, tx, domain)
		}
		_, err = a.insertItem(ctx, tx, &itemSpec{typ: typeFollow, audience: audiencePublic, publishedAt: a.nowMs(), notify: true,
			refs: []wire.Ref{{Rel: wire.RelFollow, URL: a.homeOf(domain)}}})
		return err
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeSync)
	wake(a.wakeOutbox)
	return a.LookupPerson(ctx, domain)
}

// withdrawFollow removes the item that says the owner follows someone, if
// there is one, and tells them. Like a reaction it leaves no marker, so that
// whoever checks it finds nothing.
func (a *App) withdrawFollow(ctx context.Context, tx *sql.Tx, domain string) error {
	home := a.homeOf(domain)
	var id string
	err := tx.QueryRowContext(ctx, `
		DELETE FROM items WHERE type = 'follow' AND id IN (SELECT item_id FROM item_refs WHERE rel = 'follow' AND url = ?)
		RETURNING id`, home).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return a.queueWebmention(ctx, tx, a.itemURL(id), home)
}

// Unfollow stops pulling a person's feed. They are told only if they had
// been told about the follow.
func (a *App) Unfollow(ctx context.Context, domain string) error {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return err
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		for _, stmt := range []string{
			`DELETE FROM follows WHERE domain = ?`,
			`DELETE FROM sources WHERE domain = ? AND group_url = ''`,
			`UPDATE remote_items SET in_timeline = 0 WHERE domain = ? AND group_url = ''`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, domain); err != nil {
				return err
			}
		}
		return a.withdrawFollow(ctx, tx, domain)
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

// Followers lists the people who have said that they follow the owner.
func (a *App) Followers(ctx context.Context) ([]Connection, error) {
	a.recheckFollowers(ctx)
	return a.connections(ctx, `SELECT domain FROM followers ORDER BY followed_at DESC, domain DESC`)
}

// PersonPosts lists a person's content as far as this instance has it. For
// someone the owner does not follow it looks at their feed first. With groups
// set it lists what they posted in the groups the owner is in too.
func (a *App) PersonPosts(ctx context.Context, domain string, groups bool, before string, limit int) (*PostList, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if a.isSelf(domain) {
		if groups {
			return a.OwnPosts(ctx, onlyGroups, before, limit)
		}
		return a.ownPosts(ctx, `i.deleted_at IS NULL AND i.listed = 1 AND i.group_url = ''`, "", before, limit)
	}
	limit = clampLimit(limit)
	if !groups && before == "" && !a.follows(ctx, domain) {
		if feed, err := a.getFeed(ctx, a.feedURL(domain, url.Values{})); err == nil {
			empty := ""
			for i := range feed.Items {
				a.storeRemoteItem(ctx, domain, &feed.Items[i], false, &empty)
			}
		}
	}
	scope := `r.group_url = ''`
	if groups {
		scope = `r.group_url IN (SELECT url FROM groups WHERE status = 'active')`
	}
	where := `WHERE r.domain = ? AND ` + scope + ` AND r.listed = 1 AND r.deleted = 0`
	args := []any{domain}
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		where += ` AND (r.published_at, r.url) < (?, ?)`
		args = append(args, t, id)
	}
	posts, err := a.loadRemote(ctx, where+` ORDER BY r.published_at DESC, r.url DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: listed(posts)}
	if len(posts) > limit {
		out.Posts = out.Posts[:limit]
		last := out.Posts[limit-1]
		out.Next = pageCursor(last.publishedMs, last.URL)
	}
	return out, a.attachParents(ctx, out.Posts)
}
