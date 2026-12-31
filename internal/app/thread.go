package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

type Thread struct {
	Post      *Post         `json:"post"`
	Ancestors []*Post       `json:"ancestors,omitempty" jsonschema:"what the post replies to, outermost first"`
	Replies   []ThreadReply `json:"replies" jsonschema:"replies and other references to the post"`
	Chat      bool          `json:"private_conversation,omitempty" jsonschema:"it belongs to a private conversation; conversation_get returns all of it"`
}

type ThreadReply struct {
	Rel  string `json:"rel"`
	Post *Post  `json:"post,omitempty"`
	// URL and Title describe a reference whose content could not be loaded,
	// or a page outside Atoll.
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	// MentionID and Status are set on the owner's own items, where the owner moderates.
	MentionID int64  `json:"mention_id,omitempty"`
	Status    string `json:"status,omitempty" jsonschema:"visible, hidden or pending (from outside Atoll, awaiting the owner's approval)"`
	Outside   bool   `json:"outside,omitempty" jsonschema:"comes from a site that is not an Atoll instance"`
	// The first replies to this one. The rest come with the reply's own thread.
	Replies []*Post `json:"replies,omitempty" jsonschema:"the first replies to this reply"`
	More    int     `json:"more,omitempty" jsonschema:"how many further replies to this reply there are; get them with post_get on it"`
}

const (
	maxThreadReplies   = 100
	maxThreadAncestors = 6
	maxNestedReplies   = 2
)

// Thread loads an item and the conversation around it, for the owner. It
// fetches what this instance does not have yet.
func (a *App) Thread(ctx context.Context, id string) (*Thread, error) {
	if localID, ok := a.localItemID(id); ok {
		a.recheckMentions(ctx, id)
		post, err := a.OwnPost(ctx, localID)
		if err != nil {
			return nil, err
		}
		t := &Thread{Post: post, Replies: []ThreadReply{}}
		if post.Deleted {
			return t, nil
		}
		err = a.each(ctx, `
			SELECT id, source, rel, external, title, status FROM mentions
			WHERE target = ? AND rel <> 'reaction' ORDER BY published_at ASC, id ASC LIMIT ?`, []any{post.URL, maxThreadReplies}, func(s scanner) error {
			var r ThreadReply
			if err := s.Scan(&r.MentionID, &r.URL, &r.Rel, &r.Outside, &r.Title, &r.Status); err != nil {
				return err
			}
			t.Replies = append(t.Replies, r)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return t, a.completeThread(ctx, t)
	}

	domain := a.hostOf(id)
	if domain == "" {
		return nil, ErrNotFound
	}
	posts, err := a.postsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	// Ask the author's instance for the latest replies; fall back to our copy
	// when it cannot be reached.
	if a.claim(id, reopenAge) || posts[id] == nil {
		fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		a.fetchItem(fetchCtx, domain, id)
		cancel()
		if posts, err = a.postsByID(ctx, []string{id}); err != nil {
			return nil, err
		}
	}
	post := posts[id]
	if post == nil {
		return nil, ErrNotFound
	}
	t := &Thread{Post: post, Replies: []ThreadReply{}}
	lists, err := a.storedReplies(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if err := a.addPrivateReplies(ctx, lists, []string{id}); err != nil {
		return nil, err
	}
	for _, r := range lists[id] {
		if len(t.Replies) < maxThreadReplies && r.Rel != wire.RelReaction {
			t.Replies = append(t.Replies, ThreadReply{Rel: r.Rel, URL: r.URL, Title: r.Title, Outside: r.Title != ""})
		}
	}
	return t, a.completeThread(ctx, t)
}

func (a *App) completeThread(ctx context.Context, t *Thread) error {
	// The author's instance may not have seen the owner's latest reply yet.
	own, err := a.cachedReplies(ctx, []string{t.Post.URL}, true)
	if err != nil {
		return err
	}
	listed := map[string]bool{}
	for _, r := range t.Replies {
		listed[r.URL] = true
	}
	for _, id := range own[t.Post.URL] {
		if !listed[id] {
			t.Replies = append(t.Replies, ThreadReply{Rel: wire.RelReply, URL: id})
		}
	}
	a.fillReplies(ctx, t.Replies)
	t.Ancestors = a.ancestors(ctx, t.Post, true)
	if t.Post.Visibility == wire.VisibilityRestricted && t.Post.Group == nil {
		roots, err := a.chatRoots(ctx)
		if err != nil {
			return err
		}
		t.Chat = roots[t.Post.URL] != ""
	}
	return nil
}

// fillReplies loads the content behind each reply link and the first replies
// to it, fetching what is not cached. A reply that cannot be loaded stays a
// bare link.
func (a *App) fillReplies(ctx context.Context, replies []ThreadReply) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var ids []string
	for _, r := range replies {
		if !r.Outside {
			ids = append(ids, r.URL)
		}
	}
	cached, _ := a.postsByID(ctx, ids)
	fresh := a.freshCopies(ctx, ids)
	var fetch []string
	for _, id := range ids {
		if p := cached[id]; p == nil || (!p.Mine && !fresh[id]) {
			fetch = append(fetch, id)
		}
	}
	a.fetchItems(ctx, fetch, true)

	nested, _ := a.listedReplies(ctx, ids)
	a.placeReplies(ctx, replies, nested, true)
}

// listedReplies returns the replies to each item that its author lists, which
// leaves out those they hid, the private ones this instance has, and the
// owner's own, which the author's instance may not have seen yet.
func (a *App) listedReplies(ctx context.Context, ids []string) (map[string][]string, error) {
	nested := map[string][]string{}
	lists, err := a.storedReplies(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := a.addPrivateReplies(ctx, lists, ids); err != nil {
		return nil, err
	}
	for id, list := range lists {
		for _, r := range list {
			if r.Rel == wire.RelReply && a.hostOf(r.URL) != "" && r.Title == "" {
				nested[id] = append(nested[id], r.URL)
			}
		}
	}
	err = a.each(ctx, `SELECT target, source FROM mentions WHERE target IN (`+placeholders(len(ids))+`)
		AND rel = 'reply' AND external = 0 AND status = 'visible' ORDER BY published_at, id`, anys(ids), func(s scanner) error {
		var target, source string
		if err := s.Scan(&target, &source); err != nil {
			return err
		}
		nested[target] = append(nested[target], source)
		return nil
	})
	if err != nil {
		return nil, err
	}
	mine, err := a.cachedReplies(ctx, ids, true)
	if err != nil {
		return nil, err
	}
	for id, list := range mine {
		for _, r := range list {
			if !slices.Contains(nested[id], r) {
				nested[id] = append(nested[id], r)
			}
		}
	}
	return nested, nil
}

// placeReplies loads what is now known about a list of replies and the
// replies to each of them.
func (a *App) placeReplies(ctx context.Context, replies []ThreadReply, nested map[string][]string, fetch bool) error {
	var ids []string
	for _, r := range replies {
		if !r.Outside {
			ids = append(ids, r.URL)
			ids = append(ids, nested[r.URL][:min(len(nested[r.URL]), maxNestedReplies)]...)
		}
	}
	posts, err := a.postsByID(ctx, ids)
	if err != nil {
		return err
	}
	if fetch {
		var missing []string
		for _, id := range ids {
			if posts[id] == nil {
				missing = append(missing, id)
			}
		}
		if len(a.fetchItems(ctx, missing, true)) > 0 {
			if posts, err = a.postsByID(ctx, ids); err != nil {
				return err
			}
		}
	}
	for i := range replies {
		r := &replies[i]
		p := posts[r.URL]
		if p == nil || p.Deleted {
			continue
		}
		list := nested[r.URL]
		for _, id := range list[:min(len(list), maxNestedReplies)] {
			if q := posts[id]; q != nil && !q.Deleted {
				r.Replies = append(r.Replies, q)
			}
		}
		r.More = max(len(list)-maxNestedReplies, 0)
		r.Post, r.URL, r.Title = p, "", ""
	}
	return nil
}

// freshCopies returns which items need no new look at their author's
// instance: those kept up to date by a pull, and those fetched just now.
func (a *App) freshCopies(ctx context.Context, ids []string) map[string]bool {
	out := map[string]bool{}
	a.each(ctx, `SELECT url FROM remote_items WHERE url IN (`+placeholders(len(ids))+`) AND (in_timeline = 1 OR fetched_at > ?)`,
		append(anys(ids), a.now().Add(-refreshAge).UnixMilli()), func(s scanner) error {
			var id string
			if err := s.Scan(&id); err != nil {
				return err
			}
			out[id] = true
			return nil
		})
	return out
}

// cachedReplies lists the replies to each item that this instance holds,
// oldest first: the owner's alone, or otherwise all the public ones.
func (a *App) cachedReplies(ctx context.Context, ids []string, ownOnly bool) (map[string][]string, error) {
	out := map[string][]string{}
	if len(ids) == 0 {
		return out, nil
	}
	in := `(` + placeholders(len(ids)) + `)`
	query := `
		SELECT ir.url AS target, ? || i.id AS id, i.published_at AS published_at, i.audience = 'public' AS public
		FROM item_refs ir JOIN items i ON i.id = ir.item_id
		WHERE ir.rel = 'reply' AND i.deleted_at IS NULL AND ir.url IN ` + in
	args := append([]any{a.itemURL("")}, anys(ids)...)
	if !ownOnly {
		query = `SELECT * FROM (` + query + `
			UNION ALL
			SELECT rr.url, r.url, r.published_at, r.visibility = 'public' FROM remote_refs rr JOIN remote_items r ON r.url = rr.item_url
			WHERE rr.rel = 'reply' AND r.deleted = 0 AND rr.url IN ` + in + `) WHERE public`
		args = append(args, anys(ids)...)
	}
	err := a.each(ctx, query+` ORDER BY published_at, id`, args, func(s scanner) error {
		var target, id string
		var published int64
		var public bool
		if err := s.Scan(&target, &id, &published, &public); err != nil {
			return err
		}
		out[target] = append(out[target], id)
		return nil
	})
	return out, err
}

// ancestors returns what an item replies to, outermost first. Without fetch
// it stops at the first one this instance does not have.
func (a *App) ancestors(ctx context.Context, post *Post, fetch bool) []*Post {
	var chain []*Post
	seen := map[string]bool{post.URL: true}
	current := post
	for len(chain) < maxThreadAncestors {
		parent := current.replyTo()
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		posts, _ := a.postsByID(ctx, []string{parent})
		if posts[parent] == nil && fetch {
			a.fetchItems(ctx, []string{parent}, true)
			posts, _ = a.postsByID(ctx, []string{parent})
		}
		p := posts[parent]
		if p == nil || p.Deleted {
			break
		}
		chain = append([]*Post{p}, chain...)
		current = p
	}
	return chain
}

// PublicThread is what a visitor sees on the page of one of the owner's
// public items: the item and the public replies the owner has not hidden.
func (a *App) PublicThread(ctx context.Context, id string) (*Thread, error) {
	ctx = withPublicOnly(ctx)
	localID, ok := a.localItemID(id)
	if !ok {
		localID = id
	}
	posts, err := a.loadOwn(ctx, `WHERE i.id = ? AND i.deleted_at IS NULL AND i.audience = 'public' AND i.type <> 'follow'`, localID)
	if err != nil {
		return nil, err
	}
	if len(posts) == 0 {
		return nil, ErrNotFound
	}
	post := posts[0]
	if err := a.publicView(ctx, post); err != nil {
		return nil, err
	}
	t := &Thread{Post: post, Replies: []ThreadReply{}}
	err = a.each(ctx, `
		SELECT source, rel, external, title FROM mentions
		WHERE target = ? AND status = 'visible' AND visibility = 'public' AND rel IN ('reply', 'quote', 'mention')
		ORDER BY published_at ASC, id ASC LIMIT ?`, []any{post.URL, maxThreadReplies}, func(s scanner) error {
		var r ThreadReply
		if err := s.Scan(&r.URL, &r.Rel, &r.Outside, &r.Title); err != nil {
			return err
		}
		t.Replies = append(t.Replies, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Visitors get what this instance already holds; nothing is fetched on
	// their behalf.
	var ids []string
	for _, r := range t.Replies {
		if !r.Outside {
			ids = append(ids, r.URL)
		}
	}
	nested, err := a.cachedReplies(ctx, ids, false)
	if err != nil {
		return nil, err
	}
	listed, err := a.listedReplies(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, list := range nested {
		nested[id] = slices.DeleteFunc(list, func(r string) bool { return !slices.Contains(listed[id], r) })
	}
	if err := a.placeReplies(ctx, t.Replies, nested, false); err != nil {
		return nil, err
	}
	for i := range t.Replies {
		r := &t.Replies[i]
		if r.Post == nil {
			continue
		}
		if r.Post.Visibility != wire.VisibilityPublic {
			*r = ThreadReply{Rel: r.Rel, URL: r.Post.URL}
			continue
		}
		if err := a.publicView(ctx, append(r.Replies, r.Post)...); err != nil {
			return nil, err
		}
	}
	// The public ancestors that are the owner's own.
	for _, anc := range a.ancestors(ctx, post, false) {
		if anc.Visibility == wire.VisibilityPublic {
			if err := a.publicView(ctx, anc); err != nil {
				return nil, err
			}
			t.Ancestors = append(t.Ancestors, anc)
		}
	}
	return t, nil
}

func (a *App) ModerateMention(ctx context.Context, id int64, action string) error {
	status := ""
	switch action {
	case "approve", "show":
		status = "visible"
	case "hide":
		status = "hidden"
	default:
		return invalid("action must be approve, show or hide")
	}
	var source, target string
	err := a.db.QueryRowContext(ctx, `UPDATE mentions SET status = ? WHERE id = ? RETURNING source, target`, status, id).Scan(&source, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return a.touchReplies(ctx, source, target)
}
