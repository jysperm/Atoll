package app

import (
	"context"
	"sync"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

type Thread struct {
	Post      *Post         `json:"post"`
	Ancestors []*Post       `json:"ancestors,omitempty" jsonschema:"what the item replies to, outermost first"`
	Replies   []ThreadReply `json:"replies" jsonschema:"replies and other references to the item"`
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
}

const (
	maxThreadReplies   = 100
	maxThreadAncestors = 6
)

// Thread loads an item and the conversation around it, for the owner. It
// fetches what this instance does not have yet.
func (a *App) Thread(ctx context.Context, id string) (*Thread, error) {
	if localID, ok := a.localItemID(id); ok {
		post, err := a.OwnPost(ctx, localID)
		if err != nil {
			return nil, err
		}
		t := &Thread{Post: post, Replies: []ThreadReply{}}
		err = a.each(ctx, `
			SELECT id, source, rel, external, title, status FROM mentions
			WHERE target = ? ORDER BY published_at ASC, id ASC LIMIT ?`, []any{post.ID, maxThreadReplies}, func(s scanner) error {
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
		a.fillReplies(ctx, t.Replies)
		t.Ancestors = a.ancestors(ctx, post)
		return t, nil
	}

	domain := a.hostOf(id)
	if domain == "" {
		return nil, ErrNotFound
	}
	// Ask the author's instance, which alone knows the replies; fall back to
	// our copy when it cannot be reached.
	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	item, fetchErr := a.fetchItem(fetchCtx, domain, id)
	cancel()
	posts, err := a.postsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	post := posts[id]
	if post == nil {
		if fetchErr != nil {
			return nil, ErrNotFound
		}
		return nil, ErrNotFound
	}
	t := &Thread{Post: post, Replies: []ThreadReply{}}
	if item != nil {
		for _, r := range item.Meta().Replies {
			if len(t.Replies) >= maxThreadReplies || wire.HostOf(r.URL) == "" {
				continue
			}
			t.Replies = append(t.Replies, ThreadReply{Rel: r.Rel, URL: r.URL, Title: clip(r.Title, 300), Outside: r.Title != ""})
		}
	}
	a.fillReplies(ctx, t.Replies)
	t.Ancestors = a.ancestors(ctx, post)
	return t, nil
}

// fillReplies loads the content behind each reply link, fetching in parallel
// what is not cached. A reply that cannot be loaded stays a bare link.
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

	var wg sync.WaitGroup
	limit := make(chan struct{}, 6)
	for _, id := range ids {
		if cached[id] != nil {
			continue
		}
		domain := a.hostOf(id)
		if domain == "" || a.isSelf(domain) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			if peer, err := a.peer(ctx, domain, peerDocMaxAge); err != nil || !peer.Atoll {
				return
			}
			a.fetchItem(ctx, domain, id)
		}()
	}
	wg.Wait()

	posts, _ := a.postsByID(ctx, ids)
	for i := range replies {
		if p := posts[replies[i].URL]; p != nil && !p.Deleted {
			replies[i].Post = p
			replies[i].URL, replies[i].Title = "", ""
		}
	}
}

func (a *App) ancestors(ctx context.Context, post *Post) []*Post {
	var chain []*Post
	seen := map[string]bool{post.ID: true}
	current := post
	for len(chain) < maxThreadAncestors {
		parent := ""
		for _, ref := range current.Refs {
			if ref.Rel == wire.RelReply {
				parent = ref.URL
				break
			}
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		posts, _ := a.postsByID(ctx, []string{parent})
		if posts[parent] == nil {
			domain := a.hostOf(parent)
			if domain == "" || a.isSelf(domain) {
				break
			}
			fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			if peer, err := a.peer(fetchCtx, domain, peerDocMaxAge); err == nil && peer.Atoll {
				a.fetchItem(fetchCtx, domain, parent)
			}
			cancel()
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
	localID, ok := a.localItemID(id)
	if !ok {
		localID = id
	}
	posts, err := a.loadOwn(ctx, `WHERE i.id = ? AND i.deleted_at IS NULL AND i.audience = 'public'`, localID)
	if err != nil {
		return nil, err
	}
	if len(posts) == 0 {
		return nil, ErrNotFound
	}
	post := posts[0]
	publicView(post)
	t := &Thread{Post: post, Replies: []ThreadReply{}}
	err = a.each(ctx, `
		SELECT source, rel, external, title FROM mentions
		WHERE target = ? AND status = 'visible' AND visibility = 'public' AND rel IN ('reply', 'quote', 'mention')
		ORDER BY published_at ASC, id ASC LIMIT ?`, []any{post.ID, maxThreadReplies}, func(s scanner) error {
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
	cached, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range t.Replies {
		if p := cached[t.Replies[i].URL]; p != nil && !p.Deleted && p.Visibility == wire.VisibilityPublic {
			publicView(p)
			t.Replies[i].Post = p
			t.Replies[i].URL, t.Replies[i].Title = "", ""
		}
	}
	// The public ancestors that are the owner's own.
	for _, anc := range a.ancestorsCached(ctx, post) {
		if anc.Visibility == wire.VisibilityPublic {
			publicView(anc)
			t.Ancestors = append(t.Ancestors, anc)
		}
	}
	return t, nil
}

func (a *App) ancestorsCached(ctx context.Context, post *Post) []*Post {
	var chain []*Post
	seen := map[string]bool{post.ID: true}
	current := post
	for len(chain) < maxThreadAncestors {
		parent := ""
		for _, ref := range current.Refs {
			if ref.Rel == wire.RelReply {
				parent = ref.URL
				break
			}
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		posts, _ := a.postsByID(ctx, []string{parent})
		p := posts[parent]
		if p == nil || p.Deleted {
			break
		}
		chain = append([]*Post{p}, chain...)
		current = p
	}
	return chain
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
	res, err := a.db.ExecContext(ctx, `UPDATE mentions SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
