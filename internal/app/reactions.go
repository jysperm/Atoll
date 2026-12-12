package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jysperm/Atoll/internal/wire"
)

// Counts are kept by the author's instance; on other people's items they are
// what it last reported.
type Counts struct {
	Replies   int             `json:"replies"`
	Reactions []ReactionCount `json:"reactions,omitempty" jsonschema:"public reactions, the most used emoji first"`
	Private   int             `json:"private,omitempty" jsonschema:"own items only: reactions only the owner can see, not included in the others"`
}

type ReactionCount struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
}

type OwnReaction struct {
	Emoji  string `json:"emoji"`
	Public bool   `json:"public" jsonschema:"whether anyone but the item's author can see who reacted"`
}

type Reactor struct {
	Person  Person `json:"person"`
	Emoji   string `json:"emoji"`
	Private bool   `json:"private,omitempty" jsonschema:"only the owner can see this reaction"`
}

type ReactInput struct {
	URL    string `json:"url" jsonschema:"id of the post"`
	Emoji  string `json:"emoji" jsonschema:"a single emoji, such as 👍 👎 ❤️ 😂 😍 😅 🎉 👏 🔥 💯 💡 🙏 🤗 🤔 👀 😮 😱 😢 😡. It replaces an earlier reaction to the same post. Empty takes the reaction back."`
	Public bool   `json:"public,omitempty" jsonschema:"let everyone who can see the post know that the owner reacted, which also brings the post to the owner's followers. Otherwise only the post's author knows. A public reaction stays public until it is taken back."`
}

// isEmoji accepts one emoji, including those made of several code points.
func isEmoji(s string) bool {
	if len(s) > 60 {
		return false
	}
	var first, prev rune
	symbols := 0
	for _, r := range s {
		switch {
		case unicode.Is(unicode.So, r):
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
	return symbols > 0 && unicode.Is(unicode.So, first)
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
	change := map[string]int{}
	if wasPublic {
		change[oldEmoji]--
	}
	if in.Emoji == "" {
		if existing == "" {
			return nil, nil
		}
		if err := a.DeletePost(ctx, existing); err != nil {
			return nil, err
		}
		return nil, a.tx(ctx, func(tx *sql.Tx) error { return a.adjustCounts(ctx, tx, in.URL, 0, change) })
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
	if out.Public {
		change[out.Emoji]++
	}
	spec := &itemSpec{typ: typeReaction, content: out.Emoji, publishedAt: a.nowMs(), disclosed: out.Public, notify: true,
		refs: []wire.Ref{{Rel: wire.RelReaction, URL: in.URL}}, audience: audienceDirect, to: []string{target.Author.Domain}}
	if out.Public {
		a.discloseTo(ctx, spec, target)
	}

	err = a.tx(ctx, func(tx *sql.Tx) error {
		if existing == "" {
			if _, err := a.insertItem(ctx, tx, spec); err != nil {
				return err
			}
			return a.adjustCounts(ctx, tx, in.URL, 0, change)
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
		return a.adjustCounts(ctx, tx, in.URL, 0, change)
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
		if !peer.Atoll {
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

// countMentions counts the replies and reactions to the owner's items that
// satisfy a condition on "mentions m", keyed by item id.
func (a *App) countMentions(ctx context.Context, ids []string, cond string, args []any) (map[string]*wire.Counts, error) {
	out := map[string]*wire.Counts{}
	if len(ids) == 0 {
		return out, nil
	}
	for _, id := range ids {
		out[id] = &wire.Counts{ID: id, Reactions: map[string]int{}}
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
			out[id].Replies += n
		} else {
			out[id].Reactions[emoji] += n
		}
		return nil
	})
	return out, err
}

func viewCounts(replies int, reactions map[string]int, private int) *Counts {
	if replies == 0 && private == 0 && len(reactions) == 0 {
		return nil
	}
	c := &Counts{Replies: replies, Private: private}
	for emoji, n := range reactions {
		c.Reactions = append(c.Reactions, ReactionCount{Emoji: emoji, Count: n})
	}
	sort.Slice(c.Reactions, func(i, j int) bool {
		x, y := c.Reactions[i], c.Reactions[j]
		return x.Count > y.Count || (x.Count == y.Count && x.Emoji < y.Emoji)
	})
	return c
}

// touchCounts notes that the numbers of one of the owner's items changed, so
// that instances with a copy are told. It looks at the recorded reference:
// call it after recording one and before dropping one. References only the
// owner knows of change no number anyone else sees.
func (a *App) touchCounts(ctx context.Context, source, target string) error {
	localID, ok := a.localItemID(target)
	if !ok {
		return nil
	}
	_, err := a.db.ExecContext(ctx, `
		UPDATE items SET counts_changed_at = ? WHERE id = ? AND EXISTS (
			SELECT 1 FROM mentions m WHERE m.source = ? AND m.target = ? AND m.private = 0
				AND (m.visibility = 'public' OR m.rel = 'reaction' OR m.group_url <> ''))`,
		a.nowMs(), localID, source, target)
	return err
}

// storeCounts keeps the numbers an instance reports for its own items.
func (a *App) storeCounts(ctx context.Context, domain string, feed *wire.Feed) error {
	if feed.Atoll == nil {
		return nil
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range feed.Atoll.Counts {
			reactions := map[string]int{}
			for emoji, n := range c.Reactions {
				if isEmoji(emoji) && n > 0 && len(reactions) < 100 {
					reactions[emoji] = n
				}
			}
			encoded, _ := json.Marshal(reactions)
			if _, err := tx.ExecContext(ctx, `UPDATE remote_items SET replies = ?, reactions = ? WHERE id = ? AND domain = ?`,
				max(c.Replies, 0), string(encoded), c.ID, domain); err != nil {
				return err
			}
		}
		return nil
	})
}

// adjustCounts applies what the owner just did to the stored numbers of
// someone else's item, until its author's instance reports them again.
func (a *App) adjustCounts(ctx context.Context, tx *sql.Tx, id string, replies int, change map[string]int) error {
	var stored string
	err := tx.QueryRowContext(ctx, `SELECT reactions FROM remote_items WHERE id = ?`, id).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	reactions := map[string]int{}
	json.Unmarshal([]byte(stored), &reactions)
	for emoji, n := range change {
		if reactions[emoji] += n; reactions[emoji] <= 0 {
			delete(reactions, emoji)
		}
	}
	encoded, _ := json.Marshal(reactions)
	_, err = tx.ExecContext(ctx, `UPDATE remote_items SET replies = MAX(replies + ?, 0), reactions = ? WHERE id = ?`,
		replies, string(encoded), id)
	return err
}

func (a *App) adjustReplyCounts(ctx context.Context, tx *sql.Tx, refs []wire.Ref, by int) error {
	for _, ref := range refs {
		if ref.Rel == wire.RelReply {
			if err := a.adjustCounts(ctx, tx, ref.URL, by, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reactors lists who reacted to an item: those everyone may know of first,
// then, on the owner's own items, the private ones.
func (a *App) Reactors(ctx context.Context, id string) ([]Reactor, error) {
	if _, ok := a.localItemID(id); ok {
		return a.ownReactors(ctx, id, `m.status = 'visible'`, nil)
	}
	domain := a.hostOf(id)
	if domain == "" {
		return nil, ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	item, err := a.fetchItem(ctx, domain, id)
	if err != nil {
		return nil, err
	}
	list := []Reactor{}
	replies := item.Meta().Replies
	for i := len(replies) - 1; i >= 0; i-- {
		r := replies[i]
		if d := a.hostOf(r.URL); r.Rel == wire.RelReaction && d != "" && isEmoji(r.Emoji) {
			list = append(list, Reactor{Person: Person{Domain: d}, Emoji: r.Emoji})
		}
	}
	return list, a.nameReactors(ctx, list, true)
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
