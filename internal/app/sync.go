package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

const (
	maxBackfillPages = 5
	// Only there to stop a feed that never ends; an agent importing years of
	// history can put thousands of items into one sync.
	maxSyncPages   = 200
	maxSyncBackoff = 6 * time.Hour
	// Each pull asks again for the last hour before the previous one, since
	// the two instances' clocks can differ. Storing an item twice is harmless.
	syncOverlap = time.Hour
	// How old something can be when it first comes in and still be news.
	maxNews = 3 * 24 * time.Hour
)

type source struct {
	id       int64
	domain   string
	group    string
	fetched  int64 // when the last successful pull started, 0 if none
	failures int
}

// Run does the instance's background work until ctx ends: pulling feeds,
// sending and verifying Webmentions, pushing notifications, and keeping groups
// up to date.
func (a *App) Run(ctx context.Context) {
	var wg sync.WaitGroup
	loop := func(every time.Duration, wakeCh chan struct{}, fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			for {
				fn()
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				case <-wakeCh:
				}
			}
		}()
	}
	a.logNetworks(ctx)
	loop(15*time.Second, a.wakeSync, func() { a.SyncDue(ctx) })
	loop(20*time.Second, a.wakeOutbox, func() { a.ProcessOutbox(ctx) })
	loop(20*time.Second, a.wakeInbox, func() { a.ProcessInbox(ctx) })
	loop(20*time.Second, a.wakePush, func() { a.ProcessPush(ctx) })
	loop(time.Minute, nil, func() { a.refreshGroups(ctx, false) })
	loop(10*time.Minute, nil, func() { a.fetchReferenced(ctx) })
	loop(time.Minute, a.wakeDiscovery, func() { a.StepDiscovery(ctx) })
	loop(time.Hour, nil, func() { a.housekeeping(ctx) })
	loop(24*time.Hour, nil, func() { a.CheckRelease(ctx) })
	wg.Wait()
}

func (a *App) housekeeping(ctx context.Context) {
	now := a.nowMs()
	// `atoll rotate-key` runs as a separate process; pick up its key well
	// before the previous one stops being published.
	if err := a.loadKey(ctx); err != nil {
		a.log.Warn("reloading the signing key", "error", err)
	}
	a.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now)
	a.removeOldIcons()
	if err := a.settleInsights(ctx); err != nil {
		a.log.Warn("settling insights", "error", err)
	}
	// Copies fetched only to show a thread are not kept forever. Those that
	// something on the timeline refers to are shown there.
	a.db.ExecContext(ctx, `
		DELETE FROM remote_items WHERE in_timeline = 0 AND fetched_at < ?
			AND url NOT IN (SELECT source FROM mentions)
			AND url NOT IN (SELECT item_url FROM post_notes)
			AND url NOT IN (SELECT item_url FROM feedback)
			AND url NOT IN (SELECT item_url FROM agent_answers WHERE draft <> '' AND outcome = '')
			AND url NOT IN (SELECT rr.url FROM remote_refs rr JOIN remote_items r ON r.url = rr.item_url WHERE r.in_timeline = 1)`, a.now().Add(-30*24*time.Hour).UnixMilli())
	// Visitors come to a collection long after its posts were written, and
	// nothing is fetched for them.
	a.db.ExecContext(ctx, `
		DELETE FROM link_previews WHERE fetched_at < ?
			AND url NOT IN (SELECT ir.url FROM item_refs ir JOIN collection_items c ON c.item_id = ir.item_id)`, a.now().Add(-previewKeep).UnixMilli())
	// The posts of others quoted there are fetched again instead of being kept,
	// as their authors may have changed or deleted them.
	var missing []string
	a.each(ctx, `
		SELECT DISTINCT ir.url FROM item_refs ir JOIN collection_items c ON c.item_id = ir.item_id
		WHERE ir.rel = 'quote' AND ir.url NOT IN (SELECT url FROM remote_items) AND ir.url NOT IN (SELECT url FROM link_previews)`, nil,
		func(s scanner) error {
			var u string
			if err := s.Scan(&u); err != nil {
				return err
			}
			missing = append(missing, u)
			return nil
		})
	a.fetchQuoteTargets(missing)
}

func (a *App) SyncDue(ctx context.Context) int {
	return a.syncWhere(ctx, `next_fetch_at <= ?`, a.nowMs())
}

func (a *App) SyncAll(ctx context.Context) int {
	return a.syncWhere(ctx, `1 = 1`)
}

func (a *App) syncWhere(ctx context.Context, where string, args ...any) int {
	var due []source
	a.each(ctx, `SELECT id, domain, group_url, last_fetched_at, failures FROM sources WHERE `+where+` ORDER BY next_fetch_at LIMIT 200`, args,
		func(s scanner) error {
			var src source
			if err := s.Scan(&src.id, &src.domain, &src.group, &src.fetched, &src.failures); err != nil {
				return err
			}
			due = append(due, src)
			return nil
		})
	if len(due) == 0 {
		return 0
	}
	jobs := make(chan source)
	var wg sync.WaitGroup
	for range min(4, len(due)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for src := range jobs {
				a.syncOne(ctx, src)
			}
		}()
	}
	for _, src := range due {
		jobs <- src
	}
	close(jobs)
	wg.Wait()
	a.fetchReferenced(ctx)
	return len(due)
}

func (a *App) syncOne(ctx context.Context, src source) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	started := a.nowMs()
	err := a.pull(ctx, src)
	now := a.now()
	// Also after a failed pull: a domain that has been left behind may serve
	// nothing but the document that says where its owner moved.
	defer a.peer(ctx, src.domain, peerDocMaxAge)
	if err != nil {
		a.log.Debug("pulling feed", "domain", src.domain, "group", src.group, "error", err)
		backoff := a.cfg.PollInterval << min(src.failures, 10)
		if backoff > maxSyncBackoff || backoff <= 0 {
			backoff = maxSyncBackoff
		}
		a.db.ExecContext(ctx, `UPDATE sources SET failures = failures + 1, last_error = ?, next_fetch_at = ? WHERE id = ?`,
			clip(err.Error(), 500), now.Add(backoff).UnixMilli(), src.id)
		return
	}
	// A little jitter keeps an instance from asking everyone at the same moment.
	next := now.Add(a.cfg.PollInterval + time.Duration(rand.Int64N(int64(a.cfg.PollInterval/10)+1)))
	a.db.ExecContext(ctx, `
		UPDATE sources SET failures = 0, last_error = '', last_fetched_at = ?, next_fetch_at = ? WHERE id = ?`,
		started, next.UnixMilli(), src.id)
}

// pull fetches what is new in a feed since the last pull, or, the first
// time, its most recent pages.
func (a *App) pull(ctx context.Context, src source) error {
	params := url.Values{}
	if src.group != "" {
		params.Set("group", src.group)
	}
	pages := maxBackfillPages
	if src.fetched > 0 {
		pages = maxSyncPages
		params.Set("since", wire.FormatTime(src.fetched-syncOverlap.Milliseconds()))
	}
	next := a.feedURL(src.domain, params)
	for ; pages > 0 && next != ""; pages-- {
		feed, err := a.getFeed(ctx, next)
		if err != nil {
			return err
		}
		if err := a.storeFeed(ctx, src.domain, feed, &src.group); err != nil {
			return err
		}
		next = ""
		if u, err := url.Parse(feed.NextURL); err == nil && feed.NextURL != "" &&
			a.hostOf(feed.NextURL) == src.domain && u.Path == "/feed.json" {
			next = feed.NextURL
		}
	}
	return nil
}

func (a *App) getFeed(ctx context.Context, feedURL string) (*wire.Feed, error) {
	var feed wire.Feed
	status, err := a.getJSON(ctx, feedURL, true, &feed)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", feedURL, status)
	}
	return &feed, nil
}

func (a *App) storeFeed(ctx context.Context, domain string, feed *wire.Feed, group *string) error {
	for i := range feed.Items {
		if err := a.storeRemoteItem(ctx, domain, &feed.Items[i], true, group); err != nil {
			return err
		}
	}
	a.prefetchQuotes(ctx, feed.Items)
	return nil
}

// fetchReferenced gets what items on the timeline reply, quote or react to and
// this instance does not have yet, since they are shown together. Copies it
// already has are brought up to date when the owner looks at them; see refresh.go.
func (a *App) fetchReferenced(ctx context.Context) {
	var ids []string
	a.each(ctx, `
		SELECT DISTINCT rr.url FROM remote_refs rr
		JOIN remote_items r ON r.url = rr.item_url
		WHERE r.in_timeline = 1 AND r.deleted = 0 AND r.published_at > ?
			AND (rr.rel IN ('reply', 'quote') OR (rr.rel = 'reaction' AND r.disclosed = 1))
			AND NOT EXISTS (SELECT 1 FROM remote_items t WHERE t.url = rr.url)`,
		[]any{a.now().Add(-14 * 24 * time.Hour).UnixMilli()}, func(s scanner) error {
			var id string
			if err := s.Scan(&id); err != nil {
				return err
			}
			// Only ask for URLs that could be Atoll items; web pages quoted
			// in posts are handled by prefetchQuotes.
			if _, local, ok := a.looksLikePost(id); !ok || local {
				return nil
			}
			// What cannot be fetched is not asked for at every pull.
			if a.claim(id, time.Hour) {
				ids = append(ids, id)
			}
			return nil
		})
	a.fetchItems(ctx, ids, true)
	a.identifyMentioned(ctx)
}

// identifyMentioned learns whether the people mentioned in what was fetched
// lately, wherever the owner came across it, run Atoll, which decides where
// a link to them leads (see markAtollLinks).
func (a *App) identifyMentioned(ctx context.Context) {
	urls := map[string]bool{}
	a.each(ctx, `
		SELECT DISTINCT rr.url FROM remote_refs rr
		JOIN remote_items r ON r.url = rr.item_url
		WHERE r.deleted = 0 AND r.fetched_at > ? AND rr.rel = 'mention'`,
		[]any{a.now().Add(-14 * 24 * time.Hour).UnixMilli()}, func(s scanner) error {
			var u string
			if err := s.Scan(&u); err != nil {
				return err
			}
			urls[u] = true
			return nil
		})
	unknown := map[string]bool{}
	for u := range urls {
		if d, ok := a.domainOfHome(u); ok && !a.isSelf(d) {
			unknown[d] = true
		}
	}
	if len(unknown) == 0 {
		return
	}
	domains := make([]string, 0, len(unknown))
	for d := range unknown {
		domains = append(domains, d)
	}
	a.each(ctx, `SELECT domain FROM peers WHERE doc_fetched_at > 0 AND domain IN (`+placeholders(len(domains))+`)`, anys(domains),
		func(s scanner) error {
			var d string
			if err := s.Scan(&d); err != nil {
				return err
			}
			delete(unknown, d)
			return nil
		})
	var ask []string
	for d := range unknown {
		// What cannot be reached is not asked for at every pull.
		if len(ask) < 30 && a.claim("peer "+d, time.Hour) {
			ask = append(ask, d)
		}
	}
	a.parallel(ask, func(d string) { a.peer(ctx, d, peerDocMaxAge) })
}

// storeRemoteItem keeps a copy of an item received from domain. Items that
// do not belong in the feed they came from are dropped without error. group is
// the group of the feed being pulled ("" for a personal feed), or nil when the
// item was fetched on its own.
func (a *App) storeRemoteItem(ctx context.Context, domain string, item *wire.Item, inTimeline bool, group *string) error {
	if !itemIDPattern.MatchString(item.ID) {
		return nil
	}
	// Derived from where the item was fetched, never from what it says, so
	// no instance can pass off an item as someone else's.
	id := a.itemURLAt(domain, item.ID)
	meta := item.Meta()
	if group != nil && meta.Group != *group {
		return nil
	}
	now := a.nowMs()

	if meta.Deleted {
		return a.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `
				UPDATE remote_items SET deleted = 1, listed = 0, title = '', content = '', tags = '[]', location = NULL, warning = '', agents = '',
					attachments = '[]', replies = '[]', modified_at = ?, fetched_at = ?
				WHERE url = ? AND domain = ?`, now, now, id, domain); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM remote_refs WHERE item_url = ?`, id); err != nil {
				return err
			}
			for _, table := range []string{"annotations", "stack_items", "post_notes", "feedback", "agent_answers"} {
				if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE item_url = ?`, id); err != nil {
					return err
				}
			}
			return nil
		})
	}

	content := ""
	if item.ContentText != nil {
		content = clip(*item.ContentText, 1<<20)
	}

	var attachments []wire.Attachment
	for _, at := range item.Attachments {
		if wire.HostOf(at.URL) == "" || len(attachments) >= 20 {
			continue
		}
		kept := wire.Attachment{URL: at.URL, MimeType: clip(at.MimeType, 100), Title: clip(at.Title, 1000)}
		if meta := at.Atoll; meta != nil && meta.Width > 0 && meta.Height > 0 {
			kept.Atoll = &wire.AttachmentMeta{Width: meta.Width, Height: meta.Height}
			for _, t := range meta.Thumbnails {
				if wire.HostOf(t.URL) != "" && len(t.URL) <= 2000 && t.Size > 0 && len(kept.Atoll.Thumbnails) < maxThumbnails {
					kept.Atoll.Thumbnails = append(kept.Atoll.Thumbnails, t)
				}
			}
		}
		attachments = append(attachments, kept)
	}
	var refs []wire.Ref
	listed := meta.Type != typeReaction
	for _, ref := range meta.Refs {
		if wire.HostOf(ref.URL) == "" || len(ref.Rel) > 32 || len(ref.URL) > 2000 || len(refs) >= 50 {
			continue
		}
		refs = append(refs, ref)
		if wire.IsAction(ref.Rel) {
			listed = false
		}
	}
	attachmentsJSON, _ := json.Marshal(attachments)
	if attachments == nil {
		attachmentsJSON = []byte("[]")
	}

	typ := meta.Type
	if !typePattern.MatchString(typ) {
		typ = typeNote
	}
	visibility := wire.VisibilityPublic
	if meta.Restricted() {
		visibility = wire.VisibilityRestricted
	}
	// A date in the future would pin an item to the top of every timeline.
	published := wire.ParseTime(item.DatePublished)
	if published == 0 || published > now {
		published = now
	}
	modified := wire.ParseTime(item.DateModified)
	if modified < published || modified > now {
		modified = published
	}

	repliesJSON, _ := json.Marshal(a.cleanReplies(meta.Replies))

	disclosed := typ == typeReaction && meta.Disclosed && isEmoji(content)
	var assisted *string
	if meta.Assisted != nil && listed {
		// In bytes: room for maxAssistedBy characters of any script.
		by := clip(oneLine(meta.Assisted.By), 4*maxAssistedBy)
		assisted = &by
	}
	var location *wire.Location
	warning, agents := "", ""
	if listed {
		if meta.Agents == wire.AgentsAsk || meta.Agents == wire.AgentsNone {
			agents = meta.Agents
		}
		warning = clip(oneLine(meta.Warning), 4*maxWarning)
		if l := meta.Location; l != nil {
			label := clip(oneLine(l.Label), 4*maxLocation)
			if l.Placed() {
				location = &wire.Location{Label: label, Latitude: l.Latitude, Longitude: l.Longitude}
			} else if label != "" {
				location = &wire.Location{Label: label}
			}
		}
	}

	title := clip(item.Title, 300)
	return a.tx(ctx, func(tx *sql.Tx) error {
		arrived, err := a.arrival(ctx, tx, id, title, content, published, inTimeline)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO remote_items (url, domain, type, title, content, attachments,
				visibility, group_url, listed, disclosed, assisted, location, warning, agents, in_timeline, deleted, published_at, modified_at, fetched_at, arrived_at, replies)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
			ON CONFLICT (url) DO UPDATE SET type = excluded.type, title = excluded.title,
				content = excluded.content,
				attachments = excluded.attachments, visibility = excluded.visibility,
				group_url = excluded.group_url, listed = excluded.listed, disclosed = excluded.disclosed, assisted = excluded.assisted,
				location = excluded.location, warning = excluded.warning, agents = excluded.agents,
				in_timeline = MAX(remote_items.in_timeline, excluded.in_timeline), deleted = 0,
				published_at = excluded.published_at, modified_at = excluded.modified_at, fetched_at = excluded.fetched_at,
				arrived_at = excluded.arrived_at, replies = excluded.replies
			WHERE remote_items.domain = excluded.domain`,
			id, domain, typ, title, content, string(attachmentsJSON),
			visibility, meta.Group, listed, disclosed, assisted, encodeLocation(location), warning, agents, inTimeline, published, modified, now, arrived, string(repliesJSON))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM remote_refs WHERE item_url = ?`, id); err != nil {
			return err
		}
		for _, ref := range refs {
			if ref.Rel == wire.RelReaction && typ == typeReaction {
				// Someone has one reaction per item, and a reaction taken
				// back is not announced: a new one replaces what is left of it.
				if _, err := tx.ExecContext(ctx, `
					DELETE FROM remote_items WHERE domain = ? AND type = 'reaction' AND url IN (
						SELECT item_url FROM remote_refs WHERE rel = 'reaction' AND url = ?)`, domain, ref.URL); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO remote_refs (item_url, rel, url) VALUES (?, ?, ?)`,
				id, ref.Rel, ref.URL); err != nil {
				return err
			}
		}
		return nil
	})
}

// arrival is when an item counts as having come in, for agents: now if it is
// new to the timeline or its text changed, which also puts an end to its
// translation, and otherwise what it was. The past of someone followed just now
// is not news, though.
func (a *App) arrival(ctx context.Context, tx *sql.Tx, id, title, content string, published int64, inTimeline bool) (int64, error) {
	var oldTitle, oldContent string
	var wasInTimeline bool
	var arrived int64
	now := a.nowMs()
	err := tx.QueryRowContext(ctx, `SELECT title, content, in_timeline, arrived_at FROM remote_items WHERE url = ?`, id).
		Scan(&oldTitle, &oldContent, &wasInTimeline, &arrived)
	switch {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return 0, err
	case err == nil && (title != oldTitle || content != oldContent):
		return now, dropTranslation(ctx, tx, id)
	case err == nil && (wasInTimeline || !inTimeline):
		return arrived, nil
	case published < now-maxNews.Milliseconds():
		return published, nil
	}
	return now, nil
}

func ensureSource(ctx context.Context, tx *sql.Tx, domain, group string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sources (domain, group_url) VALUES (?, ?)
		ON CONFLICT (domain, group_url) DO UPDATE SET next_fetch_at = 0`, domain, group)
	return err
}

// Refresh pulls every feed and settles the Webmention queues, for when the
// owner or their agent wants the timeline current right now.
func (a *App) Refresh(ctx context.Context) error {
	a.refreshGroups(ctx, true)
	a.SyncAll(ctx)
	a.ProcessOutbox(ctx)
	a.ProcessInbox(ctx)
	if err := ctx.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
