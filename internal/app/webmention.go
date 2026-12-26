package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/jysperm/Atoll/internal/wire"
)

const (
	maxDeliveryAttempts = 6
	maxHTMLSize         = 2 << 20
)

func retryDelay(attempts int) time.Duration {
	delays := []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}
	if attempts < 1 {
		attempts = 1
	}
	if attempts > len(delays) {
		attempts = len(delays)
	}
	return delays[attempts-1]
}

type errPermanent struct{ error }

// --- Sending ---

// queueWebmention schedules telling target that source refers to it, or no
// longer does.
func (a *App) queueWebmention(ctx context.Context, tx *sql.Tx, source, target string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO outbox (source, target) VALUES (?, ?)
		ON CONFLICT (source, target) DO UPDATE SET attempts = 0, next_attempt_at = 0, last_error = ''`, source, target)
	return err
}

type queued struct {
	id       int64
	source   string
	target   string
	signer   string
	attempts int
}

func (a *App) ProcessOutbox(ctx context.Context) int {
	var jobs []queued
	a.each(ctx, `SELECT id, source, target, attempts FROM outbox WHERE next_attempt_at <= ? ORDER BY id LIMIT 50`,
		[]any{a.nowMs()}, func(s scanner) error {
			var j queued
			if err := s.Scan(&j.id, &j.source, &j.target, &j.attempts); err != nil {
				return err
			}
			jobs = append(jobs, j)
			return nil
		})
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		err := a.deliver(ctx, j.source, j.target)
		var permanent errPermanent
		switch {
		case err == nil, errors.As(err, &permanent), j.attempts+1 >= maxDeliveryAttempts:
			if err != nil {
				a.log.Info("webmention not delivered", "source", j.source, "target", j.target, "error", err)
			}
			a.db.ExecContext(ctx, `DELETE FROM outbox WHERE id = ?`, j.id)
		default:
			a.db.ExecContext(ctx, `UPDATE outbox SET attempts = attempts + 1, next_attempt_at = ?, last_error = ? WHERE id = ?`,
				a.now().Add(retryDelay(j.attempts+1)).UnixMilli(), clip(err.Error(), 500), j.id)
		}
	}
	return len(jobs)
}

func (a *App) deliver(ctx context.Context, source, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	host := wire.HostOf(target)
	if host == "" {
		return errPermanent{fmt.Errorf("target is not a web address")}
	}
	if a.hostOf(target) == a.cfg.Domain {
		// The owner referred to their own content; no need to go over the network.
		return a.ReceiveWebmention(ctx, a.cfg.Domain, source, target)
	}

	form := []byte(url.Values{"source": {source}, "target": {target}}.Encode())
	var endpoint string
	signed := false
	// Set when the host may be an ordinary site, or an instance with some
	// proxy's page in front of it for now.
	var unsure error
	if a.hostOf(target) != "" {
		peer, err := a.peer(ctx, host, peerDocMaxAge)
		var notJSON errNotJSON
		switch {
		case errors.As(err, &notJSON):
			unsure = err
		case err != nil:
			return err
		case peer.Atoll != 0:
			endpoint, signed = a.origin(host)+"/webmention", true
		}
	}
	if endpoint == "" {
		// Outside Atoll only public content can be verified, by reading the page.
		if !a.wasPublic(ctx, source) {
			return unsure
		}
		found, err := a.discoverWebmention(ctx, target)
		if err != nil {
			return err
		}
		if found == "" {
			return unsure // or else the site does not take Webmentions
		}
		endpoint = found
	}

	res, err := a.do(ctx, request{method: http.MethodPost, url: endpoint, body: form,
		contentType: "application/x-www-form-urlencoded", signed: signed, protocol: signed})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500,
		signed && res.StatusCode == http.StatusNotFound: // from a proxy; no instance answers 404 here
		return fmt.Errorf("%s answered %d", host, res.StatusCode)
	default:
		return errPermanent{fmt.Errorf("%s answered %d", host, res.StatusCode)}
	}
}

// wasPublic reports whether one of the owner's items is, or was before it
// was deleted, visible to everyone.
func (a *App) wasPublic(ctx context.Context, itemURL string) bool {
	localID, ok := a.localItemID(itemURL)
	if !ok {
		return false
	}
	var audience string
	a.db.QueryRowContext(ctx, `SELECT audience FROM items WHERE id = ?`, localID).Scan(&audience)
	return audience == audiencePublic
}

// discoverWebmention finds a page's Webmention endpoint the way the
// Webmention specification defines: Link headers first, then the HTML.
func (a *App) discoverWebmention(ctx context.Context, target string) (string, error) {
	res, err := a.do(withRedirects(ctx), request{url: target, accept: "text/html"})
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		return "", fmt.Errorf("%s answered %d", target, res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		return "", nil
	}
	base := res.Request.URL
	resolve := func(href string) string {
		u, err := base.Parse(href)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return ""
		}
		return u.String()
	}
	for _, header := range res.Header.Values("Link") {
		for _, part := range strings.Split(header, ",") {
			href, params, ok := strings.Cut(part, ";")
			href = strings.TrimSpace(href)
			if !ok || !strings.HasPrefix(href, "<") || !strings.HasSuffix(href, ">") {
				continue
			}
			for _, param := range strings.Split(params, ";") {
				name, value, _ := strings.Cut(strings.TrimSpace(param), "=")
				if strings.EqualFold(name, "rel") && hasToken(strings.Trim(value, `"`), "webmention") {
					if u := resolve(href[1 : len(href)-1]); u != "" {
						return u, nil
					}
				}
			}
		}
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "html") {
		return "", nil
	}
	doc, err := xhtml.Parse(io.LimitReader(res.Body, maxHTMLSize))
	if err != nil {
		return "", nil
	}
	var found string
	walkHTML(doc, func(n *xhtml.Node) bool {
		if n.Type == xhtml.ElementNode && (n.Data == "link" || n.Data == "a") && hasToken(attr(n, "rel"), "webmention") {
			if href, ok := attrOK(n, "href"); ok {
				found = resolve(href)
				return found == ""
			}
		}
		return true
	})
	return found, nil
}

func hasToken(list, token string) bool {
	for _, t := range strings.Fields(list) {
		if strings.EqualFold(t, token) {
			return true
		}
	}
	return false
}

func attr(n *xhtml.Node, name string) string {
	v, _ := attrOK(n, name)
	return v
}

func attrOK(n *xhtml.Node, name string) (string, bool) {
	for _, at := range n.Attr {
		if at.Key == name {
			return at.Val, true
		}
	}
	return "", false
}

func walkHTML(n *xhtml.Node, fn func(*xhtml.Node) bool) bool {
	if !fn(n) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !walkHTML(c, fn) {
			return false
		}
	}
	return true
}

// --- Receiving ---

func (a *App) targetKind(ctx context.Context, target string) string {
	if d, ok := a.domainOfHome(target); ok && a.isSelf(d) {
		return "home"
	}
	if localID, ok := a.localItemID(target); ok {
		var one int
		if a.db.QueryRowContext(ctx, `SELECT 1 FROM items WHERE id = ? AND deleted_at IS NULL`, localID).Scan(&one) == nil {
			return "item"
		}
		return ""
	}
	var mine bool
	if a.db.QueryRowContext(ctx, `SELECT mine FROM groups WHERE url = ?`, target).Scan(&mine) == nil && mine {
		return "group"
	}
	return ""
}

// ReceiveWebmention accepts a Webmention for later verification. signer is
// the verified sender, or "" for one from outside Atoll.
func (a *App) ReceiveWebmention(ctx context.Context, signer, source, target string) error {
	if wire.HostOf(source) == "" || wire.HostOf(target) == "" {
		return invalid("source and target must be web addresses")
	}
	if source == target {
		return invalid("source and target are the same")
	}
	if len(source) > 2000 || len(target) > 2000 {
		return invalid("source or target is too long")
	}
	kind := a.targetKind(ctx, target)
	if kind == "group" {
		g, err := a.group(ctx, target)
		if err != nil {
			return err
		}
		known, err := a.mayKnowGroup(ctx, g, signer)
		if err != nil {
			return err
		}
		if !known {
			kind = ""
		}
	}
	if kind == "" {
		return invalid("target is not something on this site")
	}
	if signer != "" {
		if a.hostOf(source) != signer {
			return &Error{Status: http.StatusForbidden, Message: "source must be on the signer's domain"}
		}
	} else {
		// From outside Atoll: only public content can be mentioned.
		if kind == "group" || (kind == "item" && !a.wasPublic(ctx, target)) {
			return invalid("target is not something on this site")
		}
	}
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO inbox (source, target, signer) VALUES (?, ?, ?)
		ON CONFLICT (source, target) DO UPDATE SET signer = excluded.signer, attempts = 0, next_attempt_at = 0`,
		source, target, signer)
	if err != nil {
		return err
	}
	wake(a.wakeInbox)
	return nil
}

func (a *App) ProcessInbox(ctx context.Context) int {
	var jobs []queued
	a.each(ctx, `SELECT id, source, target, signer, attempts FROM inbox WHERE next_attempt_at <= ? ORDER BY id LIMIT 50`,
		[]any{a.nowMs()}, func(s scanner) error {
			var j queued
			if err := s.Scan(&j.id, &j.source, &j.target, &j.signer, &j.attempts); err != nil {
				return err
			}
			jobs = append(jobs, j)
			return nil
		})
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		var err error
		if j.signer != "" {
			err = a.verifyMention(ctx, j.signer, j.source, j.target)
		} else {
			err = a.verifyOutsideMention(ctx, j.source, j.target)
		}
		var permanent errPermanent
		if err == nil || errors.As(err, &permanent) || j.attempts+1 >= maxDeliveryAttempts {
			if err != nil {
				a.log.Info("webmention not verified", "source", j.source, "target", j.target, "error", err)
			}
			a.db.ExecContext(ctx, `DELETE FROM inbox WHERE id = ?`, j.id)
			continue
		}
		a.db.ExecContext(ctx, `UPDATE inbox SET attempts = attempts + 1, next_attempt_at = ? WHERE id = ?`,
			a.now().Add(retryDelay(j.attempts+1)).UnixMilli(), j.id)
	}
	return len(jobs)
}

func (a *App) dropMention(ctx context.Context, source, target string) error {
	if err := a.touchReplies(ctx, source, target); err != nil {
		return err
	}
	if err := a.dropFollower(ctx, source, target); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, `DELETE FROM mentions WHERE source = ? AND target = ?`, source, target)
	if err == nil {
		_, err = a.db.ExecContext(ctx, `
			DELETE FROM notifications WHERE target = ? AND (source = ? OR (kind = 'reaction'
				AND NOT EXISTS (SELECT 1 FROM mentions m WHERE m.target = notifications.target AND m.rel = 'reaction')))`, target, source)
	}
	return err
}

// sameTarget compares a reference with a Webmention target, treating the two
// spellings of a home URL as one.
func (a *App) sameTarget(ref, target string) bool {
	if ref == target {
		return true
	}
	d1, ok1 := a.domainOfHome(ref)
	d2, ok2 := a.domainOfHome(target)
	return ok1 && ok2 && d1 == d2
}

// relRank orders relations so that an item referring to a target in several
// ways is recorded under the most specific one.
var relRank = map[string]int{wire.RelReply: 4, wire.RelQuote: 3, wire.RelReaction: 2, wire.RelMention: 1}

// verifyMention fetches the source item from the signer's instance and
// records what it says about the target.
func (a *App) verifyMention(ctx context.Context, signer, source, target string) error {
	item, err := a.fetchItem(ctx, signer, source)
	if errors.Is(err, ErrNotFound) {
		// Gone, or not shown to us: either way there is nothing to record.
		return a.dropMention(ctx, source, target)
	}
	if err != nil {
		return err
	}
	meta := item.Meta()
	if meta.Deleted {
		return a.dropMention(ctx, source, target)
	}

	kind := a.targetKind(ctx, target)
	eventAt := wire.ParseTime(item.DatePublished)
	if eventAt == 0 || eventAt > a.nowMs() {
		eventAt = a.nowMs()
	}
	best := ""
	refersToTarget := false
	for _, ref := range meta.Refs {
		if !a.sameTarget(ref.URL, target) {
			continue
		}
		refersToTarget = true
		switch ref.Rel {
		case wire.RelFollow:
			// The list of followers is public, so it takes no one who has not
			// said it publicly.
			if kind == "home" && !meta.Restricted() {
				if err := a.addFollower(ctx, signer, source, eventAt); err != nil {
					return err
				}
			}
		case wire.RelJoin, wire.RelLeave:
			if kind == "group" {
				if err := a.memberEvent(ctx, target, signer, ref.Rel, eventAt); err != nil {
					return err
				}
			}
		case wire.RelReply, wire.RelQuote, wire.RelReaction:
			if kind == "item" && relRank[ref.Rel] > relRank[best] {
				best = ref.Rel
			}
		case wire.RelMention:
			if kind != "group" && relRank[ref.Rel] > relRank[best] {
				best = ref.Rel
			}
		}
	}
	if !refersToTarget {
		return a.dropMention(ctx, source, target)
	}
	if kind == "home" {
		// An invitation is addressed to a person and names the group.
		for _, ref := range meta.Refs {
			if ref.Rel == wire.RelInvite {
				if err := a.invited(ctx, ref.URL, signer); err != nil {
					return err
				}
				best = "" // the invitation notifies on its own
			}
		}
	}
	if best == "" {
		return nil
	}

	if best == wire.RelReply {
		if takes, err := a.takesReply(ctx, signer, source, target); err != nil {
			return err
		} else if !takes {
			return a.dropMention(ctx, source, target)
		}
	}

	visibility := wire.VisibilityPublic
	if meta.Restricted() {
		visibility = wire.VisibilityRestricted
	}
	emoji, private := "", false
	if best == wire.RelReaction {
		if item.ContentText != nil {
			emoji = *item.ContentText
		}
		if !isEmoji(emoji) {
			return a.dropMention(ctx, source, target)
		}
		private = !meta.Disclosed
	}
	var known, same bool
	a.db.QueryRowContext(ctx, `
		SELECT 1, rel = ? AND visibility = ? AND group_url = ? AND emoji = ? AND private = ? AND published_at = ?
		FROM mentions WHERE source = ? AND target = ?`,
		best, visibility, meta.Group, emoji, private, eventAt, source, target).Scan(&known, &same)
	if same {
		return nil // nothing that the reply list would show differently
	}
	// It may be on lists that the new version keeps it off.
	if err := a.touchReplies(ctx, source, target); err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO mentions (source, target, rel, domain, visibility, group_url, emoji, private, published_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source, target) DO UPDATE SET rel = excluded.rel, visibility = excluded.visibility,
			group_url = excluded.group_url, emoji = excluded.emoji, private = excluded.private, published_at = excluded.published_at`,
		source, target, best, signer, visibility, meta.Group, emoji, private, eventAt, a.nowMs())
	if err != nil {
		return err
	}
	if err := a.touchReplies(ctx, source, target); err != nil {
		return err
	}
	if a.isSelf(signer) {
		return nil
	}
	if kind == "home" && best == wire.RelMention {
		// A reply to the owner that also mentions them is announced once, as the reply.
		for _, ref := range meta.Refs {
			if _, own := a.localItemID(ref.URL); !own || (ref.Rel != wire.RelReply && ref.Rel != wire.RelQuote) {
				continue
			}
			if ref.Rel == wire.RelReply {
				if takes, err := a.takesReply(ctx, signer, source, ref.URL); err != nil {
					return err
				} else if !takes {
					continue
				}
			}
			return nil
		}
	}
	a.peer(ctx, signer, peerDocMaxAge)
	if best == wire.RelReaction {
		// Reactions to one item share a notification, which a new one brings back.
		if !known {
			a.notifyAgain(ctx, best, "", "", target, "")
		}
		return nil
	}
	a.notify(ctx, best, signer, source, target, "")
	return nil
}

// takesReply reports whether someone may reply to one of the owner's items:
// to what is posted in a group, only its members can. Their own instance should
// not have let others try, but it can be older or not be Atoll. A reply taken
// before stays when its author leaves the group.
func (a *App) takesReply(ctx context.Context, from, source, target string) (bool, error) {
	id, _ := a.localItemID(target)
	var groupURL string
	var taken bool
	err := a.db.QueryRowContext(ctx, `
		SELECT group_url, EXISTS (SELECT 1 FROM mentions WHERE source = ? AND target = ? AND rel = 'reply') FROM items WHERE id = ?`,
		source, target, id).Scan(&groupURL, &taken)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil // deleted for good; there is no group to protect
	}
	if err != nil {
		return false, err
	}
	if groupURL == "" || taken || a.isMember(ctx, groupURL, from) {
		return true, nil
	}
	g, err := a.group(ctx, groupURL)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if g.Mine || g.Status != statusActive {
		return false, nil
	}
	// They may have joined since the member list was last copied, however
	// recent that is: unlike a feed, a reply is not asked about again.
	if err := a.refreshGroup(ctx, groupURL, 0); err != nil {
		return false, err
	}
	return a.isMember(ctx, groupURL, from), nil
}

func (a *App) fetchItem(ctx context.Context, domain, id string) (*wire.Item, error) {
	return a.fetchItemAs(ctx, domain, id, true)
}

// fetchItemAs fetches an item with or without saying who asks.
func (a *App) fetchItemAs(ctx context.Context, domain, id string, signed bool) (*wire.Item, error) {
	if a.isSelf(domain) {
		posts, err := a.loadOwn(ctx, `WHERE i.id = ?`, strings.TrimPrefix(id, a.itemURL("")))
		if err != nil {
			return nil, err
		}
		if len(posts) == 0 {
			return nil, ErrNotFound
		}
		item := a.wireItem(ctx, posts[0])
		return &item, nil
	}
	wireID, ok := a.remoteItemID(domain, id)
	if !ok {
		return nil, ErrNotFound
	}
	var item wire.Item
	status, err := a.getJSON(ctx, id+".json", signed, &item)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		// Other items leave a marker when they are deleted; reactions and follows do not.
		if _, err := a.db.ExecContext(ctx, `DELETE FROM remote_items WHERE url = ? AND type IN ('reaction', 'follow')`, id); err != nil {
			return nil, err
		}
		return nil, ErrNotFound
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", domain, status)
	}
	if item.ID != wireID {
		return nil, errPermanent{fmt.Errorf("%s returned a different item", domain)}
	}
	if err := a.storeRemoteItem(ctx, domain, &item, false, nil); err != nil {
		return nil, err
	}
	return &item, nil
}

// addFollower records who follows the owner, and which item says so. Someone
// who stopped and follows again has a new item, and the Webmentions about the
// two can arrive in any order.
func (a *App) addFollower(ctx context.Context, domain, source string, at int64) error {
	if a.isSelf(domain) {
		return nil
	}
	res, err := a.db.ExecContext(ctx, `INSERT OR IGNORE INTO followers (domain, source, followed_at) VALUES (?, ?, ?)`, domain, source, at)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		a.recordFollowers(ctx, n)
		a.peer(ctx, domain, peerDocMaxAge)
		a.notifyAgain(ctx, "follow", domain, "", "", "")
		return nil
	}
	_, err = a.db.ExecContext(ctx, `UPDATE followers SET source = ?1, followed_at = ?2 WHERE domain = ?3 AND source <> ?1 AND followed_at <= ?2`,
		source, at, domain)
	return err
}

// dropFollower removes the follower an item stood for, unless a later item
// has taken its place.
func (a *App) dropFollower(ctx context.Context, source, target string) error {
	if d, ok := a.domainOfHome(target); !ok || !a.isSelf(d) {
		return nil
	}
	res, err := a.db.ExecContext(ctx, `DELETE FROM followers WHERE source = ?`, source)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		a.recordFollowers(ctx, -n)
	}
	return nil
}

// verifyOutsideMention checks a Webmention from a site that is not an Atoll
// instance, by reading the page and looking for a link to the target. What
// it finds waits for the owner's approval before anyone else sees it.
func (a *App) verifyOutsideMention(ctx context.Context, source, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := a.do(withRedirects(ctx), request{url: source, accept: "text/html"})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
		return a.dropMention(ctx, source, target)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", source, res.StatusCode)
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "html") {
		return errPermanent{errors.New("source is not an HTML page")}
	}
	doc, err := xhtml.Parse(io.LimitReader(res.Body, maxHTMLSize))
	if err != nil {
		return errPermanent{err}
	}
	base := res.Request.URL
	links, title := false, ""
	walkHTML(doc, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode {
			return true
		}
		if n.Data == "title" && title == "" && n.FirstChild != nil {
			title = strings.TrimSpace(n.FirstChild.Data)
		}
		for _, name := range []string{"href", "src"} {
			if v, ok := attrOK(n, name); ok {
				if u, err := base.Parse(v); err == nil {
					u.Fragment = ""
					if a.sameTarget(u.String(), target) {
						links = true
					}
				}
			}
		}
		return true
	})
	if !links {
		return a.dropMention(ctx, source, target)
	}
	if title == "" {
		title = source
	}
	domain := wire.HostOf(source)
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO mentions (source, target, rel, domain, external, title, status, published_at, created_at)
		VALUES (?, ?, 'mention', ?, 1, ?, 'pending', ?, ?)
		ON CONFLICT (source, target) DO UPDATE SET title = excluded.title`,
		source, target, domain, clip(title, 300), a.nowMs(), a.nowMs())
	if err != nil {
		return err
	}
	a.notify(ctx, "outside_mention", domain, source, target, "")
	return nil
}
