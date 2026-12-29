package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jysperm/Atoll/internal/wire"
)

// The curation layer is written by the owner's agent and read by every
// client. It never changes the content itself, only how the timeline shows it.

const (
	emphasisHighlight = "highlight"
	emphasisFold      = "fold"
)

type Annotation struct {
	Emphasis    string       `json:"emphasis,omitempty" jsonschema:"highlight, fold, or empty"`
	Reason      string       `json:"reason,omitempty"`
	Replies     *[]string    `json:"replies,omitempty" jsonschema:"the replies chosen to appear under the post, when an agent chose them"`
	Translation *Translation `json:"translation,omitempty" jsonschema:"the post has been translated for the owner; agents are not given the text"`
}

func (an *Annotation) empty() bool {
	return an.Emphasis == "" && an.Reason == "" && an.Replies == nil && an.Translation == nil
}

// Translation is a post in the owner's first language, shown in its place to
// them alone.
type Translation struct {
	From    string `json:"from"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
	HTML    string `json:"html,omitempty"`
}

// storedTranslation remembers what it was translated to: it is of no use once
// the owner has chosen another first language.
type storedTranslation struct {
	To      string `json:"to"`
	From    string `json:"from"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
}

type TranslationInput struct {
	From    string `json:"from" jsonschema:"the language of the post, such as ja or pt-BR"`
	Title   string `json:"title,omitempty" jsonschema:"when the post has one"`
	Content string `json:"content,omitempty" jsonschema:"the whole body in the owner's first language, keeping the Markdown, links, @mentions and the author's tone"`
}

type AnnotationInput struct {
	URL         string            `json:"url" jsonschema:"URL of the post"`
	Emphasis    *string           `json:"emphasis,omitempty" jsonschema:"highlight to make the post stand out, fold to collapse it to one line, or an empty string for neither"`
	Reason      *string           `json:"reason,omitempty" jsonschema:"one short sentence, shown to the owner, saying why the post is highlighted or folded"`
	Replies     *[]string         `json:"replies,omitempty" jsonschema:"URLs of at most 2 replies to show under the post, when others than the default (the latest from people the owner follows) are more worth reading. An empty list shows none."`
	Translation *TranslationInput `json:"translation,omitempty" jsonschema:"shown to the owner instead of the original, which stays one tap away. Without title and content it removes the translation."`
	Note        *string           `json:"note,omitempty" jsonschema:"a note to yourself or the owner's other agents, which comes back as agent_note and is not shown to the owner; empty removes it"`
}

const maxNote = 2000

// Annotate sets what the agent says about individual timeline items. Fields
// left out keep their value; an item left with nothing set loses its annotation.
func (a *App) Annotate(ctx context.Context, items []AnnotationInput) error {
	if len(items) > 500 {
		return invalid("at most 500 posts per call")
	}
	languages := a.ReadLanguages(ctx)
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, in := range items {
			if err := a.annotate(ctx, tx, in, languages); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) annotate(ctx context.Context, tx *sql.Tx, in AnnotationInput, languages ReadLanguages) error {
	if in.Note != nil {
		if err := a.setNote(ctx, tx, in.URL, strings.TrimSpace(*in.Note)); err != nil {
			return err
		}
	}
	if in.Emphasis == nil && in.Reason == nil && in.Replies == nil && in.Translation == nil {
		return nil
	}
	var an Annotation
	var replies string
	var translation sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT emphasis, reason, replies, translation FROM annotations WHERE item_url = ?`, in.URL).
		Scan(&an.Emphasis, &an.Reason, &replies, &translation)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	json.Unmarshal([]byte(replies), &an.Replies)
	if in.Emphasis != nil {
		switch *in.Emphasis {
		case "", emphasisHighlight, emphasisFold:
			an.Emphasis = *in.Emphasis
		default:
			return invalid("emphasis must be highlight, fold or empty")
		}
	}
	if in.Reason != nil {
		an.Reason = clip(strings.TrimSpace(*in.Reason), 300)
	}
	if in.Replies != nil {
		if len(*in.Replies) > maxTopReplies {
			return invalid("at most %d replies can be shown under an item", maxTopReplies)
		}
		for _, id := range *in.Replies {
			if !a.itemExists(ctx, tx, id) {
				return invalid("no post %q; load it with post_get first", id)
			}
		}
		an.Replies = in.Replies
	}
	if in.Translation != nil {
		if translation, err = a.cleanTranslation(in.URL, *in.Translation, languages); err != nil {
			return err
		}
	}
	if an.empty() && !translation.Valid {
		_, err := tx.ExecContext(ctx, `DELETE FROM annotations WHERE item_url = ?`, in.URL)
		return err
	}
	if !a.itemExists(ctx, tx, in.URL) {
		return invalid("no item %q on the timeline", in.URL)
	}
	chosen, _ := json.Marshal(an.Replies)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO annotations (item_url, emphasis, reason, replies, translation, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (item_url) DO UPDATE SET emphasis = excluded.emphasis, reason = excluded.reason,
			replies = excluded.replies, translation = excluded.translation, updated_at = excluded.updated_at`,
		in.URL, an.Emphasis, an.Reason, string(chosen), translation, a.nowMs())
	return err
}

func (a *App) cleanTranslation(itemURL string, in TranslationInput, languages ReadLanguages) (sql.NullString, error) {
	none := sql.NullString{}
	t := storedTranslation{To: languages.Languages[0], From: strings.TrimSpace(in.From), Title: oneLine(in.Title), Content: strings.TrimSpace(in.Content)}
	if t.Title == "" && t.Content == "" {
		return none, nil
	}
	if !languages.Confirmed {
		return none, invalid("the owner has not said which languages they read: ask them, then save the answer with languages_set")
	}
	if _, own := a.localItemID(itemURL); own {
		return none, invalid("%s is the owner's own post", itemURL)
	}
	if !languageTag.MatchString(t.From) {
		return none, invalid("a translation needs the language of the post in 'from', as a tag such as ja or pt-BR")
	}
	if reads(languages.Languages, t.From) {
		return none, invalid("the owner reads %s, so %s needs no translation", t.From, itemURL)
	}
	if len(t.Title) > 1000 || len(t.Content) > 200_000 {
		return none, invalid("the translation is too long")
	}
	encoded, err := json.Marshal(t)
	return sql.NullString{String: string(encoded), Valid: true}, err
}

func (a *App) setNote(ctx context.Context, tx *sql.Tx, itemURL, note string) error {
	if note == "" {
		_, err := tx.ExecContext(ctx, `DELETE FROM post_notes WHERE item_url = ?`, itemURL)
		return err
	}
	if utf8.RuneCountInString(note) > maxNote {
		return invalid("a note must be at most %d characters", maxNote)
	}
	if !a.itemExists(ctx, tx, itemURL) {
		return invalid("no post %q; load it with post_get first", itemURL)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO post_notes (item_url, note, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (item_url) DO UPDATE SET note = excluded.note, updated_at = excluded.updated_at`, itemURL, note, a.nowMs())
	return err
}

// dropTranslation is for when the text of an item is not what was translated any more.
func dropTranslation(ctx context.Context, tx *sql.Tx, itemURL string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE annotations SET translation = NULL WHERE item_url = ?`, itemURL); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM annotations WHERE item_url = ? AND emphasis = '' AND reason = '' AND replies = 'null'`, itemURL)
	return err
}

func (a *App) itemExists(ctx context.Context, tx *sql.Tx, id string) bool {
	var one int
	if localID, ok := a.localItemID(id); ok {
		return tx.QueryRowContext(ctx, `SELECT 1 FROM items WHERE id = ? AND deleted_at IS NULL`, localID).Scan(&one) == nil
	}
	return tx.QueryRowContext(ctx, `SELECT 1 FROM remote_items WHERE url = ? AND deleted = 0`, id).Scan(&one) == nil
}

// A stack gathers timeline items under a heading the agent writes. Every use
// (one person posting many times about one thing, several people posting the
// same news, a post too involved to take in at a glance) has the same shape:
// the first item is shown, the others fold away under it, and the summary
// is there only when it says something the items do not.
type Stack struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Summary   string        `json:"summary,omitempty"`
	Posts     []*ListedPost `json:"posts" jsonschema:"the posts, in the order the agent gave; the first is the one shown"`
	CreatedAt string        `json:"created_at"`

	// newest is the id of the most recent item, which decides where the stack sits.
	newest string
}

type StackInput struct {
	ID      string   `json:"id,omitempty" jsonschema:"id of an existing stack to replace; leave out to create one"`
	Title   string   `json:"title" jsonschema:"a short heading saying what the posts are about"`
	Summary string   `json:"summary,omitempty" jsonschema:"only when it tells the owner something the posts do not show at a glance: what many repetitive posts amount to, or the gist of one post too involved to skim. Keep it short; the owner prefers reading people's own words."`
	Items   []string `json:"items" jsonschema:"URLs of the posts, the one to show first. The others fold away under it. A post belongs to one stack at a time."`
}

func (a *App) SaveStack(ctx context.Context, in StackInput) (*Stack, error) {
	title, summary := strings.TrimSpace(in.Title), strings.TrimSpace(in.Summary)
	if title == "" {
		return nil, invalid("the stack needs a title")
	}
	if len(title) > 150 {
		return nil, invalid("the title must be at most 150 characters")
	}
	if len(summary) > 1200 {
		return nil, invalid("the summary must be at most 1200 characters; a stack is not the place for a long text")
	}
	seen := map[string]bool{}
	var items []string
	for _, id := range in.Items {
		if !seen[id] {
			seen[id] = true
			items = append(items, id)
		}
	}
	if len(items) == 0 {
		return nil, invalid("a stack needs at least one item")
	}
	if len(items) == 1 && summary == "" {
		return nil, invalid("a stack with a single item needs a summary; otherwise annotate the item instead")
	}
	if len(items) > 100 {
		return nil, invalid("a stack merges at most 100 items")
	}

	id := in.ID
	now := a.nowMs()
	err := a.tx(ctx, func(tx *sql.Tx) error {
		for _, item := range items {
			if !a.itemExists(ctx, tx, item) {
				return invalid("no item %q on the timeline", item)
			}
		}
		if id == "" {
			id = NewID(10)
			if _, err := tx.ExecContext(ctx, `INSERT INTO stacks (id, title, summary, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
				id, title, summary, now, now); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, `UPDATE stacks SET title = ?, summary = ?, updated_at = ? WHERE id = ?`,
				title, summary, now, id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNotFound
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM stack_items WHERE stack_id = ?`, id); err != nil {
				return err
			}
		}
		for i, item := range items {
			if _, err := tx.ExecContext(ctx, `DELETE FROM stack_items WHERE item_url = ?`, item); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO stack_items (stack_id, item_url, position) VALUES (?, ?, ?)`, id, item, i); err != nil {
				return err
			}
		}
		// Stacks emptied by the move above have nothing left to show.
		_, err := tx.ExecContext(ctx, `DELETE FROM stacks WHERE id NOT IN (SELECT stack_id FROM stack_items)`)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.stack(ctx, id)
}

func (a *App) stack(ctx context.Context, id string) (*Stack, error) {
	c := &Stack{ID: id}
	var created int64
	err := a.db.QueryRowContext(ctx, `SELECT title, summary, created_at FROM stacks WHERE id = ?`, id).
		Scan(&c.Title, &c.Summary, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt = wire.FormatTime(created)
	var ids []string
	err = a.each(ctx, `SELECT item_url FROM stack_items WHERE stack_id = ? ORDER BY position`, []any{id}, func(s scanner) error {
		var item string
		if err := s.Scan(&item); err != nil {
			return err
		}
		ids = append(ids, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	posts, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	found := []*Post{}
	for _, item := range ids {
		if p := posts[item]; p != nil && !p.Deleted {
			found = append(found, p)
		}
	}
	c.Posts = listed(found)
	for _, p := range c.Posts {
		if c.newest == "" || p.publishedMs >= posts[c.newest].publishedMs {
			c.newest = p.URL
		}
	}
	return c, a.attachParents(ctx, c.Posts)
}

func (a *App) DeleteStack(ctx context.Context, id string) error {
	res, err := a.db.ExecContext(ctx, `DELETE FROM stacks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (a *App) Stacks(ctx context.Context) ([]*Stack, error) {
	var ids []string
	err := a.each(ctx, `SELECT id FROM stacks ORDER BY created_at DESC LIMIT 100`, nil, func(s scanner) error {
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
	stacks := make([]*Stack, 0, len(ids))
	for _, id := range ids {
		c, err := a.stack(ctx, id)
		if err != nil {
			return nil, err
		}
		stacks = append(stacks, c)
	}
	return stacks, nil
}

func (a *App) ClearCuration(ctx context.Context) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, stmt := range []string{`DELETE FROM stacks`, `DELETE FROM stack_items`, `DELETE FROM annotations`,
			`DELETE FROM settings WHERE key = 'topics'`} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	})
}

// Topics are what people have been talking about lately, shown beside the
// timeline. They stay until the agent replaces them.
type Topics struct {
	Topics    []Topic `json:"topics"`
	UpdatedAt string  `json:"updated_at,omitempty"`
}

type Topic struct {
	Summary string  `json:"summary"`
	Posts   []*Post `json:"posts"`
}

type TopicInput struct {
	Summary string   `json:"summary" jsonschema:"one sentence saying what people are discussing"`
	Items   []string `json:"items" jsonschema:"URLs of 1 to 5 posts that show the discussion best"`
}

type storedTopics struct {
	Topics    []TopicInput `json:"topics"`
	UpdatedAt int64        `json:"updated_at"`
}

func (a *App) SetTopics(ctx context.Context, topics []TopicInput) (*Topics, error) {
	if len(topics) > 2 {
		return nil, invalid("at most 2 topics")
	}
	stored := storedTopics{UpdatedAt: a.nowMs()}
	for _, t := range topics {
		t.Summary = strings.TrimSpace(t.Summary)
		if t.Summary == "" || len(t.Summary) > 400 {
			return nil, invalid("a topic's summary is one sentence, at most 400 characters")
		}
		if len(t.Items) == 0 || len(t.Items) > 5 {
			return nil, invalid("a topic has 1 to 5 items")
		}
		posts, err := a.postsByID(ctx, t.Items)
		if err != nil {
			return nil, err
		}
		for _, id := range t.Items {
			if posts[id] == nil || posts[id].Deleted {
				return nil, invalid("no item %q on the timeline", id)
			}
		}
		stored.Topics = append(stored.Topics, t)
	}
	encoded, _ := json.Marshal(stored)
	if err := a.setSetting(ctx, "topics", string(encoded)); err != nil {
		return nil, err
	}
	return a.Topics(ctx)
}

func (a *App) Topics(ctx context.Context) (*Topics, error) {
	var stored storedTopics
	json.Unmarshal([]byte(a.setting(ctx, "topics")), &stored)
	out := &Topics{Topics: []Topic{}, UpdatedAt: wire.FormatTime(stored.UpdatedAt)}
	for _, t := range stored.Topics {
		posts, err := a.postsByID(ctx, t.Items)
		if err != nil {
			return nil, err
		}
		topic := Topic{Summary: t.Summary}
		for _, id := range t.Items {
			if p := posts[id]; p != nil && !p.Deleted {
				topic.Posts = append(topic.Posts, p)
			}
		}
		if len(topic.Posts) > 0 {
			out.Topics = append(out.Topics, topic)
		}
	}
	return out, nil
}

// Feedback is what the owner tells their agent about a post. It is kept until
// an agent has taken it in.
type Feedback struct {
	ID        int64  `json:"id"`
	Note      string `json:"note" jsonschema:"more-like-this or less-like-this, and whatever else the owner says in their own words"`
	Post      *Post  `json:"post,omitempty" jsonschema:"the post it is about"`
	CreatedAt string `json:"created_at"`
}

// SetFeedback records what the owner says about an item, in place of what they
// said before; empty takes that back. A change gets a new id, so that an agent
// that is done with what it had read does not take the new one for handled.
func (a *App) SetFeedback(ctx context.Context, itemURL, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		_, err := a.db.ExecContext(ctx, `DELETE FROM feedback WHERE item_url = ?`, itemURL)
		return err
	}
	if utf8.RuneCountInString(note) > maxNote {
		return invalid("a note must be at most %d characters", maxNote)
	}
	if posts, err := a.postsByID(ctx, []string{itemURL}); err != nil {
		return err
	} else if posts[itemURL] == nil {
		// Shown without a copy being kept, such as in Discover.
		a.fetchItems(ctx, []string{itemURL}, true)
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if !a.itemExists(ctx, tx, itemURL) {
			return ErrNotFound
		}
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO feedback (item_url, note, created_at) VALUES (?, ?, ?)`, itemURL, note, a.nowMs())
		return err
	})
}

func (a *App) feedback(ctx context.Context) ([]Feedback, error) {
	list := []Feedback{}
	var ids []string
	err := a.each(ctx, `SELECT id, item_url, note, created_at FROM feedback ORDER BY id DESC LIMIT 200`, nil, func(s scanner) error {
		var f Feedback
		var item string
		var created int64
		if err := s.Scan(&f.ID, &item, &f.Note, &created); err != nil {
			return err
		}
		f.CreatedAt = wire.FormatTime(created)
		list = append(list, f)
		ids = append(ids, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	posts, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Post = posts[ids[i]]
	}
	return list, nil
}

const memoryKey = "agent_memory"

// Memory is what agents keep about the owner. It is here, and not with one of
// them, so that the owner can change agents.
type Memory struct {
	Text      string `json:"text"`
	Version   int    `json:"version" jsonschema:"goes up with every change"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type storedMemory struct {
	Text      string `json:"text"`
	Version   int    `json:"version"`
	UpdatedAt int64  `json:"updated_at"`
}

func (a *App) Memory(ctx context.Context) Memory {
	var stored storedMemory
	json.Unmarshal([]byte(a.setting(ctx, memoryKey)), &stored)
	return stored.view()
}

func (m storedMemory) view() Memory {
	return Memory{Text: m.Text, Version: m.Version, UpdatedAt: wire.FormatTime(m.UpdatedAt)}
}

// SetMemory replaces the memory, unless it has changed since the version the
// new text was written from: two agents must not undo each other's work.
func (a *App) SetMemory(ctx context.Context, text string, version int) (*Memory, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 20_000 {
		return nil, invalid("the memory must be at most 20000 characters")
	}
	var out Memory
	err := a.tx(ctx, func(tx *sql.Tx) error {
		var stored storedMemory
		var raw string
		if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, memoryKey).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		json.Unmarshal([]byte(raw), &stored)
		if stored.Version != version {
			return &Error{Status: http.StatusConflict, Message: fmt.Sprintf(
				"the memory is at version %d by now: read it again with check_in and work your change into that", stored.Version)}
		}
		stored = storedMemory{Text: text, Version: version + 1, UpdatedAt: a.nowMs()}
		encoded, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		out = stored.view()
		_, err = tx.ExecContext(ctx, `
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, memoryKey, string(encoded))
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
