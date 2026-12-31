package app

import (
	"context"
	"database/sql/driver"
	"strings"
	"time"

	"modernc.org/sqlite"
)

func init() {
	// SQLite's own LOWER changes ASCII letters only.
	sqlite.MustRegisterDeterministicScalarFunction("atoll_lower", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if s, ok := args[0].(string); ok {
			return strings.ToLower(s), nil
		}
		return "", nil
	})
}

type SearchQuery struct {
	Query  string `json:"query" jsonschema:"words that all have to appear, in any order; matched inside longer words too, whatever the case"`
	Scope  string `json:"scope,omitempty" jsonschema:"all (default): everything on this instance; own: only what the owner wrote"`
	From   string `json:"from,omitempty" jsonschema:"only posts by this domain"`
	Since  string `json:"since,omitempty" jsonschema:"only posts published after this RFC 3339 time"`
	Before string `json:"before,omitempty" jsonschema:"the 'next' value of the previous page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"page size, 30 by default, at most 100"`
}

const maxSearchWords = 10

// Search looks for words in every post this instance has. It reads them all:
// one person's posts are few enough, and an index by words or by three letters
// would miss most words in Chinese.
func (a *App) Search(ctx context.Context, q SearchQuery) (*PostList, error) {
	words := strings.Fields(strings.ToLower(q.Query))
	if len(words) == 0 {
		return nil, invalid("the query is empty")
	}
	if len(words) > maxSearchWords {
		return nil, invalid("at most %d words", maxSearchWords)
	}
	own, others := true, true
	switch q.Scope {
	case "", "all":
	case "own":
		others = false
	default:
		return nil, invalid("scope must be all or own")
	}
	remoteCond, remoteArgs := ``, []any{}
	if q.From != "" {
		domain, err := a.NormalizeDomain(q.From)
		if err != nil {
			return nil, err
		}
		if a.isSelf(domain) {
			others = false
		} else {
			own = false
			remoteCond, remoteArgs = ` AND r.domain = ?`, []any{domain}
		}
	}
	const withNote = ` || char(10) || COALESCE((SELECT note FROM post_notes n WHERE n.item_url = `
	var parts []string
	var args []any
	if own {
		parts = append(parts, `
			SELECT ? || i.id AS id, i.published_at AS published_at, i.title || char(10) || i.content || char(10) ||
				COALESCE((SELECT group_concat(m.alt, char(10)) FROM item_media im JOIN media m ON m.id = im.media_id WHERE im.item_id = i.id), '')
				`+withNote+`? || i.id), '') AS text
			FROM items i WHERE i.deleted_at IS NULL AND i.listed = 1`)
		args = append(args, a.itemURL(""), a.itemURL(""))
	}
	if others {
		parts = append(parts, `
			SELECT r.url AS id, r.published_at AS published_at, r.title || char(10) || r.content || char(10) ||
				COALESCE((SELECT group_concat(json_extract(value, '$.title'), char(10)) FROM json_each(r.attachments)), '')
				|| char(10) || COALESCE((SELECT COALESCE(json_extract(translation, '$.title'), '') || char(10) || COALESCE(json_extract(translation, '$.content'), '')
					FROM annotations t WHERE t.item_url = r.url), '')
				`+withNote+`r.url), '') AS text
			FROM remote_items r WHERE r.deleted = 0 AND r.listed = 1`+remoteCond)
		args = append(args, remoteArgs...)
	}
	if len(parts) == 0 {
		return &PostList{Posts: []*ListedPost{}}, nil
	}
	where := `WHERE 1 = 1`
	if q.Since != "" {
		t, err := time.Parse(time.RFC3339, q.Since)
		if err != nil {
			return nil, invalid("since must be an RFC 3339 time")
		}
		where += ` AND published_at > ?`
		args = append(args, t.UnixMilli())
	}
	if q.Before != "" {
		t, id, err := parsePageCursor(q.Before)
		if err != nil {
			return nil, err
		}
		where += ` AND (published_at, id) < (?, ?)`
		args = append(args, t, id)
	}
	for _, w := range words {
		where += ` AND instr(text, ?) > 0`
		args = append(args, w)
	}
	limit := clampLimit(q.Limit)
	var rows []timelineRow
	err := a.each(ctx, `SELECT id, published_at FROM (SELECT id, published_at, atoll_lower(text) AS text FROM (`+strings.Join(parts, ` UNION ALL `)+`)) `+
		where+` ORDER BY published_at DESC, id DESC LIMIT ?`, append(args, limit+1), func(s scanner) error {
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
	out := &PostList{Posts: []*ListedPost{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.Next = pageCursor(rows[limit-1].published, rows[limit-1].id)
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.id
	}
	posts, err := a.postsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if p := posts[id]; p != nil {
			out.Posts = append(out.Posts, &ListedPost{Post: *p})
		}
	}
	return out, a.attachParents(ctx, out.Posts)
}
