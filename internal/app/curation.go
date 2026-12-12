package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// The curation layer is written by the owner's agent and read by every
// client. It never changes the content itself, only how the timeline shows it.

const (
	emphasisHighlight = "highlight"
	emphasisFold      = "fold"

	cardStack      = "stack"
	cardDuplicates = "duplicates"
	cardDigest     = "digest"
)

type Annotation struct {
	Emphasis string   `json:"emphasis,omitempty" jsonschema:"highlight, fold, or empty"`
	Tags     []string `json:"tags,omitempty"`
	Reason   string   `json:"reason,omitempty"`
}

type AnnotationInput struct {
	ID       string    `json:"id" jsonschema:"id of the timeline item"`
	Emphasis *string   `json:"emphasis,omitempty" jsonschema:"highlight to make the item stand out, fold to collapse it to one line, or an empty string for neither"`
	Tags     *[]string `json:"tags,omitempty" jsonschema:"a few short topic labels shown on the item"`
	Reason   *string   `json:"reason,omitempty" jsonschema:"one short sentence, shown to the owner, saying why the item is highlighted or folded"`
}

// Annotate sets what the agent says about individual timeline items. Fields
// left out keep their value; an item left with nothing set loses its annotation.
func (a *App) Annotate(ctx context.Context, items []AnnotationInput) error {
	if len(items) > 500 {
		return invalid("at most 500 items per call")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, in := range items {
			var an Annotation
			var tags string
			err := tx.QueryRowContext(ctx, `SELECT emphasis, tags, reason FROM annotations WHERE item_id = ?`, in.ID).
				Scan(&an.Emphasis, &tags, &an.Reason)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			json.Unmarshal([]byte(tags), &an.Tags)
			if in.Emphasis != nil {
				switch *in.Emphasis {
				case "", emphasisHighlight, emphasisFold:
					an.Emphasis = *in.Emphasis
				default:
					return invalid("emphasis must be highlight, fold or empty")
				}
			}
			if in.Tags != nil {
				an.Tags = nil
				for _, t := range *in.Tags {
					if t = strings.TrimSpace(t); t != "" && len(an.Tags) < 5 {
						an.Tags = append(an.Tags, clip(t, 40))
					}
				}
			}
			if in.Reason != nil {
				an.Reason = clip(strings.TrimSpace(*in.Reason), 300)
			}
			if an.Emphasis == "" && len(an.Tags) == 0 && an.Reason == "" {
				if _, err := tx.ExecContext(ctx, `DELETE FROM annotations WHERE item_id = ?`, in.ID); err != nil {
					return err
				}
				continue
			}
			if !a.itemExists(ctx, tx, in.ID) {
				return invalid("no item %q on the timeline", in.ID)
			}
			encoded, _ := json.Marshal(an.Tags)
			if an.Tags == nil {
				encoded = []byte("[]")
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO annotations (item_id, emphasis, tags, reason, updated_at) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (item_id) DO UPDATE SET emphasis = excluded.emphasis, tags = excluded.tags,
					reason = excluded.reason, updated_at = excluded.updated_at`,
				in.ID, an.Emphasis, string(encoded), an.Reason, a.nowMs())
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) itemExists(ctx context.Context, tx *sql.Tx, id string) bool {
	var one int
	if localID, ok := a.localItemID(id); ok {
		return tx.QueryRowContext(ctx, `SELECT 1 FROM items WHERE id = ? AND deleted_at IS NULL`, localID).Scan(&one) == nil
	}
	return tx.QueryRowContext(ctx, `SELECT 1 FROM remote_items WHERE id = ? AND deleted = 0`, id).Scan(&one) == nil
}

type Card struct {
	ID        string  `json:"id"`
	Style     string  `json:"style" jsonschema:"stack, duplicates or digest"`
	Title     string  `json:"title,omitempty"`
	Summary   string  `json:"summary,omitempty"`
	Posts     []*Post `json:"posts" jsonschema:"the merged items, oldest first"`
	CreatedAt string  `json:"created_at"`

	// newest is the id of the most recent item, which decides where the card sits.
	newest string
}

type CardInput struct {
	ID      string   `json:"id,omitempty" jsonschema:"id of an existing card to replace; leave out to create one"`
	Style   string   `json:"style,omitempty" jsonschema:"stack (default): related items listed under a title, each still shown in full. duplicates: the same news from several people; the first item is shown and the rest collapse to 'also posted by'. digest: the summary is what the owner reads and the items become sources underneath; use only when many items say what a few sentences can."`
	Title   string   `json:"title,omitempty" jsonschema:"a short heading saying what the items have in common"`
	Summary string   `json:"summary,omitempty" jsonschema:"required for digest, optional otherwise. Keep it to what the items share; the owner prefers reading people's own words."`
	Items   []string `json:"items" jsonschema:"ids of the timeline items to merge. An item belongs to one card at a time."`
}

func (a *App) SaveCard(ctx context.Context, in CardInput) (*Card, error) {
	style := in.Style
	if style == "" {
		style = cardStack
	}
	if style != cardStack && style != cardDuplicates && style != cardDigest {
		return nil, invalid("style must be stack, duplicates or digest")
	}
	title, summary := strings.TrimSpace(in.Title), strings.TrimSpace(in.Summary)
	if len(title) > 150 {
		return nil, invalid("the title must be at most 150 characters")
	}
	if len(summary) > 1200 {
		return nil, invalid("the summary must be at most 1200 characters; a card is not the place for a long text")
	}
	if style == cardDigest && summary == "" {
		return nil, invalid("a digest card needs a summary")
	}
	if style != cardDuplicates && title == "" {
		return nil, invalid("the card needs a title")
	}
	seen := map[string]bool{}
	var items []string
	for _, id := range in.Items {
		if !seen[id] {
			seen[id] = true
			items = append(items, id)
		}
	}
	if len(items) < 2 {
		return nil, invalid("a card merges at least two items")
	}
	if len(items) > 100 {
		return nil, invalid("a card merges at most 100 items")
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
			if _, err := tx.ExecContext(ctx, `INSERT INTO cards (id, style, title, summary, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
				id, style, title, summary, now, now); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, `UPDATE cards SET style = ?, title = ?, summary = ?, updated_at = ? WHERE id = ?`,
				style, title, summary, now, id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNotFound
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM card_items WHERE card_id = ?`, id); err != nil {
				return err
			}
		}
		for i, item := range items {
			if _, err := tx.ExecContext(ctx, `DELETE FROM card_items WHERE item_id = ?`, item); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO card_items (card_id, item_id, position) VALUES (?, ?, ?)`, id, item, i); err != nil {
				return err
			}
		}
		// Cards emptied by the move above have nothing left to show.
		_, err := tx.ExecContext(ctx, `DELETE FROM cards WHERE id NOT IN (SELECT card_id FROM card_items)`)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.card(ctx, id)
}

func (a *App) card(ctx context.Context, id string) (*Card, error) {
	c := &Card{ID: id}
	var created int64
	err := a.db.QueryRowContext(ctx, `SELECT style, title, summary, created_at FROM cards WHERE id = ?`, id).
		Scan(&c.Style, &c.Title, &c.Summary, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt = wire.FormatTime(created)
	var ids []string
	err = a.each(ctx, `SELECT item_id FROM card_items WHERE card_id = ? ORDER BY position`, []any{id}, func(s scanner) error {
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
	c.Posts = []*Post{}
	for _, item := range ids {
		if p := posts[item]; p != nil && !p.Deleted {
			c.Posts = append(c.Posts, p)
		}
	}
	sortPosts(c.Posts)
	for _, p := range c.Posts {
		if c.newest == "" || p.publishedMs >= posts[c.newest].publishedMs {
			c.newest = p.ID
		}
	}
	return c, nil
}

func (a *App) DeleteCard(ctx context.Context, id string) error {
	res, err := a.db.ExecContext(ctx, `DELETE FROM cards WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (a *App) Cards(ctx context.Context) ([]*Card, error) {
	var ids []string
	err := a.each(ctx, `SELECT id FROM cards ORDER BY created_at DESC LIMIT 100`, nil, func(s scanner) error {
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
	cards := make([]*Card, 0, len(ids))
	for _, id := range ids {
		c, err := a.card(ctx, id)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, nil
}

func (a *App) ClearCuration(ctx context.Context) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, stmt := range []string{`DELETE FROM cards`, `DELETE FROM card_items`, `DELETE FROM annotations`} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	})
}

type Feedback struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind" jsonschema:"more or less"`
	Note      string `json:"note,omitempty"`
	Post      *Post  `json:"post,omitempty" jsonschema:"the item the owner reacted to"`
	CreatedAt string `json:"created_at"`
}

func (a *App) AddFeedback(ctx context.Context, itemID, kind, note string) error {
	if kind != "more" && kind != "less" {
		return invalid("kind must be more or less")
	}
	_, err := a.db.ExecContext(ctx, `INSERT INTO feedback (item_id, kind, note, created_at) VALUES (?, ?, ?, ?)`,
		itemID, kind, clip(strings.TrimSpace(note), 500), a.nowMs())
	return err
}

func (a *App) feedback(ctx context.Context) ([]Feedback, error) {
	var list []Feedback
	var ids []string
	err := a.each(ctx, `SELECT id, item_id, kind, note, created_at FROM feedback ORDER BY id DESC LIMIT 200`, nil, func(s scanner) error {
		var f Feedback
		var item string
		var created int64
		if err := s.Scan(&f.ID, &item, &f.Kind, &f.Note, &created); err != nil {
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
	if list == nil {
		list = []Feedback{}
	}
	return list, nil
}

func (a *App) ResolveFeedback(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := a.db.ExecContext(ctx, `DELETE FROM feedback WHERE id IN (`+placeholders(len(ids))+`)`, anys(ids)...)
	return err
}

type CurationState struct {
	Instructions  string     `json:"instructions" jsonschema:"the owner's standing instructions for their timeline, in their own words"`
	Feedback      []Feedback `json:"feedback" jsonschema:"what the owner has asked for more or less of since feedback was last resolved"`
	ReviewedUntil string     `json:"reviewed_until,omitempty" jsonschema:"content published up to this time has been looked at by an agent"`
	Unreviewed    int        `json:"unreviewed" jsonschema:"how many timeline items were published after reviewed_until"`
}

func (a *App) CurationState(ctx context.Context) (*CurationState, error) {
	fb, err := a.feedback(ctx)
	if err != nil {
		return nil, err
	}
	st := &CurationState{Instructions: a.setting(ctx, "timeline_instructions"), Feedback: fb,
		ReviewedUntil: a.setting(ctx, "reviewed_until")}
	var since int64
	if t, err := time.Parse(time.RFC3339, st.ReviewedUntil); err == nil {
		since = t.UnixMilli()
	}
	a.db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM remote_items WHERE in_timeline = 1 AND deleted = 0 AND listed = 1 AND published_at > ?)`,
		since).Scan(&st.Unreviewed)
	return st, nil
}

func (a *App) SetInstructions(ctx context.Context, text string) error {
	if len(text) > 20_000 {
		return invalid("the instructions are too long")
	}
	return a.setSetting(ctx, "timeline_instructions", strings.TrimSpace(text))
}

func (a *App) MarkReviewed(ctx context.Context, until string) error {
	t := a.now()
	if until != "" {
		parsed, err := time.Parse(time.RFC3339, until)
		if err != nil {
			return invalid("until must be an RFC 3339 time")
		}
		t = parsed
	}
	return a.setSetting(ctx, "reviewed_until", t.UTC().Format(time.RFC3339))
}
