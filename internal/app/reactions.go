package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jysperm/Atoll/internal/wire"
)

// Counts are numbers of what is in an item's reply list, which its author's
// instance keeps.
type Counts struct {
	Replies   int             `json:"replies"`
	Reactions []ReactionCount `json:"reactions,omitempty" jsonschema:"public reactions, the most used emoji first"`
	Private   int             `json:"private,omitempty" jsonschema:"own posts only: reactions only the owner can see, not included in the others"`
}

type ReactionCount struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
}

type OwnReaction struct {
	Emoji  string `json:"emoji"`
	Public bool   `json:"public" jsonschema:"whether anyone but the post's author can see who reacted"`
}

type Reactor struct {
	Person  Person `json:"person"`
	Emoji   string `json:"emoji"`
	Private bool   `json:"private,omitempty" jsonschema:"only the owner can see this reaction"`
	// The author's instance says so, but the person's own does not.
	Unconfirmed  bool `json:"unconfirmed,omitempty" jsonschema:"verification failed: this person's own instance does not have the reaction, so it was taken back or never existed"`
	Unverifiable bool `json:"unverifiable,omitempty" jsonschema:"this person's own instance could not be reached to verify the reaction"`
}

type ReactInput struct {
	URL    string `json:"url" jsonschema:"URL of the post"`
	Emoji  string `json:"emoji" jsonschema:"a single emoji, such as 👍 ❤️ 😍 😂 😅 🎉 👏 🔥 💯 💡 🙏 🤗 🙋 🤔 👀 😮 😱 😢 😡 👎. It replaces an earlier reaction to the same post. Empty takes the reaction back."`
	Public bool   `json:"public,omitempty" jsonschema:"let everyone who can see the post know that the owner reacted, which also brings the post to the owner's followers. Otherwise only the post's author knows. A public reaction stays public until it is taken back."`
}

// isEmoji accepts one emoji, including those made of several code points.
func isEmoji(s string) bool {
	if len(s) > 60 {
		return false
	}
	if keycapPattern.MatchString(s) {
		return true
	}
	var first, prev rune
	symbols := 0
	for _, r := range s {
		switch {
		case isEmojiBase(r):
			flag := symbols == 1 && regionalIndicator(prev) && regionalIndicator(r)
			if symbols > 0 && prev != '‍' && !flag {
				return false
			}
			symbols++
		case unicode.Is(unicode.Sk, r), r == '‍', r == '️':
		default:
			return false
		}
		if first == 0 {
			first = r
		}
		prev = r
	}
	return symbols > 0 && isEmojiBase(first)
}

var keycapPattern = regexp.MustCompile(`^[0-9#*]\x{FE0F}?\x{20E3}$`)

// isEmojiBase is loose, since the emoji are not a category of their own: it
// takes all symbols of the category that has most of them, and the few emoji
// outside it. Left out for simplicity: the flags spelled with invisible tags
// (England, Scotland, Wales) and emoji newer than Go's Unicode tables.
func isEmojiBase(r rune) bool {
	return unicode.Is(unicode.So, r) || strings.ContainsRune("‼⁉ℹ↔◻◼◽◾⤴⤵〰〽", r)
}

func regionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// React sets, changes or takes back the owner's reaction to an item. There is
// at most one per item. It returns nil when none is left.
func (a *App) React(ctx context.Context, in ReactInput) (*OwnReaction, error) {
	in.URL, in.Emoji = strings.TrimSpace(in.URL), strings.TrimSpace(in.Emoji)
	var existing, oldEmoji string
	var wasPublic bool
	err := a.db.QueryRowContext(ctx, `
		SELECT i.id, i.content, i.disclosed FROM item_refs ir JOIN items i ON i.id = ir.item_id
		WHERE ir.rel = 'reaction' AND ir.url = ? AND i.deleted_at IS NULL LIMIT 1`, in.URL).Scan(&existing, &oldEmoji, &wasPublic)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if in.Emoji == "" {
		if existing == "" {
			return nil, nil
		}
		return nil, a.DeletePost(ctx, existing)
	}
	if !isEmoji(in.Emoji) {
		return nil, invalid("a reaction is a single emoji")
	}
	target, err := a.reactionTarget(ctx, in.URL)
	if err != nil {
		return nil, err
	}
	if target.Mine {
		return nil, invalid("the owner cannot react to their own post")
	}
	out := &OwnReaction{Emoji: in.Emoji, Public: wasPublic || in.Public}
	if existing != "" && oldEmoji == out.Emoji && wasPublic == out.Public {
		return out, nil
	}
	spec := &itemSpec{typ: typeReaction, content: out.Emoji, publishedAt: a.nowMs(), disclosed: out.Public, notify: true,
		refs: []wire.Ref{{Rel: wire.RelReaction, URL: in.URL}}, audience: audienceDirect, to: []string{target.Author.Domain}}
	if out.Public {
		a.discloseTo(ctx, spec, target)
	}

	ownEntry := func(id string) wire.Reply {
		return wire.Reply{URL: a.itemURL(id), Rel: wire.RelReaction, Emoji: out.Emoji, Date: wire.FormatTime(a.nowMs())}
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if existing == "" {
			id, err := a.insertItem(ctx, tx, spec)
			if err != nil || !out.Public {
				return err
			}
			return a.listOwn(ctx, tx, in.URL, ownEntry(id))
		}
		now := a.nowMs()
		// To everyone else a reaction begins when it is made public.
		_, err := tx.ExecContext(ctx, `
			UPDATE items SET content = ?, audience = ?, audience_group = ?, group_url = ?, disclosed = ?,
				published_at = CASE WHEN ? THEN ? ELSE published_at END, modified_at = ?, changed_at = ?
			WHERE id = ?`,
			spec.content, spec.audience, spec.audienceGroup, spec.group, spec.disclosed,
			out.Public && !wasPublic, now, now, now, existing)
		if err != nil {
			return err
		}
		if err := a.writeItemParts(ctx, tx, existing, spec); err != nil {
			return err
		}
		if err := a.queueWebmention(ctx, tx, a.itemURL(existing), in.URL); err != nil {
			return err
		}
		if !out.Public {
			return nil
		}
		return a.listOwn(ctx, tx, in.URL, ownEntry(existing))
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeOutbox)
	return out, nil
}

// discloseTo gives a public reaction the widest audience the target has, as
// far as the owner can serve it. For someone else's item that is limited to
// the people they follow or chose, the owner does not know who those are: the
// reaction itself then goes to the author, whose instance passes it on.
func (a *App) discloseTo(ctx context.Context, spec *itemSpec, target *Post) {
	if target.Group != nil {
		if g, err := a.activeGroup(ctx, target.Group.URL); err == nil {
			spec.group, spec.to = g.URL, nil
			spec.audience = audiencePublic
			if g.Visibility == "private" {
				spec.audience, spec.audienceGroup = audienceGroup, g.URL
			}
			return
		}
	}
	if target.Visibility == wire.VisibilityPublic {
		spec.audience, spec.to = audiencePublic, nil
	}
}

func (a *App) reactionTarget(ctx context.Context, id string) (*Post, error) {
	posts, err := a.postsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if posts[id] == nil {
		domain := a.hostOf(id)
		if domain == "" || a.isSelf(domain) {
			return nil, ErrNotFound
		}
		peer, err := a.peer(ctx, domain, peerDocMaxAge)
		if err != nil {
			return nil, err
		}
		if peer.Atoll == 0 {
			return nil, invalid("%s does not run Atoll, so it cannot receive a reaction", domain)
		}
		if _, err := a.fetchItem(ctx, domain, id); err != nil {
			return nil, err
		}
		if posts, err = a.postsByID(ctx, []string{id}); err != nil {
			return nil, err
		}
	}
	target := posts[id]
	if target == nil || target.Deleted {
		return nil, ErrNotFound
	}
	if target.Type == typeReaction {
		return nil, invalid("a reaction cannot be reacted to")
	}
	return target, nil
}

// listedTo returns a SQL condition on "mentions m" for the references to the
// owner's items that a requester may learn of. It assumes that they may see
// the item itself.
func listedTo(requester string) (string, []any) {
	return `(m.status = 'visible' AND m.private = 0 AND (m.visibility = 'public' OR m.rel = 'reaction' OR m.domain = ?
		OR (m.group_url <> '' AND EXISTS (
			SELECT 1 FROM group_members gm WHERE gm.group_url = m.group_url AND gm.domain = ? AND gm.status = 'active'))))`,
		[]any{requester, requester}
}

type tally struct {
	replies   int
	reactions map[string]int
}

// countMentions counts the replies and reactions to the owner's items that
// satisfy a condition on "mentions m", keyed by item id.
func (a *App) countMentions(ctx context.Context, ids []string, cond string, args []any) (map[string]*tally, error) {
	out := map[string]*tally{}
	if len(ids) == 0 {
		return out, nil
	}
	for _, id := range ids {
		out[id] = &tally{reactions: map[string]int{}}
	}
	err := a.each(ctx, `
		SELECT m.target, m.rel, m.emoji, COUNT(*) FROM mentions m
		WHERE m.target IN (`+placeholders(len(ids))+`) AND m.rel IN ('reply', 'reaction') AND `+cond+`
		GROUP BY m.target, m.rel, m.emoji`, append(anys(ids), args...), func(s scanner) error {
		var id, rel, emoji string
		var n int
		if err := s.Scan(&id, &rel, &emoji, &n); err != nil {
			return err
		}
		if rel == wire.RelReply {
			out[id].replies += n
		} else {
			out[id].reactions[emoji] += n
		}
		return nil
	})
	return out, err
}

// tallyReplies counts the replies and reactions in a list.
func tallyReplies(list []wire.Reply) *tally {
	t := &tally{reactions: map[string]int{}}
	for _, r := range list {
		switch r.Rel {
		case wire.RelReply:
			t.replies++
		case wire.RelReaction:
			t.reactions[r.Emoji]++
		}
	}
	return t
}

func (t *tally) view(private int) *Counts {
	if t.replies == 0 && private == 0 && len(t.reactions) == 0 {
		return nil
	}
	c := &Counts{Replies: t.replies, Private: private}
	for emoji, n := range t.reactions {
		c.Reactions = append(c.Reactions, ReactionCount{Emoji: emoji, Count: n})
	}
	sort.Slice(c.Reactions, func(i, j int) bool {
		x, y := c.Reactions[i], c.Reactions[j]
		return x.Count > y.Count || (x.Count == y.Count && x.Emoji < y.Emoji)
	})
	return c
}

// touchReplies notes that the reply list of one of the owner's items changed,
// so that instances with a copy get it again. It looks at the recorded
// reference: call it after recording one and before dropping one. References
// only the owner knows of are in no list anyone else sees.
func (a *App) touchReplies(ctx context.Context, source, target string) error {
	localID, ok := a.localItemID(target)
	if !ok {
		return nil
	}
	_, err := a.db.ExecContext(ctx, `
		UPDATE items SET replies_changed_at = ? WHERE id = ? AND EXISTS (
			SELECT 1 FROM mentions m WHERE m.source = ? AND m.target = ? AND m.private = 0
				AND (m.visibility = 'public' OR m.rel = 'reaction' OR m.group_url <> ''))`,
		a.nowMs(), localID, source, target)
	return err
}

// cleanReplies keeps the usable entries of a reply list another instance sent.
// Whoever reacted counts once, whatever the list says.
func (a *App) cleanReplies(in []wire.Reply) []wire.Reply {
	out := []wire.Reply{}
	reacted := map[string]bool{}
	for _, r := range in {
		if wire.HostOf(r.URL) == "" || len(r.URL) > 2000 || len(r.Rel) > 32 || len(out) >= maxListedReplies {
			continue
		}
		if r.Rel == wire.RelReaction {
			domain := a.hostOf(r.URL)
			if domain == "" || !isEmoji(r.Emoji) || reacted[domain] {
				continue
			}
			reacted[domain] = true
		} else {
			r.Emoji = ""
		}
		r.Title, r.Date = clip(r.Title, 300), clip(r.Date, 40)
		out = append(out, r)
	}
	return out
}

// storedReplies returns the reply lists that came with other people's items,
// keyed by item id.
func (a *App) storedReplies(ctx context.Context, ids []string) (map[string][]wire.Reply, error) {
	out := map[string][]wire.Reply{}
	err := a.each(ctx, `SELECT url, replies FROM remote_items WHERE url IN (`+placeholders(len(ids))+`)`, anys(ids), func(s scanner) error {
		var id, raw string
		if err := s.Scan(&id, &raw); err != nil {
			return err
		}
		var list []wire.Reply
		json.Unmarshal([]byte(raw), &list)
		out[id] = list
		return nil
	})
	return out, err
}

// addPrivateReplies adds to the reply lists of other people's items the private
// replies by others that this instance has. The author's instance does not list
// those, as it does not tell one reader what another may see.
//
// Visitors do not get them, nor those of the owner's own that listOwn put there.
func (a *App) addPrivateReplies(ctx context.Context, lists map[string][]wire.Reply, ids []string) error {
	if ctx.Value(publicOnlyKey{}) != nil {
		return a.dropOwnPrivateReplies(ctx, lists, ids)
	}
	// Those to the owner's items are in mentions, where the owner can hide them.
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		_, own := a.localItemID(id)
		return own
	})
	return a.each(ctx, `
		SELECT rr.url, r.url, r.published_at FROM remote_refs rr JOIN remote_items r ON r.url = rr.item_url
		WHERE rr.rel = 'reply' AND rr.url IN (`+placeholders(len(ids))+`) AND r.visibility = 'restricted' AND r.group_url = '' AND r.listed = 1 AND r.deleted = 0
		ORDER BY r.published_at, r.url`, anys(ids), func(s scanner) error {
		var target string
		var published int64
		reply := wire.Reply{Rel: wire.RelReply}
		if err := s.Scan(&target, &reply.URL, &published); err != nil {
			return err
		}
		reply.Date = wire.FormatTime(published)
		list := lists[target]
		if slices.ContainsFunc(list, func(r wire.Reply) bool { return r.URL == reply.URL }) {
			return nil
		}
		at := slices.IndexFunc(list, func(r wire.Reply) bool { return r.Date > reply.Date })
		if at < 0 {
			at = len(list)
		}
		lists[target] = slices.Insert(list, at, reply)
		return nil
	})
}

func (a *App) dropOwnPrivateReplies(ctx context.Context, lists map[string][]wire.Reply, ids []string) error {
	return a.each(ctx, `
		SELECT ir.url, ? || i.id FROM item_refs ir JOIN items i ON i.id = ir.item_id
		WHERE ir.rel = 'reply' AND ir.url IN (`+placeholders(len(ids))+`) AND i.audience <> 'public' AND i.group_url = ''`,
		append([]any{a.itemURL("")}, anys(ids)...), func(s scanner) error {
			var target, id string
			if err := s.Scan(&target, &id); err != nil {
				return err
			}
			lists[target] = slices.DeleteFunc(lists[target], func(r wire.Reply) bool { return r.URL == id })
			return nil
		})
}

// listOwn puts the owner's own reply or reaction on the stored list of
// someone else's item, until its author's instance sends the list again.
// An entry without a relation takes it off.
func (a *App) listOwn(ctx context.Context, tx *sql.Tx, target string, entry wire.Reply) error {
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT replies FROM remote_items WHERE url = ?`, target).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	list := []wire.Reply{}
	json.Unmarshal([]byte(raw), &list)
	list = slices.DeleteFunc(list, func(r wire.Reply) bool { return r.URL == entry.URL })
	if entry.Rel != "" {
		list = append(list, entry)
	}
	encoded, _ := json.Marshal(list)
	_, err = tx.ExecContext(ctx, `UPDATE remote_items SET replies = ? WHERE url = ?`, string(encoded), target)
	return err
}

// Reactors lists who reacted to an item: those everyone may know of first,
// then, on the owner's own items, the private ones.
func (a *App) Reactors(ctx context.Context, id string) ([]Reactor, error) {
	if _, ok := a.localItemID(id); ok {
		a.recheckMentions(ctx, id)
		return a.allOwnReactors(ctx, id)
	}
	domain := a.hostOf(id)
	if domain == "" {
		return nil, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if !a.freshCopies(ctx, []string{id})[id] {
		if _, err := a.fetchItem(ctx, domain, id); err != nil {
			return nil, err
		}
	}
	lists, err := a.storedReplies(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	var urls []string
	for _, r := range slices.Backward(lists[id]) {
		if r.Rel == wire.RelReaction {
			urls = append(urls, r.URL)
		}
	}
	found := a.checkListed(ctx, wire.RelReaction, id, urls)
	list := []Reactor{}
	for _, r := range slices.Backward(lists[id]) {
		if r.Rel != wire.RelReaction {
			continue
		}
		reactor := Reactor{Person: Person{Domain: a.hostOf(r.URL)}, Emoji: r.Emoji}
		if c, ok := found[r.URL]; ok {
			reactor.Unconfirmed, reactor.Unverifiable = !c.confirmed && !c.unanswered, c.unanswered
			if c.confirmed {
				reactor.Emoji = c.content
			}
		}
		list = append(list, reactor)
	}
	return list, a.nameReactors(ctx, list, true)
}

func (a *App) allOwnReactors(ctx context.Context, id string) ([]Reactor, error) {
	return a.ownReactors(ctx, id, `m.status = 'visible'`, nil)
}

// PublicReactors is what a visitor may know of who reacted to one of the
// owner's public items.
func (a *App) PublicReactors(ctx context.Context, id string) ([]Reactor, error) {
	if !a.wasPublic(ctx, id) {
		return nil, ErrNotFound
	}
	cond, args := listedTo("")
	return a.ownReactors(ctx, id, cond, args)
}

func (a *App) ownReactors(ctx context.Context, id, cond string, args []any) ([]Reactor, error) {
	list := []Reactor{}
	if a.targetKind(ctx, id) != "item" {
		return list, nil // deleted
	}
	err := a.each(ctx, `
		SELECT m.domain, m.emoji, m.private FROM mentions m WHERE m.target = ? AND m.rel = 'reaction' AND `+cond+`
		ORDER BY m.private, m.published_at DESC, m.id DESC LIMIT 500`, append([]any{id}, args...), func(s scanner) error {
		var r Reactor
		if err := s.Scan(&r.Person.Domain, &r.Emoji, &r.Private); err != nil {
			return err
		}
		list = append(list, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, a.nameReactors(ctx, list, false)
}

func (a *App) nameReactors(ctx context.Context, list []Reactor, fetch bool) error {
	domains := make([]string, len(list))
	for i, r := range list {
		domains[i] = r.Person.Domain
	}
	if fetch {
		a.parallel(domains[:min(len(domains), 30)], func(d string) { a.peer(ctx, d, peerDocMaxAge) })
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Person = people[list[i].Person.Domain]
	}
	return nil
}
