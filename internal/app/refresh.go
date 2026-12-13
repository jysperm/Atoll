package app

import (
	"context"
	"time"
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
	domains := map[string]string{}
	var sources []string
	a.each(ctx, `
		SELECT m.source, m.domain FROM mentions m LEFT JOIN remote_items r ON r.id = m.source
		WHERE m.target = ? AND m.external = 0 AND m.domain <> ? AND COALESCE(r.fetched_at, 0) <= ?
		ORDER BY COALESCE(r.fetched_at, 0), m.id`,
		[]any{target, a.cfg.Domain, a.now().Add(-refreshAge).UnixMilli()}, func(s scanner) error {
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

// checkReactions asks whoever reacted to someone else's item whether they did,
// since the list comes from the item's author alone. It returns the emoji
// for each reaction that is confirmed and "" for each that is not. One that
// has not been checked yet is absent.
func (a *App) checkReactions(ctx context.Context, target string, urls []string) map[string]string {
	confirmed := func(ctx context.Context) (emoji map[string]string, fresh map[string]bool) {
		emoji, fresh = map[string]string{}, map[string]bool{}
		a.each(ctx, `
			SELECT r.id, r.content, r.fetched_at > ? FROM remote_items r
			JOIN remote_refs rr ON rr.item_id = r.id AND rr.rel = 'reaction' AND rr.url = ?
			WHERE r.disclosed = 1 AND r.deleted = 0 AND r.id IN (`+placeholders(len(urls))+`)`,
			append([]any{a.now().Add(-refreshAge).UnixMilli(), target}, anys(urls)...), func(s scanner) error {
				var id, e string
				var f bool
				if err := s.Scan(&id, &e, &f); err != nil {
					return err
				}
				emoji[id], fresh[id] = e, f
				return nil
			})
		return emoji, fresh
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
				a.fetchItems(ctx, []string{u})
				emoji, _ := confirmed(ctx)
				a.askedMu.Lock()
				defer a.askedMu.Unlock()
				if emoji[u] == "" {
					a.denied[u] = a.now()
				} else {
					delete(a.denied, u)
				}
			})
		}))
	}

	out, _ := confirmed(ctx)
	a.askedMu.Lock()
	defer a.askedMu.Unlock()
	for u, t := range a.denied {
		if a.now().Sub(t) >= time.Hour {
			delete(a.denied, u)
		}
	}
	for _, u := range urls {
		if _, denied := a.denied[u]; denied && out[u] == "" {
			out[u] = ""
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
		SELECT id FROM (
			SELECT id, fetched_at FROM remote_items
			WHERE id IN (`+in+`) AND in_timeline = 0 AND deleted = 0 AND fetched_at <= ?
			UNION
			SELECT r.id, r.fetched_at FROM remote_items r
			JOIN remote_refs rr ON rr.item_id = r.id AND rr.rel = 'reaction'
			JOIN remote_items t ON t.id = rr.url
			WHERE t.id IN (`+in+`) AND t.in_timeline = 0 AND r.in_timeline = 1 AND r.disclosed = 1 AND r.fetched_at <= ?
		) ORDER BY fetched_at, id`, args, func(s scanner) error {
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
		a.refreshInBackground(func(ctx context.Context) { a.fetchItems(ctx, ids) })
	}
}
