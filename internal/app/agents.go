package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jysperm/Atoll/internal/wire"
)

// An agent can answer other people's posts for the owner. Answers the owner
// asked for are ordinary posts. Those prompted by what others wrote go through
// AgentReply, which holds agents to what the owner allows and to what the
// people in the conversation want.

const (
	agentSettingsKey = "agent_replies"
	audienceNobody   = "nobody"
	kindDraft        = "agent_draft"

	outcomeChanged   = "changed"
	outcomeDiscarded = "discarded"

	maxAgentNote = 200
	maxForAgent  = 50
	// How far up a conversation is looked through for what people said about agents.
	maxAbove   = 500
	aboveFetch = 12 * time.Second
)

type byAgentKey struct{}

// ByAgent marks what is done by one of the owner's agents.
func ByAgent(ctx context.Context) context.Context { return context.WithValue(ctx, byAgentKey{}, true) }

func isByAgent(ctx context.Context) bool { return ctx.Value(byAgentKey{}) != nil }

type AgentSettings struct {
	Proactive  bool     `json:"proactive" jsonschema:"whether agents take care of the timeline and answer others without being told to each time. When false, nobody can ask them, whatever answers says"`
	Answers    Audience `json:"answers" jsonschema:"who can ask the owner's agents, which answer nobody else by themselves. kind is nobody (default), public (everyone), following (people the owner follows), direct (the domains in to) or group (members of the group)"`
	Unreviewed Audience `json:"unreviewed" jsonschema:"out of those, whose answers go out without the owner's review. The same kinds; nobody by default"`
	Note       string   `json:"note,omitempty" jsonschema:"what people read before they ask, such as how soon the agent answers"`
}

type AgentSettingsUpdate struct {
	Proactive  *bool     `json:"proactive,omitempty" jsonschema:"whether agents take care of the timeline and answer others without being told to each time. The tools for that are only offered while it is true; after turning it on, the client may have to reconnect to get them"`
	Answers    *Audience `json:"answers,omitempty" jsonschema:"who can ask the owner's agents, which answer nobody else by themselves. kind is nobody, public (everyone), following (people the owner follows), direct (the domains in to) or group (members of the group)"`
	Unreviewed *Audience `json:"unreviewed,omitempty" jsonschema:"out of those, whose answers go out without the owner's review. The same kinds."`
	Note       *string   `json:"note,omitempty" jsonschema:"what people read before they ask, such as how soon the agent answers. One line of plain text; empty removes it."`
}

func (a *App) AgentSettings(ctx context.Context) AgentSettings {
	st := AgentSettings{Proactive: true, Answers: Audience{Kind: audienceNobody}, Unreviewed: Audience{Kind: audienceNobody}}
	json.Unmarshal([]byte(a.setting(ctx, agentSettingsKey)), &st)
	return st
}

// mayAsk reports whether the owner's agents answer someone at present.
func (a *App) mayAsk(ctx context.Context, st AgentSettings, domain string) bool {
	return st.Proactive && a.inAudience(ctx, st.Answers, domain)
}

func (a *App) SetAgentSettings(ctx context.Context, in AgentSettingsUpdate) (AgentSettings, error) {
	st := a.AgentSettings(ctx)
	if in.Proactive != nil {
		st.Proactive = *in.Proactive
	}
	for _, change := range []struct {
		from *Audience
		to   *Audience
	}{{in.Answers, &st.Answers}, {in.Unreviewed, &st.Unreviewed}} {
		if change.from == nil {
			continue
		}
		if change.from.Kind == audienceNobody {
			*change.to = Audience{Kind: audienceNobody}
			continue
		}
		clean, err := a.cleanAudience(ctx, *change.from)
		if err != nil {
			return st, err
		}
		*change.to = clean
	}
	if in.Note != nil {
		if st.Note = oneLine(*in.Note); utf8.RuneCountInString(st.Note) > maxAgentNote {
			return st, invalid("the note must be at most %d characters", maxAgentNote)
		}
	}
	encoded, err := json.Marshal(st)
	if err != nil {
		return st, err
	}
	return st, a.setSetting(ctx, agentSettingsKey, string(encoded))
}

// PublicAgent is what every visitor is told about the owner's agent.
func (a *App) PublicAgent(ctx context.Context) (answers bool, note string) {
	if agent := a.agentFor(ctx, ""); agent != nil {
		return true, agent.Note
	}
	return false, ""
}

// agentFor is what a requester is told about the owner's agent: nothing when
// it does not answer them.
func (a *App) agentFor(ctx context.Context, requester string) *wire.AskAgent {
	st := a.AgentSettings(ctx)
	if !a.mayAsk(ctx, st, requester) {
		return nil
	}
	return &wire.AskAgent{Note: st.Note}
}

// addressesSomeone reports whether refs mention or reply to anyone but the owner.
func (a *App) addressesSomeone(refs []wire.Ref) bool {
	return slices.ContainsFunc(refs, func(ref wire.Ref) bool {
		switch ref.Rel {
		case wire.RelMention:
			domain, ok := a.domainOfHome(ref.URL)
			return ok && !a.isSelf(domain)
		case wire.RelReply:
			_, own := a.localItemID(ref.URL)
			return !own
		}
		return false
	})
}

func (a *App) addressesOwner(p *Post) bool {
	return slices.ContainsFunc(p.Refs, func(ref wire.Ref) bool {
		switch ref.Rel {
		case wire.RelMention:
			domain, ok := a.domainOfHome(ref.URL)
			return ok && a.isSelf(domain)
		case wire.RelReply:
			_, own := a.localItemID(ref.URL)
			return own
		}
		return false
	})
}

// statedFor is what a post says about agents, as far as it concerns the owner.
// Asking without being allowed to is an ordinary mention.
func (a *App) statedFor(ctx context.Context, p *Post) string {
	if p.Agents == wire.AgentsAsk && !(a.addressesOwner(p) && a.mayAsk(ctx, a.AgentSettings(ctx), p.Author.Domain)) {
		return ""
	}
	return p.Agents
}

// stated returns, for a post and what is above it, the post in which each
// person last said something about agents. fetching limits how long it looks for
// posts that are not here.
func (a *App) stated(ctx, fetching context.Context, post *Post) (map[string]*Post, error) {
	above, err := a.above(ctx, fetching, post)
	if err != nil {
		return nil, err
	}
	out := map[string]*Post{}
	for _, p := range above {
		if p.Agents != "" && out[p.Author.Domain] == nil {
			out[p.Author.Domain] = p
		}
	}
	return out, nil
}

// unwanted returns who wants answers from people only, if anyone does.
func unwanted(stated map[string]*Post) string {
	for domain, p := range stated {
		if p.Agents == wire.AgentsNone {
			return domain
		}
	}
	return ""
}

type AgentReplyInput struct {
	URL        string `json:"url" jsonschema:"URL of the post to answer"`
	Content    string `json:"content" jsonschema:"the answer, in Markdown"`
	AssistedBy string `json:"assisted_by,omitempty" jsonschema:"the name of your model, as in post_create"`
	Review     bool   `json:"review,omitempty" jsonschema:"have the owner review it first: when you are not sure that it should be said, such as what its readers cannot see for themselves"`
}

type AgentReply struct {
	Status string `json:"status" jsonschema:"sent, or review: it waits for the owner, who finds it on top of their notifications"`
	Post   *Post  `json:"post,omitempty" jsonschema:"the reply, when it was sent"`
}

func (a *App) AgentReply(ctx context.Context, in AgentReplyInput) (*AgentReply, error) {
	post, err := a.someonesPost(ctx, in.URL)
	if err != nil {
		return nil, err
	}
	refused := func(reason string) error {
		return &Error{Status: http.StatusForbidden, Message: reason + ". If the owner told you to write this, publish it with post_create."}
	}
	settings, author := a.AgentSettings(ctx), post.Author.Domain
	if !settings.Proactive {
		return nil, refused("the owner has turned off that agents answer others on their own")
	}
	mayAsk := a.mayAsk(ctx, settings, author)
	fetching, cancel := context.WithTimeout(ctx, aboveFetch)
	defer cancel()
	stated, err := a.stated(ctx, fetching, post)
	if err != nil {
		return nil, err
	}
	if who := unwanted(stated); who != "" {
		return nil, refused(who + " wants only people to answer in this conversation")
	}
	// In a conversation that the owner's side asked for, the answer can still wait for review.
	if !mayAsk && stated[a.cfg.Domain] == nil {
		return nil, refused("the owner does not let agents answer " + author)
	}
	var answered bool
	if err := a.db.QueryRowContext(ctx, `SELECT `+answeredBy(`?`), post.URL).Scan(&answered); err != nil {
		return nil, err
	}
	if answered {
		return nil, &Error{Status: http.StatusConflict, Message: "the owner's reply to this post is there already"}
	}
	reply := PostInput{Content: in.Content, Assisted: true, AssistedBy: in.AssistedBy, Refs: []wire.Ref{{Rel: wire.RelReply, URL: post.URL}}}
	if strings.TrimSpace(in.Content) == "" {
		return nil, invalid("the answer is empty")
	}
	if !in.Review && mayAsk && a.inAudience(ctx, settings.Unreviewed, author) {
		sent, err := a.CreatePost(ctx, reply)
		if err != nil {
			return nil, err
		}
		return &AgentReply{Status: "sent", Post: sent}, nil
	}
	// What cannot be sent is better refused now than when the owner agrees.
	if _, err := a.resolveInput(ctx, reply, nil); err != nil {
		return nil, err
	}
	if _, err := a.db.ExecContext(ctx, `
		INSERT INTO agent_answers (item_url, draft, assisted_by, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (item_url) DO UPDATE SET draft = excluded.draft, assisted_by = excluded.assisted_by, outcome = '', created_at = excluded.created_at`,
		post.URL, strings.TrimSpace(in.Content), oneLine(in.AssistedBy), a.nowMs()); err != nil {
		return nil, err
	}
	a.notifyAgain(ctx, kindDraft, author, post.URL, "", "")
	return &AgentReply{Status: "review"}, nil
}

// someonesPost returns a post by someone else that can be answered.
func (a *App) someonesPost(ctx context.Context, id string) (*Post, error) {
	if _, own := a.localItemID(id); own {
		return nil, invalid("this is the owner's own post")
	}
	posts, err := a.postsByID(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if posts[id] == nil {
		domain := a.hostOf(id)
		if domain == "" {
			return nil, ErrNotFound
		}
		if _, err := a.fetchItem(ctx, domain, id); err != nil {
			return nil, err
		}
		if posts, err = a.postsByID(ctx, []string{id}); err != nil {
			return nil, err
		}
	}
	if p := posts[id]; p != nil && !p.Deleted && p.Type != typeReaction && p.Type != typeFollow {
		return p, nil
	}
	return nil, ErrNotFound
}

type AgentDraft struct {
	Post       *Post  `json:"post" jsonschema:"what it answers"`
	Content    string `json:"content"`
	HTML       string `json:"html,omitempty"`
	AssistedBy string `json:"assisted_by,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// AgentDrafts lists what waits for the owner's review, the oldest first.
func (a *App) AgentDrafts(ctx context.Context) ([]*AgentDraft, error) {
	out, urls := []*AgentDraft{}, []string{}
	err := a.each(ctx, `SELECT item_url, draft, assisted_by, created_at FROM agent_answers WHERE draft <> '' AND outcome = '' ORDER BY created_at, item_url`, nil, func(s scanner) error {
		d, at, url := &AgentDraft{}, int64(0), ""
		if err := s.Scan(&url, &d.Content, &d.AssistedBy, &at); err != nil {
			return err
		}
		d.CreatedAt = wire.FormatTime(at)
		out, urls = append(out, d), append(urls, url)
		return nil
	})
	if err != nil {
		return nil, err
	}
	posts, err := a.postsByID(ctx, urls)
	if err != nil {
		return nil, err
	}
	for i, d := range out {
		d.Post = posts[urls[i]]
		if ctx.Value(markdownOnlyKey{}) == nil {
			d.HTML, _ = a.renderMarkdown(ctx, d.Content)
		}
	}
	return slices.DeleteFunc(out, func(d *AgentDraft) bool { return d.Post == nil || d.Post.Deleted }), nil
}

// SendDraft publishes an answer that the owner has approved, with the text as
// they changed it, if they did.
func (a *App) SendDraft(ctx context.Context, id, content string) (*Post, error) {
	var draft, by string
	err := a.db.QueryRowContext(ctx, `SELECT draft, assisted_by FROM agent_answers WHERE item_url = ? AND draft <> '' AND outcome = ''`, id).Scan(&draft, &by)
	if err != nil {
		return nil, notFound(err)
	}
	if content = strings.TrimSpace(content); content == "" {
		content = draft
	}
	return a.CreatePost(ctx, PostInput{Content: content, Assisted: true, AssistedBy: by, Refs: []wire.Ref{{Rel: wire.RelReply, URL: id}}})
}

// DiscardDraft leaves the post unanswered.
func (a *App) DiscardDraft(ctx context.Context, id string) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE agent_answers SET outcome = ? WHERE item_url = ? AND draft <> '' AND outcome = ''`, outcomeDiscarded, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return forgetDraftNotice(ctx, tx, id)
	})
}

// answeredBy is a condition: the owner's side has replied to the post. A note
// for the owner alone tells its author nothing, so it does not count.
func answeredBy(url string) string {
	return `EXISTS (SELECT 1 FROM item_refs ir JOIN items i ON i.id = ir.item_id
		WHERE ir.rel = 'reply' AND ir.url = ` + url + ` AND i.deleted_at IS NULL AND i.audience <> '` + audienceSelf + `')`
}

// settleDraft notes that a post was answered with content, whatever an agent
// proposed.
func settleDraft(ctx context.Context, tx *sql.Tx, id, content string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_answers WHERE item_url = ? AND (draft = '' OR draft = ?)`, id, strings.TrimSpace(content)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_answers SET outcome = ? WHERE item_url = ?`, outcomeChanged, id); err != nil {
		return err
	}
	return forgetDraftNotice(ctx, tx, id)
}

// ReviewedAnswer is what an agent proposed and the owner did not send as it was,
// for agents to learn from.
type ReviewedAnswer struct {
	URL      string `json:"url" jsonschema:"the post it was to answer"`
	Proposed string `json:"proposed" jsonschema:"what the agent wrote"`
	Outcome  string `json:"outcome" jsonschema:"changed: the owner sent another answer, which is in the conversation; discarded: they sent none"`
}

func (a *App) reviewedAnswers(ctx context.Context, ids []string) ([]ReviewedAnswer, error) {
	var out []ReviewedAnswer
	err := a.each(ctx, `SELECT item_url, draft, outcome FROM agent_answers WHERE outcome <> '' AND item_url IN (`+placeholders(len(ids))+`) ORDER BY created_at, item_url`,
		anys(ids), func(s scanner) error {
			var r ReviewedAnswer
			if err := s.Scan(&r.URL, &r.Proposed, &r.Outcome); err != nil {
				return err
			}
			out = append(out, r)
			return nil
		})
	return out, err
}

func forgetDraftNotice(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE kind = ? AND source = ?`, kindDraft, id)
	return err
}

type PostForAgent struct {
	*Post
	Why string `json:"why" jsonschema:"asked: its author asked the owner's agent, which answers with agent_reply. answered: it answers what you or another agent of the owner wrote for them in a conversation that the owner's side started; go on with post_create if there is more to say."`
}

// postsForAgent lists the posts of others that wait for an agent, the oldest first.
func (a *App) postsForAgent(ctx context.Context) ([]PostForAgent, error) {
	out, urls := []PostForAgent{}, []string{}
	err := a.each(ctx, `
		SELECT m.source FROM mentions m JOIN remote_items r ON r.url = m.source
		WHERE m.rel IN ('reply', 'mention', 'quote') AND m.external = 0 AND m.status = 'visible' AND m.created_at > ? AND r.deleted = 0
			AND m.source NOT IN (SELECT item_url FROM agent_answers)
			AND NOT `+answeredBy(`m.source`)+`
		GROUP BY m.source ORDER BY MIN(m.created_at), m.source`, []any{a.now().Add(-maxBacklog).UnixMilli()}, func(s scanner) error {
		var url string
		if err := s.Scan(&url); err != nil {
			return err
		}
		urls = append(urls, url)
		return nil
	})
	if err != nil {
		return nil, err
	}
	posts, err := a.postsByID(ctx, urls)
	if err != nil {
		return nil, err
	}
	fetching, cancel := context.WithTimeout(ctx, aboveFetch)
	defer cancel()
	settings := a.AgentSettings(ctx)
	for _, url := range urls {
		post := posts[url]
		if post == nil || len(out) >= maxForAgent {
			continue
		}
		stated, err := a.stated(ctx, fetching, post)
		if err != nil {
			return nil, err
		}
		if unwanted(stated) != "" {
			continue
		}
		if asked := stated[post.Author.Domain]; asked != nil && a.addressesOwner(asked) && a.mayAsk(ctx, settings, post.Author.Domain) {
			out = append(out, PostForAgent{Post: post, Why: "asked"})
		} else if stated[a.cfg.Domain] != nil {
			before, err := a.postsByID(ctx, []string{post.replyTo()})
			if err != nil {
				return nil, err
			}
			if p := before[post.replyTo()]; p != nil && p.Mine && p.Assisted {
				out = append(out, PostForAgent{Post: post, Why: "answered"})
			}
		}
	}
	return out, nil
}

// leaveUnanswered keeps posts from coming up again for agents. A draft stays.
func (a *App) leaveUnanswered(ctx context.Context, urls []string) error {
	for _, url := range urls {
		if err := leavePost(ctx, a.db, url, a.nowMs()); err != nil {
			return err
		}
	}
	return nil
}

// leavePost keeps one post from coming up again. db can be a transaction.
func leavePost(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, url string, now int64) error {
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO agent_answers (item_url, created_at) VALUES (?, ?)`, url, now)
	return err
}

// above returns a post and what it replies to, one after the other, up to the
// first of the conversation or the last that can be had.
func (a *App) above(ctx, fetching context.Context, post *Post) ([]*Post, error) {
	chain, seen := []*Post{post}, map[string]bool{post.URL: true}
	for len(chain) < maxAbove {
		var ids []string
		err := a.each(ctx, `
			WITH RECURSIVE up (id, step) AS (
				SELECT ?, 0
				UNION
				SELECT COALESCE((SELECT ir.url FROM item_refs ir WHERE ir.item_id = substr(up.id, ?) AND ? || ir.item_id = up.id AND ir.rel = 'reply'),
					(SELECT rr.url FROM remote_refs rr WHERE rr.item_url = up.id AND rr.rel = 'reply')), step + 1
				FROM up WHERE up.id IS NOT NULL AND step < ?)
			SELECT id FROM up WHERE step > 0 AND id IS NOT NULL ORDER BY step`,
			[]any{chain[len(chain)-1].URL, len(a.itemURL("")) + 1, a.itemURL(""), maxAbove}, func(s scanner) error {
				var id string
				if err := s.Scan(&id); err != nil {
					return err
				}
				ids = append(ids, id)
				return nil
			})
		if err != nil {
			return nil, err
		}
		posts, err := a.postsByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		added := false
		for _, id := range ids {
			if seen[id] {
				return chain, nil
			}
			p := posts[id]
			if p == nil {
				if a.hostOf(id) == "" || len(a.fetchItems(fetching, []string{id}, true)) == 0 {
					return chain, nil
				}
				found, err := a.postsByID(ctx, []string{id})
				if err != nil {
					return nil, err
				}
				p = found[id]
			}
			if p == nil || p.Deleted {
				return chain, nil
			}
			seen[id], added = true, true
			chain = append(chain, p)
		}
		if !added {
			break
		}
	}
	return chain, nil
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
