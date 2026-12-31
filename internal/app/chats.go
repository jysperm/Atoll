package app

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// A chat is a view of ordinary posts: a whole conversation from its first post
// on, by time.

const (
	maxChatPosts = 500
	maxChatFetch = 60
	chatFetch    = 10 * time.Second
)

type Chat struct {
	URL     string        `json:"url" jsonschema:"the first post of the conversation"`
	With    []Person      `json:"with" jsonschema:"the others in it"`
	Posts   []*Post       `json:"posts" jsonschema:"all posts in it, the oldest first; the reply ref of each says what it answers"`
	Earlier bool          `json:"earlier,omitempty" jsonschema:"there are earlier posts than these"`
	Drafts  []*AgentDraft `json:"drafts,omitempty" jsonschema:"answers by an agent that wait for the owner's review"`
	// Descriptions of results do not reach every agent, so the names have to do.
	Reviewed []ReviewedAnswer `json:"reviewed,omitempty" jsonschema:"earlier answers by an agent that the owner did not send as they were"`
}

// Chat returns the conversation that a post belongs to, fetching what this
// instance does not have yet.
func (a *App) Chat(ctx context.Context, id string) (*Chat, error) {
	posts, err := a.postsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	post := posts[id]
	if post == nil || post.Deleted {
		if post, err = a.someonesPost(ctx, id); err != nil {
			return nil, err
		}
	}
	fetching, cancel := context.WithTimeout(ctx, aboveFetch)
	defer cancel()
	above, err := a.above(ctx, fetching, post)
	if err != nil {
		return nil, err
	}
	root := above[len(above)-1]
	ids, err := a.below(ctx, root.URL)
	if err != nil {
		return nil, err
	}
	a.fetchMissing(ctx, root, ids)
	if ids, err = a.below(ctx, root.URL); err != nil {
		return nil, err
	}
	if posts, err = a.postsByID(ctx, ids); err != nil {
		return nil, err
	}
	out := &Chat{URL: root.URL, Posts: []*Post{}}
	for _, p := range posts {
		if !p.Deleted {
			out.Posts = append(out.Posts, p)
		}
	}
	slices.SortFunc(out.Posts, func(x, y *Post) int {
		if x.publishedMs != y.publishedMs {
			return int(x.publishedMs - y.publishedMs)
		}
		return strings.Compare(x.URL, y.URL)
	})
	authors := []string{}
	for _, p := range out.Posts {
		authors = append(authors, p.Author.Domain)
	}
	if out.With, err = a.company(ctx, root, authors); err != nil {
		return nil, err
	}
	if n := len(out.Posts) - maxChatPosts; n > 0 {
		out.Posts, out.Earlier = out.Posts[n:], true
	}
	drafts, err := a.AgentDrafts(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range drafts {
		if slices.Contains(ids, d.Post.URL) {
			out.Drafts = append(out.Drafts, d)
		}
	}
	if out.Reviewed, err = a.reviewedAnswers(ctx, ids); err != nil {
		return nil, err
	}
	if !isByAgent(ctx) {
		_, err = a.db.ExecContext(ctx, `UPDATE notifications SET read_at = ?, pushed_at = NULL WHERE read_at IS NULL AND kind <> ? AND source IN (`+placeholders(len(ids))+`)`,
			append([]any{a.nowMs(), kindDraft}, anys(ids)...)...)
	}
	return out, err
}

// company returns who else is in a conversation: those its first post is for, as
// far as that is known, and those who wrote in it.
func (a *App) company(ctx context.Context, root *Post, authors []string) ([]Person, error) {
	var domains []string
	if root != nil && root.Audience != nil {
		domains = append(domains, root.Audience.To...)
	}
	domains = append(domains, authors...)
	people, err := a.people(ctx, domains)
	if err != nil {
		return nil, err
	}
	out, seen := []Person{}, map[string]bool{"": true, a.cfg.Domain: true}
	for _, domain := range domains {
		if !seen[domain] {
			seen[domain] = true
			out = append(out, people[domain])
		}
	}
	return out, nil
}

// links is each reply this instance knows of, with what it replies to: from
// the posts it has, and from what others say about theirs. Those the owner hid
// are left out.
const links = `(
	SELECT ? || ir.item_id AS id, ir.url AS parent FROM item_refs ir JOIN items i ON i.id = ir.item_id
	WHERE ir.rel = 'reply' AND i.deleted_at IS NULL AND i.listed = 1
	UNION
	SELECT rr.item_url, rr.url FROM remote_refs rr
	WHERE rr.rel = 'reply' AND NOT EXISTS (SELECT 1 FROM mentions m WHERE m.source = rr.item_url AND m.target = rr.url AND m.status <> 'visible')
	UNION
	SELECT m.source, m.target FROM mentions m WHERE m.rel = 'reply' AND m.external = 0 AND m.status = 'visible'
	UNION
	SELECT json_extract(value, '$.url'), r.url FROM remote_items r, json_each(r.replies)
	WHERE json_extract(value, '$.rel') = 'reply' AND json_extract(value, '$.title') IS NULL)`

// below returns the ids of an item and everything under it.
func (a *App) below(ctx context.Context, root string) ([]string, error) {
	var ids []string
	err := a.each(ctx, `WITH RECURSIVE
		links (id, parent) AS MATERIALIZED `+links+`,
		tree (id) AS (SELECT ? UNION SELECT l.id FROM links l JOIN tree t ON l.parent = t.id)
		SELECT id FROM tree`, []any{a.itemURL(""), root}, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	})
	return ids, err
}

// fetchMissing gets the posts of a conversation that this instance does not
// have. Private ones were announced to it, so it is enough to look for what is
// missing; of others, the authors know about replies that it does not.
func (a *App) fetchMissing(ctx context.Context, root *Post, ids []string) {
	ctx, cancel := context.WithTimeout(ctx, chatFetch)
	defer cancel()
	asked := map[string]bool{}
	for len(asked) < maxChatFetch {
		posts, err := a.postsByID(ctx, ids)
		if err != nil {
			return
		}
		fresh := a.freshCopies(ctx, ids)
		var fetch []string
		for _, id := range ids {
			p := posts[id]
			stale := p != nil && !p.Mine && !fresh[id] && root.Visibility == wire.VisibilityPublic
			if (p == nil || stale) && !asked[id] && len(asked) < maxChatFetch {
				asked[id] = true
				// An open chat is asked for all the time, and must not wait
				// each time for an instance that does not answer.
				if a.claim("chat "+id, reopenAge) {
					fetch = append(fetch, id)
				}
			}
		}
		if len(fetch) == 0 || len(a.fetchItems(ctx, fetch, true)) == 0 {
			return
		}
		if ids, err = a.below(ctx, root.URL); err != nil {
			return
		}
	}
}

type ChatSummary struct {
	URL    string   `json:"url" jsonschema:"the first post of the conversation"`
	With   []Person `json:"with" jsonschema:"the others in it"`
	Last   *Post    `json:"last" jsonschema:"the latest post"`
	Posts  int      `json:"posts" jsonschema:"how many posts it has"`
	Unread bool     `json:"unread,omitempty" jsonschema:"the owner has not seen the latest from the others"`
	Draft  bool     `json:"draft,omitempty" jsonschema:"an answer by an agent waits for the owner's review"`
}

type ChatList struct {
	Chats []*ChatSummary `json:"conversations"`
	Next  string         `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

// Chats lists the owner's private conversations, the last active first.
func (a *App) Chats(ctx context.Context, before string, limit int) (*ChatList, error) {
	roots, err := a.chatRoots(ctx)
	if err != nil {
		return nil, err
	}
	type row struct {
		root string
		ids  []string
		last timelineRow
	}
	published, err := a.publishedAt(ctx, roots)
	if err != nil {
		return nil, err
	}
	byRoot := map[string]*row{}
	var rows []*row
	for id, root := range roots {
		r := byRoot[root]
		if r == nil {
			r = &row{root: root}
			byRoot[root] = r
			rows = append(rows, r)
		}
		r.ids = append(r.ids, id)
		if t := published[id]; t > r.last.published || (t == r.last.published && id > r.last.id) {
			r.last = timelineRow{id: id, published: t}
		}
	}
	earlier := func(x, y timelineRow) bool {
		return x.published < y.published || (x.published == y.published && x.id < y.id)
	}
	sort.Slice(rows, func(i, j int) bool { return earlier(rows[j].last, rows[i].last) })
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		rows = slices.DeleteFunc(rows, func(r *row) bool { return !earlier(r.last, timelineRow{id: id, published: t}) })
	}
	limit = clampLimit(limit)
	out := &ChatList{Chats: []*ChatSummary{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = pageCursor(rows[limit-1].last.published, rows[limit-1].last.id)
	}

	marked := func(query string) (map[string]bool, error) {
		found := map[string]bool{}
		err := a.each(ctx, query, nil, func(s scanner) error {
			var id string
			if err := s.Scan(&id); err != nil {
				return err
			}
			found[id] = true
			return nil
		})
		return found, err
	}
	unread, err := marked(`SELECT source FROM notifications WHERE read_at IS NULL AND kind IN ('reply', 'mention', 'quote')`)
	if err != nil {
		return nil, err
	}
	drafts, err := marked(`SELECT item_url FROM agent_answers WHERE draft <> '' AND outcome = ''`)
	if err != nil {
		return nil, err
	}
	var shown []string
	for _, r := range rows {
		shown = append(shown, r.root, r.last.id)
	}
	posts, err := a.postsByID(ctx, shown)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		c := &ChatSummary{URL: r.root, Last: posts[r.last.id], Posts: len(r.ids)}
		var authors []string
		slices.SortFunc(r.ids, func(x, y string) int { return int(published[x] - published[y]) })
		for _, id := range r.ids {
			authors = append(authors, a.hostOf(id))
			c.Unread = c.Unread || unread[id]
			c.Draft = c.Draft || drafts[id]
		}
		if c.With, err = a.company(ctx, posts[r.root], authors); err != nil {
			return nil, err
		}
		if c.Last != nil {
			out.Chats = append(out.Chats, c)
		}
	}
	return out, nil
}

// chatRoots returns the posts that belong to private conversations of the
// owner, each with the first post of its conversation. One starts with a post
// by the owner for certain people, or with a restricted one by someone else
// that mentions the owner or that the owner replied to. Readers do not learn
// who else can see a restricted post, so it may be one for many.
func (a *App) chatRoots(ctx context.Context) (map[string]string, error) {
	parents, starts := map[string]string{}, map[string]bool{}
	err := a.each(ctx, `
		SELECT ? || i.id, COALESCE((SELECT ir.url FROM item_refs ir WHERE ir.item_id = i.id AND ir.rel = 'reply'), ''), i.audience = 'direct'
		FROM items i WHERE i.audience <> 'public' AND i.group_url = '' AND i.listed = 1 AND i.deleted_at IS NULL
		UNION ALL
		SELECT r.url, COALESCE((SELECT rr.url FROM remote_refs rr WHERE rr.item_url = r.url AND rr.rel = 'reply'), ''),
			EXISTS (SELECT 1 FROM mentions m WHERE m.source = r.url AND m.status = 'visible' AND m.rel IN ('mention', 'reply'))
			OR EXISTS (SELECT 1 FROM item_refs ir JOIN items i ON i.id = ir.item_id
				WHERE ir.url = r.url AND ir.rel = 'reply' AND i.deleted_at IS NULL)
		FROM remote_items r WHERE r.visibility = 'restricted' AND r.group_url = '' AND r.listed = 1 AND r.deleted = 0
			AND NOT EXISTS (SELECT 1 FROM mentions m WHERE m.source = r.url AND m.status <> 'visible')`,
		[]any{a.itemURL("")}, func(s scanner) error {
			var id, parent string
			var start bool
			if err := s.Scan(&id, &parent, &start); err != nil {
				return err
			}
			parents[id], starts[id] = parent, start
			return nil
		})
	if err != nil {
		return nil, err
	}
	// What is above the topmost private post is public, or not here, or no post.
	var outside []string
	for _, parent := range parents {
		if _, ok := parents[parent]; !ok && parent != "" {
			outside = append(outside, parent)
		}
	}
	public, err := a.postsByID(ctx, outside)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for id := range parents {
		top, steps := id, 0
		for steps < len(parents) {
			if _, ok := parents[parents[top]]; !ok {
				break
			}
			top = parents[top]
			steps++
		}
		if above := public[parents[top]]; above != nil && !above.Deleted {
			continue
		}
		if starts[top] {
			out[id] = top
		}
	}
	return out, nil
}

func (a *App) publishedAt(ctx context.Context, ids map[string]string) (map[string]int64, error) {
	out := map[string]int64{}
	err := a.each(ctx, `SELECT ? || id, published_at FROM items UNION ALL SELECT url, published_at FROM remote_items`, []any{a.itemURL("")}, func(s scanner) error {
		var id string
		var t int64
		if err := s.Scan(&id, &t); err != nil {
			return err
		}
		if _, ok := ids[id]; ok {
			out[id] = t
		}
		return nil
	})
	return out, err
}
