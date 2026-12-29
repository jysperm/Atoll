package app

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

type TimelineQuery struct {
	View   string `json:"view,omitempty" jsonschema:"curated (default) applies the agent's stacks and annotations and shows replies under what they reply to; chronological is every post in time order with nothing merged"`
	Scope  string `json:"scope,omitempty" jsonschema:"all (default), following (only content outside groups) or groups (only group content)"`
	Group  string `json:"group,omitempty" jsonschema:"only content posted in this group"`
	Since  string `json:"since,omitempty" jsonschema:"only content published after this RFC 3339 time"`
	New    bool   `json:"new,omitempty" jsonschema:"only what came in or changed since an agent last went through the timeline, however long ago it was published"`
	Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100"`
}

type TimelineEntry struct {
	Kind  string      `json:"kind" jsonschema:"post or stack"`
	Post  *ListedPost `json:"post,omitempty"`
	Stack *Stack      `json:"stack,omitempty"`
}

type Timeline struct {
	Entries []TimelineEntry `json:"entries"`
	Next    string          `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

type timelineRow struct {
	id        string
	published int64
}

const (
	viewCurated       = "curated"
	viewChronological = "chronological"
	// viewConversations is for groups: what belongs together is shown
	// together, without what the agent made of the timeline.
	viewConversations = "conversations"
)

// onTimeline returns a subquery with the id and time of every item on the
// owner's timeline: their own, those pulled from people they follow and
// groups they are in, and those that a public reaction of someone they follow
// brought there. The last kind takes the time of the first such reaction, so
// further ones do not bring it back up. arrived_at is when each came to this
// instance, 0 for the owner's own.
func (a *App) onTimeline(scope, group string) (string, []any, error) {
	own := `i.deleted_at IS NULL AND i.listed = 1`
	remote := `r.in_timeline = 1 AND r.deleted = 0 AND r.listed = 1`
	reacted := `
		UNION ALL
		SELECT t.url, MIN(r.published_at), MIN(r.arrived_at) FROM remote_items r
		JOIN remote_refs rr ON rr.item_url = r.url AND rr.rel = 'reaction'
		JOIN remote_items t ON t.url = rr.url
		WHERE r.disclosed = 1 AND r.in_timeline = 1 AND r.deleted = 0
			AND t.in_timeline = 0 AND t.deleted = 0 AND t.listed = 1
		GROUP BY t.url`
	args := []any{a.itemURL("")}
	switch {
	case group != "":
		own += ` AND i.group_url = ?`
		remote += ` AND r.group_url = ?`
		reacted = ""
		args = append(args, group, group)
	case scope == "following":
		own += ` AND i.group_url = ''`
		remote += ` AND r.group_url = ''`
	case scope == "groups":
		own += ` AND i.group_url <> ''`
		remote += ` AND r.group_url <> ''`
		reacted = ""
	case scope != "" && scope != "all":
		return "", nil, invalid("scope must be all, following or groups")
	}
	return `(SELECT ? || i.id AS id, i.published_at AS published_at, 0 AS arrived_at FROM items i WHERE ` + own + `
		UNION ALL
		SELECT r.url, r.published_at, r.arrived_at FROM remote_items r WHERE ` + remote + reacted + `)`, args, nil
}

// Timeline is what the owner reads.
func (a *App) Timeline(ctx context.Context, q TimelineQuery) (*Timeline, error) {
	if q.View == "" {
		q.View = viewCurated
	}
	if q.View != viewCurated && q.View != viewChronological {
		return nil, invalid("view must be curated or chronological")
	}
	tl, err := a.timeline(ctx, q)
	if err != nil {
		return nil, err
	}
	a.refreshShown(ctx, tl)
	return tl, nil
}

func (a *App) timeline(ctx context.Context, q TimelineQuery) (*Timeline, error) {
	limit := clampLimit(q.Limit)
	items, itemsArgs, err := a.onTimeline(q.Scope, q.Group)
	if err != nil {
		return nil, err
	}
	where, args := ` WHERE 1 = 1`, itemsArgs[:len(itemsArgs):len(itemsArgs)]
	if q.Since != "" {
		t, err := time.Parse(time.RFC3339, q.Since)
		if err != nil {
			return nil, invalid("since must be an RFC 3339 time")
		}
		where += ` AND published_at > ?`
		args = append(args, t.UnixMilli())
	}
	if q.New {
		where += ` AND arrived_at > ?`
		args = append(args, a.reviewedUntil(ctx))
	}
	if q.Before != "" {
		t, id, err := parsePageCursor(q.Before)
		if err != nil {
			return nil, err
		}
		where += ` AND (published_at, id) < (?, ?)`
		args = append(args, t, id)
	}
	var rows []timelineRow
	err = a.each(ctx, `SELECT id, published_at FROM `+items+where+` ORDER BY published_at DESC, id DESC LIMIT ?`,
		append(args, limit+1), func(s scanner) error {
			var row timelineRow
			if err := s.Scan(&row.id, &row.published); err != nil {
				return err
			}
			rows = append(rows, row)
			return nil
		})
	if err != nil {
		return nil, err
	}

	out := &Timeline{Entries: []TimelineEntry{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = pageCursor(rows[limit-1].published, rows[limit-1].id)
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.id
	}

	stackOf := map[string]*Stack{}
	if q.View == viewCurated {
		if stackOf, err = a.stacksFor(ctx, ids); err != nil {
			return nil, err
		}
	}
	conversations := map[string]*conversation{}
	if q.View != viewChronological {
		var loose []string
		for _, id := range ids {
			if stackOf[id] == nil {
				loose = append(loose, id)
			}
		}
		if conversations, err = a.conversations(ctx, items, itemsArgs, loose, q.View == viewCurated); err != nil {
			return nil, err
		}
	}

	need := ids
	for _, c := range conversations {
		need = append(need, c.root)
		need = append(need, c.shown...)
	}
	posts, err := a.postsByID(ctx, need)
	if err != nil {
		return nil, err
	}
	var top []*ListedPost
	for _, r := range rows {
		if stack := stackOf[r.id]; stack != nil {
			// A stack sits where its newest item would, and its other items
			// do not appear on their own.
			if stack.newest == r.id {
				out.Entries = append(out.Entries, TimelineEntry{Kind: "stack", Stack: stack})
			}
			continue
		}
		var post *ListedPost
		if p := posts[r.id]; p != nil {
			post = &ListedPost{Post: *p}
		}
		if c := conversations[r.id]; c != nil {
			// So does a conversation.
			if c.newest != r.id || posts[c.root] == nil {
				continue
			}
			post = &ListedPost{Post: *posts[c.root]}
			for _, id := range c.shown {
				if p := posts[id]; p != nil && !p.Deleted {
					post.TopReplies = append(post.TopReplies, p)
				}
			}
		}
		if post == nil {
			continue
		}
		top = append(top, post)
		out.Entries = append(out.Entries, TimelineEntry{Kind: "post", Post: post})
	}
	if err := a.attachReactors(ctx, top); err != nil {
		return nil, err
	}
	return out, a.attachParents(ctx, top)
}

// attachReactors says whose public reaction brought an item to the timeline.
func (a *App) attachReactors(ctx context.Context, posts []*ListedPost) error {
	byID := map[string]*ListedPost{}
	for _, p := range posts {
		if !p.Mine {
			byID[p.URL] = p
		}
	}
	var ids, domains []string
	for id := range byID {
		ids = append(ids, id)
	}
	err := a.each(ctx, `
		SELECT t.url, r.domain, r.content FROM remote_items t
		JOIN remote_refs rr ON rr.url = t.url AND rr.rel = 'reaction'
		JOIN remote_items r ON r.url = rr.item_url
		WHERE t.url IN (`+placeholders(len(ids))+`) AND t.in_timeline = 0 AND r.disclosed = 1 AND r.in_timeline = 1 AND r.deleted = 0
		ORDER BY r.published_at, r.url`, anys(ids), func(s scanner) error {
		var id string
		var r Reactor
		if err := s.Scan(&id, &r.Person.Domain, &r.Emoji); err != nil {
			return err
		}
		byID[id].ReactedBy = append(byID[id].ReactedBy, r)
		domains = append(domains, r.Person.Domain)
		return nil
	})
	if err != nil {
		return err
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return err
	}
	for _, p := range byID {
		for i := range p.ReactedBy {
			p.ReactedBy[i].Person = people[p.ReactedBy[i].Person.Domain]
		}
	}
	return nil
}

// A conversation is an item on the timeline and the replies to it that are
// there as well. It appears once, where the newest of the items it shows
// would be.
type conversation struct {
	root   string
	shown  []string
	newest string

	replies []timelineRow
}

const maxTopReplies = 2

// conversations finds the conversation each of ids belongs to, keyed by every
// item in it. Items in a stack take no part.
func (a *App) conversations(ctx context.Context, items string, itemsArgs []any, ids []string, curated bool) (map[string]*conversation, error) {
	published := map[string]int64{}
	// present returns the ids that are on the timeline by themselves.
	present := func(ids []string) ([]string, error) {
		if len(ids) == 0 {
			return nil, nil
		}
		cond := ``
		if curated {
			cond = ` AND id NOT IN (SELECT item_url FROM stack_items)`
		}
		var out []string
		err := a.each(ctx, `SELECT id, published_at FROM `+items+` WHERE id IN (`+placeholders(len(ids))+`)`+cond,
			append(itemsArgs[:len(itemsArgs):len(itemsArgs)], anys(ids)...), func(s scanner) error {
				var id string
				var t int64
				if err := s.Scan(&id, &t); err != nil {
					return err
				}
				published[id] = t
				out = append(out, id)
				return nil
			})
		return out, err
	}

	// Up from each item to the first one of its conversation.
	parentOf := map[string]string{}
	frontier, err := present(ids)
	if err != nil {
		return nil, err
	}
	starts := frontier
	for len(frontier) > 0 {
		links, err := a.replyLinks(ctx, "id", frontier)
		if err != nil {
			return nil, err
		}
		var parents []string
		for _, l := range links {
			parents = append(parents, l.parent)
		}
		seen := len(published)
		found, err := present(parents)
		if err != nil {
			return nil, err
		}
		for _, l := range links {
			if _, ok := published[l.parent]; ok && parentOf[l.id] == "" {
				parentOf[l.id] = l.parent
			}
		}
		frontier = found
		if len(published) == seen {
			break
		}
	}
	rootOf := map[string]string{}
	byRoot := map[string]*conversation{}
	frontier = nil
	for _, id := range starts {
		root, visited := id, map[string]bool{id: true}
		for parentOf[root] != "" && !visited[parentOf[root]] {
			root = parentOf[root]
			visited[root] = true
		}
		if byRoot[root] == nil {
			byRoot[root] = &conversation{root: root}
			rootOf[root] = root
			frontier = append(frontier, root)
		}
	}
	// Down again, to every reply on the timeline.
	for len(frontier) > 0 {
		links, err := a.replyLinks(ctx, "parent", frontier)
		if err != nil {
			return nil, err
		}
		var children []string
		for _, l := range links {
			children = append(children, l.id)
		}
		if children, err = present(children); err != nil {
			return nil, err
		}
		onTimeline := map[string]bool{}
		for _, id := range children {
			onTimeline[id] = true
		}
		frontier = nil
		for _, l := range links {
			if !onTimeline[l.id] || rootOf[l.id] != "" {
				continue
			}
			parentOf[l.id], rootOf[l.id] = l.parent, rootOf[l.parent]
			c := byRoot[rootOf[l.id]]
			c.replies = append(c.replies, timelineRow{id: l.id, published: published[l.id]})
			frontier = append(frontier, l.id)
		}
	}

	chosen := map[string][]string{}
	if curated {
		var roots []string
		for id := range byRoot {
			roots = append(roots, id)
		}
		err := a.each(ctx, `SELECT item_url, replies FROM annotations WHERE replies <> 'null' AND item_url IN (`+placeholders(len(roots))+`)`,
			anys(roots), func(s scanner) error {
				var id, replies string
				if err := s.Scan(&id, &replies); err != nil {
					return err
				}
				list := []string{}
				json.Unmarshal([]byte(replies), &list)
				chosen[id] = list
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	out := map[string]*conversation{}
	for id, root := range rootOf {
		out[id] = byRoot[root]
	}
	for _, c := range byRoot {
		later := func(x, y string) bool {
			return published[x] > published[y] || (published[x] == published[y] && x > y)
		}
		sort.Slice(c.replies, func(i, j int) bool { return later(c.replies[i].id, c.replies[j].id) })
		if list, ok := chosen[c.root]; ok {
			c.shown = list
		} else if len(c.replies) > 0 {
			// The newest, and before it what it answers or another reply.
			newest := c.replies[0].id
			if parent := parentOf[newest]; parent != c.root {
				c.shown = []string{parent, newest}
			} else {
				for _, r := range c.replies[1:] {
					if parentOf[r.id] == c.root {
						c.shown = []string{r.id}
						break
					}
				}
				c.shown = append(c.shown, newest)
			}
		}
		c.newest = c.root
		for _, id := range c.shown {
			if rootOf[id] == c.root && later(id, c.newest) {
				c.newest = id
			}
		}
	}
	return out, nil
}

type replyLink struct{ id, parent string }

// replyLinks returns which items reply to which, for the given ids in column
// "id" or "parent".
func (a *App) replyLinks(ctx context.Context, column string, ids []string) ([]replyLink, error) {
	var links []replyLink
	err := a.each(ctx, `
		SELECT id, parent FROM (
			SELECT ? || ir.item_id AS id, ir.url AS parent FROM item_refs ir JOIN items i ON i.id = ir.item_id
			WHERE ir.rel = 'reply' AND i.deleted_at IS NULL
			UNION ALL
			SELECT rr.item_url, rr.url FROM remote_refs rr WHERE rr.rel = 'reply'
		) WHERE `+column+` IN (`+placeholders(len(ids))+`)`, append([]any{a.itemURL("")}, anys(ids)...), func(s scanner) error {
		var l replyLink
		if err := s.Scan(&l.id, &l.parent); err != nil {
			return err
		}
		links = append(links, l)
		return nil
	})
	return links, err
}

func (a *App) stacksFor(ctx context.Context, ids []string) (map[string]*Stack, error) {
	out := map[string]*Stack{}
	if len(ids) == 0 {
		return out, nil
	}
	stackIDs := map[string]bool{}
	err := a.each(ctx, `SELECT DISTINCT stack_id FROM stack_items WHERE item_url IN (`+placeholders(len(ids))+`)`, anys(ids),
		func(s scanner) error {
			var id string
			if err := s.Scan(&id); err != nil {
				return err
			}
			stackIDs[id] = true
			return nil
		})
	if err != nil {
		return nil, err
	}
	for id := range stackIDs {
		stack, err := a.stack(ctx, id)
		if err != nil {
			return nil, err
		}
		// Deletions can leave a stack with nothing to gather.
		if len(stack.Posts) == 0 || (len(stack.Posts) == 1 && stack.Summary == "") {
			continue
		}
		for _, p := range stack.Posts {
			out[p.URL] = stack
		}
	}
	return out, nil
}

// PublicTimeline is what a visitor sees on the owner's site: the owner's
// public content outside groups.
func (a *App) PublicTimeline(ctx context.Context, only, before string, limit int) (*PostList, error) {
	ctx = withPublicOnly(ctx)
	out, err := a.ownPosts(ctx, `i.deleted_at IS NULL AND i.listed = 1 AND i.audience = 'public' AND i.group_url = ''`, only, before, limit)
	if err != nil {
		return nil, err
	}
	return out, a.publicListed(ctx, out.Posts...)
}

func (a *App) publicListed(ctx context.Context, posts ...*ListedPost) error {
	for _, p := range posts {
		p.ReactedBy = nil
		p.TopReplies = slices.DeleteFunc(p.TopReplies, func(r *Post) bool { return r.Visibility != wire.VisibilityPublic })
		if p.ReplyTo != nil && p.ReplyTo.Visibility != wire.VisibilityPublic {
			p.ReplyTo = nil
		}
		around := append([]*Post{&p.Post}, p.TopReplies...)
		if p.ReplyTo != nil {
			around = append(around, p.ReplyTo)
		}
		if err := a.publicView(ctx, around...); err != nil {
			return err
		}
	}
	return nil
}

// publicView leaves in posts only what any visitor may see.
func (a *App) publicView(ctx context.Context, posts ...*Post) error {
	var own []string
	for _, p := range posts {
		p.Audience, p.Annotation, p.MyReaction = nil, nil, nil
		p.AgentNote, p.Feedback = "", ""
		for i := range p.Quotes {
			if qp := p.Quotes[i].Post; qp != nil && !a.isPublicQuote(ctx, qp) {
				p.Quotes[i].Post = nil
			} else if qp != nil {
				qp.Translation = nil
			}
		}
		if p.Mine {
			own = append(own, p.URL)
		}
	}
	cond, args := listedTo("")
	counts, err := a.countMentions(ctx, own, cond, args)
	if err != nil {
		return err
	}
	for _, p := range posts {
		if c := counts[p.URL]; c != nil {
			p.Counts = c.view(0)
		}
	}
	return nil
}

func (a *App) isPublicQuote(ctx context.Context, p *QuotedPost) bool {
	if p.Visibility != wire.VisibilityPublic {
		return false
	}
	if p.Group != nil && !a.servesGroupTo(ctx, p.Group.URL, "") {
		return false
	}
	return true
}

// GroupPosts lists what was posted in one group, or in all of them when
// groupURL is empty. Replies are shown under what they reply to.
func (a *App) GroupPosts(ctx context.Context, groupURL, before string, limit int) (*PostList, error) {
	tl, err := a.timeline(ctx, TimelineQuery{View: viewConversations, Scope: "groups", Group: groupURL, Before: before, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: []*ListedPost{}, Next: tl.Next}
	for _, e := range tl.Entries {
		out.Posts = append(out.Posts, e.Post)
	}
	return out, nil
}
