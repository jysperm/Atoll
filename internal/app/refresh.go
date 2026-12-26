package app

import (
	"context"
	"errors"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// Copies of other people's content that no pull keeps current are brought up
// to date when the owner looks at them, rather than all of them regularly. It
// is limited in three ways: how old a copy has to be, how many are looked at
// for one request, and how many requests run at once (see parallel).
const (
	refreshAge = 5 * time.Minute
	// For someone else's post that the owner opens, whose latest replies are
	// what they came for.
	reopenAge      = time.Minute
	maxRefreshed   = 50
	refreshTimeout = 30 * time.Second
	// How long opening a post waits for the refresh. What takes longer is
	// seen the next time.
	refreshWait = 2 * time.Second
)

// claim reports whether something has not been asked for within the given
// time, and if so notes that it is being asked for now.
func (a *App) claim(key string, every time.Duration) bool {
	a.askedMu.Lock()
	defer a.askedMu.Unlock()
	now := a.now()
	for k, t := range a.asked {
		if now.Sub(t) >= time.Hour {
			delete(a.asked, k)
		}
	}
	if t, ok := a.asked[key]; ok && now.Sub(t) < every {
		return false
	}
	a.asked[key] = now
	return true
}

// refreshInBackground runs fn detached from the request that calls for it.
// The returned channel is closed when it is done.
func (a *App) refreshInBackground(fn func(context.Context)) <-chan struct{} {
	done := make(chan struct{})
	a.background.Add(1)
	go func() {
		defer a.background.Done()
		defer close(done)
		ctx, cancel := context.WithTimeout(a.backgroundCtx, refreshTimeout)
		defer cancel()
		fn(ctx)
	}()
	return done
}

// recheckMentions asks again for the replies and reactions recorded under one
// of the owner's items. A deletion is announced only once, by a Webmention
// that may never have arrived.
func (a *App) recheckMentions(ctx context.Context, target string) {
	if a.targetKind(ctx, target) != "item" {
		return // deleted
	}
	a.recheck(ctx, target, `
		SELECT m.source, m.domain FROM mentions m LEFT JOIN remote_items r ON r.url = m.source
		WHERE COALESCE(r.fetched_at, 0) <= ? AND m.target = ? AND m.external = 0 AND m.domain <> ?
		ORDER BY COALESCE(r.fetched_at, 0), m.id`, target, a.cfg.Domain)
}

// recheckFollowers does the same for the owner's followers.
func (a *App) recheckFollowers(ctx context.Context) {
	a.recheck(ctx, a.HomeURL(), `
		SELECT f.source, f.domain FROM followers f LEFT JOIN remote_items r ON r.url = f.source
		WHERE COALESCE(r.fetched_at, 0) <= ?
		ORDER BY COALESCE(r.fetched_at, 0), f.domain`)
}

// recheck verifies references to a target again. The query selects the source
// and domain of those last fetched at or before its first argument.
func (a *App) recheck(ctx context.Context, target, query string, args ...any) {
	domains := map[string]string{}
	var sources []string
	a.each(ctx, query, append([]any{a.now().Add(-refreshAge).UnixMilli()}, args...), func(s scanner) error {
		var source, domain string
		if err := s.Scan(&source, &domain); err != nil {
			return err
		}
		if len(sources) < maxRefreshed && a.claim(source, refreshAge) {
			domains[source] = domain
			sources = append(sources, source)
		}
		return nil
	})
	if len(sources) == 0 {
		return
	}
	done := a.refreshInBackground(func(ctx context.Context) {
		a.parallel(sources, func(source string) {
			if err := a.verifyMention(ctx, domains[source], source, target); err != nil {
				a.log.Debug("checking a reference again", "source", source, "target", target, "error", err)
			}
		})
	})
	waitBriefly(ctx, done)
}

// waitBriefly gives a refresh the chance to finish before the response.
func waitBriefly(ctx context.Context, done <-chan struct{}) {
	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(refreshWait):
	}
}

// checked is what came of asking for an item that someone else's list names.
type checked struct {
	confirmed bool
	// Neither confirmed nor denied: the instance that knows gave no answer.
	unanswered bool
	content    string
}

type denial struct {
	at         time.Time
	unanswered bool
}

// checkListed asks for the items, reactions or follows, that a list on
// someone else's instance says refer to a target, since the list is only that
// instance's word. One that has not been checked yet is absent.
func (a *App) checkListed(ctx context.Context, rel, target string, urls []string) map[string]checked {
	out := map[string]checked{}
	if len(urls) == 0 {
		return out
	}
	confirmed := func(ctx context.Context) (content map[string]string, fresh map[string]bool) {
		content, fresh = map[string]string{}, map[string]bool{}
		a.each(ctx, `
			SELECT r.url, r.content, r.fetched_at > ? FROM remote_items r
			JOIN remote_refs rr ON rr.item_url = r.url AND rr.rel = ? AND rr.url = ?
			WHERE (r.disclosed = 1 OR (r.type <> 'reaction' AND r.visibility = 'public')) AND r.deleted = 0 AND r.url IN (`+placeholders(len(urls))+`)`,
			append([]any{a.now().Add(-refreshAge).UnixMilli(), rel, target}, anys(urls)...), func(s scanner) error {
				var id, c string
				var f bool
				if err := s.Scan(&id, &c, &f); err != nil {
					return err
				}
				content[id], fresh[id] = c, f
				return nil
			})
		return content, fresh
	}

	_, fresh := confirmed(ctx)
	var due []string
	for _, u := range urls {
		if len(due) < maxRefreshed && !fresh[u] && !a.isSelf(a.hostOf(u)) && a.claim(u, refreshAge) {
			due = append(due, u)
		}
	}
	if len(due) > 0 {
		waitBriefly(ctx, a.refreshInBackground(func(ctx context.Context) {
			a.parallel(due, func(u string) {
				// Follows are public: whoever is on a list need not learn
				// who looked at it.
				_, err := a.fetchFromPeer(ctx, a.hostOf(u), u, rel != wire.RelFollow)
				var permanent errPermanent
				unanswered := err != nil && !errors.Is(err, ErrNotFound) && !errors.As(err, &permanent)
				found, _ := confirmed(ctx)
				a.askedMu.Lock()
				defer a.askedMu.Unlock()
				if _, ok := found[u]; ok {
					delete(a.denied, u)
				} else {
					a.denied[u] = denial{at: a.now(), unanswered: unanswered}
				}
			})
		}))
	}

	found, _ := confirmed(ctx)
	a.askedMu.Lock()
	defer a.askedMu.Unlock()
	for u, d := range a.denied {
		if a.now().Sub(d.at) >= time.Hour {
			delete(a.denied, u)
		}
	}
	for _, u := range urls {
		if content, ok := found[u]; ok {
			out[u] = checked{confirmed: true, content: content}
		} else if d, denied := a.denied[u]; denied {
			out[u] = checked{unanswered: d.unanswered}
		}
	}
	return out
}

// refreshShown brings up to date what a page of the timeline shows without
// the author being followed, and the reactions that brought it there. The
// page does not wait for it.
func (a *App) refreshShown(ctx context.Context, tl *Timeline) {
	var shown []string
	add := func(p *ListedPost) {
		if p == nil {
			return
		}
		shown = append(shown, p.URL)
		if p.ReplyTo != nil {
			shown = append(shown, p.ReplyTo.URL)
		}
		for _, r := range p.TopReplies {
			shown = append(shown, r.URL)
		}
	}
	for _, e := range tl.Entries {
		add(e.Post)
		if e.Stack != nil {
			for _, p := range e.Stack.Posts {
				add(p)
			}
		}
	}
	if len(shown) == 0 {
		return
	}
	in, before := placeholders(len(shown)), a.now().Add(-refreshAge).UnixMilli()
	args := append(append(anys(shown), before), append(anys(shown), before)...)
	var ids []string
	a.each(ctx, `
		SELECT url FROM (
			SELECT url, fetched_at FROM remote_items
			WHERE url IN (`+in+`) AND in_timeline = 0 AND deleted = 0 AND fetched_at <= ?
			UNION
			SELECT r.url, r.fetched_at FROM remote_items r
			JOIN remote_refs rr ON rr.item_url = r.url AND rr.rel = 'reaction'
			JOIN remote_items t ON t.url = rr.url
			WHERE t.url IN (`+in+`) AND t.in_timeline = 0 AND r.in_timeline = 1 AND r.disclosed = 1 AND r.fetched_at <= ?
		) ORDER BY fetched_at, url`, args, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		if len(ids) < maxRefreshed && a.claim(id, refreshAge) {
			ids = append(ids, id)
		}
		return nil
	})
	if len(ids) > 0 {
		a.refreshInBackground(func(ctx context.Context) { a.fetchItems(ctx, ids, true) })
	}
}
