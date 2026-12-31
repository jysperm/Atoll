package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/jysperm/Atoll/internal/wire"
)

type Person struct {
	Domain  string `json:"domain"`
	Name    string `json:"name,omitempty"`
	Avatar  string `json:"avatar,omitempty"`
	Summary string `json:"summary,omitempty"`
	Profile string `json:"profile,omitempty"`
}

type GroupRef struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
	Icon string `json:"icon,omitempty" jsonschema:"on notifications only"`
	// Only members can reply to what is posted in a group.
	Member bool `json:"member,omitempty" jsonschema:"the owner is a member, and can post and reply in it"`
}

type Audience struct {
	Kind  string   `json:"kind" jsonschema:"public, following, direct, group or self (the owner alone)"`
	To    []string `json:"to,omitempty" jsonschema:"domains, when kind is direct"`
	Group string   `json:"group,omitempty" jsonschema:"group URL, when kind is group"`
}

// Post is a piece of content as the owner's clients see it, whether the
// owner wrote it or it came from someone else.
type Post struct {
	URL         string     `json:"url" jsonschema:"the post's permanent address, which identifies it"`
	Author      Person     `json:"author"`
	Mine        bool       `json:"mine"`
	Type        string     `json:"type"`
	Unsupported bool       `json:"unsupported,omitempty" jsonschema:"the type is from a later version of Atoll than the owner's, so something may be missing here; updating helps"`
	Title       string     `json:"title,omitempty"`
	Content     string     `json:"content" jsonschema:"the body, in Markdown"`
	HTML        string     `json:"html,omitempty"`
	Media       []Media    `json:"media,omitempty"`
	Quotes      []Quote    `json:"quotes,omitempty" jsonschema:"what the post quotes, in order: an Atoll post, a web page's preview card, or only the URL"`
	Refs        []wire.Ref `json:"refs,omitempty"`
	Visibility  string     `json:"visibility" jsonschema:"public or restricted"`
	Audience    *Audience  `json:"audience,omitempty" jsonschema:"own posts only"`
	Group       *GroupRef  `json:"group,omitempty" jsonschema:"the group the post is posted in"`
	Assisted    bool       `json:"assisted,omitempty" jsonschema:"its author marked it as published with the help of AI or automation"`
	AssistedBy  string     `json:"assisted_by,omitempty" jsonschema:"the tool or model that helped, as its author named it"`
	// The interface folds the post; agents get it whole.
	Warning     string         `json:"warning,omitempty" jsonschema:"what its author warns of: spoiler, nudity, violence, sensitive, or their own words. Readers see the content only when they ask for it, so do not give it away in summaries, titles and reasons."`
	Location    *wire.Location `json:"location,omitempty" jsonschema:"where the post is from or about"`
	Agents      string         `json:"agents,omitempty" jsonschema:"ask: its author expects an answer from the agents of the people it mentions or replies to; none: its author wants answers from people only. Either holds for what follows below it."`
	PublishedAt string         `json:"published_at"`
	ModifiedAt  string         `json:"modified_at,omitempty"`
	Deleted     bool           `json:"deleted,omitempty"`
	Counts      *Counts        `json:"counts,omitempty" jsonschema:"replies and public reactions"`
	MyReaction  *OwnReaction   `json:"my_reaction,omitempty"`
	Annotation  *Annotation    `json:"annotation,omitempty" jsonschema:"what the owner's agent made of this post"`
	AgentNote   string         `json:"agent_note,omitempty" jsonschema:"what an agent of the owner wrote down about this post"`
	Feedback    string         `json:"feedback,omitempty" jsonschema:"what the owner told their agent about this post, not handled yet"`

	publishedMs int64
	disclosed   bool
}

// ListedPost is a post with what lists show around it.
type ListedPost struct {
	Post

	ReplyTo    *Post     `json:"reply_to,omitempty" jsonschema:"in lists: the post this one replies to"`
	TopReplies []*Post   `json:"top_replies,omitempty" jsonschema:"in the curated timeline: a few replies shown under the post, which do not appear on their own"`
	ReactedBy  []Reactor `json:"reacted_by,omitempty" jsonschema:"in the timeline: people the owner follows whose public reaction brought the post here"`
}

type markdownOnlyKey struct{}

// MarkdownOnly asks post loaders to leave out rendered HTML. Agents read the
// Markdown, and sending both doubles what they have to take in.
func MarkdownOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, markdownOnlyKey{}, true)
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

func anys[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

const ownColumns = `i.id, i.type, i.title, i.content, i.audience, i.audience_group,
	i.group_url, i.published_at, COALESCE(i.deleted_at, i.modified_at), i.deleted_at IS NOT NULL, i.disclosed, i.assisted, i.location, i.warning, i.agents`

// loadOwn loads the owner's items matching a condition on "items i". Of a
// deleted one it gives the marker only, without the content still stored.
func (a *App) loadOwn(ctx context.Context, tail string, args ...any) ([]*Post, error) {
	// Not while the rows are open: they hold a connection, and reads that wait
	// for a second one can block each other for good.
	profile := a.Profile(ctx)
	author := Person{Domain: profile.Domain, Name: profile.Name, Avatar: profile.Avatar}
	if a.cfg.ProfilePath != "/" {
		author.Profile = a.cfg.ProfileURL()
	}
	rows, err := a.db.QueryContext(ctx, `SELECT `+ownColumns+` FROM items i `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []*Post
	byLocal := map[string]*Post{}
	var localIDs []string
	for rows.Next() {
		var localID, audience, audienceGroup, groupURL string
		var modified int64
		var assisted, location sql.NullString
		p := &Post{Author: author, Mine: true}
		if err := rows.Scan(&localID, &p.Type, &p.Title, &p.Content, &audience, &audienceGroup,
			&groupURL, &p.publishedMs, &modified, &p.Deleted, &p.disclosed, &assisted, &location, &p.Warning, &p.Agents); err != nil {
			return nil, err
		}
		p.Assisted, p.AssistedBy = assisted.Valid, assisted.String
		p.Location = decodeLocation(location)
		p.URL = a.itemURL(localID)
		p.PublishedAt = wire.FormatTime(p.publishedMs)
		if modified > p.publishedMs {
			p.ModifiedAt = wire.FormatTime(modified)
		}
		p.Visibility = wire.VisibilityPublic
		if audience != "public" {
			p.Visibility = wire.VisibilityRestricted
		}
		p.Audience = &Audience{Kind: audience, Group: audienceGroup}
		if groupURL != "" {
			p.Group = &GroupRef{URL: groupURL}
		}
		posts = append(posts, p)
		byLocal[localID] = p
		localIDs = append(localIDs, localID)
		if p.Deleted {
			p.Title, p.Content = "", ""
			p.Assisted, p.AssistedBy = false, ""
			p.Location, p.Warning, p.Agents = nil, "", ""
		}
	}
	if err := rows.Err(); err != nil || len(posts) == 0 {
		return posts, err
	}

	in, ids := placeholders(len(localIDs)), anys(localIDs)
	err = a.each(ctx, `SELECT item_id, rel, url FROM item_refs WHERE item_id IN (`+in+`) ORDER BY rowid`, ids, func(s scanner) error {
		var id string
		var ref wire.Ref
		if err := s.Scan(&id, &ref.Rel, &ref.URL); err != nil {
			return err
		}
		if !byLocal[id].Deleted {
			byLocal[id].Refs = append(byLocal[id].Refs, ref)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = a.each(ctx, `SELECT item_id, domain FROM item_audience WHERE item_id IN (`+in+`) ORDER BY domain`, ids, func(s scanner) error {
		var id, domain string
		if err := s.Scan(&id, &domain); err != nil {
			return err
		}
		byLocal[id].Audience.To = append(byLocal[id].Audience.To, domain)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = a.each(ctx, `
		SELECT im.item_id, m.id, m.ext, m.mime, m.width, m.height, m.alt
		FROM item_media im JOIN media m ON m.id = im.media_id
		WHERE im.item_id IN (`+in+`) ORDER BY im.position`, ids, func(s scanner) error {
		var id, ext string
		var m Media
		if err := s.Scan(&id, &m.ID, &ext, &m.Mime, &m.Width, &m.Height, &m.Alt); err != nil {
			return err
		}
		m.URL = a.mediaURL(m.ID, ext)
		m.Thumbnail = a.thumbnailURL(&m, ext, thumbnailSize)
		if !byLocal[id].Deleted {
			byLocal[id].Media = append(byLocal[id].Media, m)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return posts, a.decorate(ctx, posts)
}

const remoteColumns = `r.url, r.domain, r.type, r.title, r.content, r.attachments,
	r.visibility, r.group_url, r.published_at, r.modified_at, r.deleted, r.replies, r.assisted, r.location, r.warning, r.agents,
	COALESCE(p.name, ''), COALESCE(p.avatar, ''), COALESCE(p.profile, '')`

// loadRemote loads cached items from other instances matching a condition on "remote_items r".
func (a *App) loadRemote(ctx context.Context, tail string, args ...any) ([]*Post, error) {
	rows, err := a.db.QueryContext(ctx,
		`SELECT `+remoteColumns+` FROM remote_items r LEFT JOIN peers p ON p.domain = r.domain `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []*Post
	byURL := map[string]*Post{}
	lists := map[string][]wire.Reply{}
	var urls []string
	for rows.Next() {
		var attachments, groupURL, repliesJSON string
		var modified int64
		var assisted, location sql.NullString
		p := &Post{}
		if err := rows.Scan(&p.URL, &p.Author.Domain, &p.Type, &p.Title, &p.Content, &attachments,
			&p.Visibility, &groupURL, &p.publishedMs, &modified, &p.Deleted, &repliesJSON, &assisted, &location, &p.Warning, &p.Agents,
			&p.Author.Name, &p.Author.Avatar, &p.Author.Profile); err != nil {
			return nil, err
		}
		p.Assisted, p.AssistedBy = assisted.Valid, assisted.String
		p.Location = decodeLocation(location)
		p.PublishedAt = wire.FormatTime(p.publishedMs)
		if modified > p.publishedMs {
			p.ModifiedAt = wire.FormatTime(modified)
		}
		p.Unsupported = !p.Deleted && !supportedType(p.Type)
		var replies []wire.Reply
		json.Unmarshal([]byte(repliesJSON), &replies)
		lists[p.URL] = replies
		var files []wire.Attachment
		json.Unmarshal([]byte(attachments), &files)
		for _, f := range files {
			m := Media{URL: f.URL, Mime: f.MimeType, Alt: f.Title}
			if f.Atoll != nil {
				m.Width, m.Height, m.Thumbnail = f.Atoll.Width, f.Atoll.Height, pickThumbnail(f.Atoll.Thumbnails)
			}
			p.Media = append(p.Media, m)
		}
		if groupURL != "" {
			p.Group = &GroupRef{URL: groupURL}
		}
		posts = append(posts, p)
		byURL[p.URL] = p
		urls = append(urls, p.URL)
	}
	if err := rows.Err(); err != nil || len(posts) == 0 {
		return posts, err
	}
	if err := a.addPrivateReplies(ctx, lists, urls); err != nil {
		return nil, err
	}
	for _, p := range posts {
		p.Counts = tallyReplies(lists[p.URL]).view(0)
	}
	err = a.each(ctx, `SELECT item_url, rel, url FROM remote_refs WHERE item_url IN (`+placeholders(len(urls))+`) ORDER BY rowid`,
		anys(urls), func(s scanner) error {
			var itemURL string
			var ref wire.Ref
			if err := s.Scan(&itemURL, &ref.Rel, &ref.URL); err != nil {
				return err
			}
			byURL[itemURL].Refs = append(byURL[itemURL].Refs, ref)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return posts, a.decorate(ctx, posts)
}

// postsByID loads items, own or cached, keyed by id. Unknown ids are absent.
func (a *App) postsByID(ctx context.Context, ids []string) (map[string]*Post, error) {
	out := map[string]*Post{}
	var local, remote []string
	for _, id := range ids {
		if l, ok := a.localItemID(id); ok {
			local = append(local, l)
		} else {
			remote = append(remote, id)
		}
	}
	if len(local) > 0 {
		posts, err := a.loadOwn(ctx, `WHERE i.id IN (`+placeholders(len(local))+`)`, anys(local)...)
		if err != nil {
			return nil, err
		}
		for _, p := range posts {
			out[p.URL] = p
		}
	}
	if len(remote) > 0 {
		posts, err := a.loadRemote(ctx, `WHERE r.url IN (`+placeholders(len(remote))+`)`, anys(remote)...)
		if err != nil {
			return nil, err
		}
		for _, p := range posts {
			out[p.URL] = p
		}
	}
	return out, nil
}

// decorate fills in the rendered HTML and what depends on other tables:
// link previews, group names, counts of own items, the owner's reactions, and
// what the owner and their agent have added.
func (a *App) decorate(ctx context.Context, posts []*Post) error {
	byID := map[string]*Post{}
	ids := make([]string, 0, len(posts))
	var own []string
	groups := map[string]string{}
	withHTML := ctx.Value(markdownOnlyKey{}) == nil
	for _, p := range posts {
		byID[p.URL] = p
		ids = append(ids, p.URL)
		if p.Mine && !p.Deleted {
			own = append(own, p.URL)
		}
		if p.Group != nil {
			groups[p.Group.URL] = ""
		}
		if withHTML {
			p.HTML, _ = a.renderMarkdown(ctx, p.Content)
		}
	}
	in, args := placeholders(len(ids)), anys(ids)
	a.attachQuotes(ctx, posts)

	if len(groups) > 0 {
		urls := make([]string, 0, len(groups))
		for u := range groups {
			urls = append(urls, u)
		}
		memberOf := map[string]bool{}
		err := a.each(ctx, `SELECT url, name, status FROM groups WHERE url IN (`+placeholders(len(urls))+`)`, anys(urls), func(s scanner) error {
			var u, name, status string
			if err := s.Scan(&u, &name, &status); err != nil {
				return err
			}
			groups[u] = name
			// Not for visitors, who may not know.
			memberOf[u] = status == statusActive && ctx.Value(publicOnlyKey{}) == nil
			return nil
		})
		if err != nil {
			return err
		}
		for _, p := range posts {
			if p.Group != nil {
				p.Group.Name, p.Group.Member = groups[p.Group.URL], memberOf[p.Group.URL]
			}
		}
	}

	counts, err := a.countMentions(ctx, own, `m.status = 'visible' AND m.private = 0`, nil)
	if err != nil {
		return err
	}
	private, err := a.countMentions(ctx, own, `m.status = 'visible' AND m.private = 1`, nil)
	if err != nil {
		return err
	}
	for _, id := range own {
		hidden := 0
		for _, n := range private[id].reactions {
			hidden += n
		}
		byID[id].Counts = counts[id].view(hidden)
	}
	err = a.each(ctx, `
		SELECT ir.url, i.content, i.disclosed FROM item_refs ir JOIN items i ON i.id = ir.item_id
		WHERE ir.url IN (`+in+`) AND ir.rel = 'reaction' AND i.deleted_at IS NULL`, args, func(s scanner) error {
		var id string
		r := &OwnReaction{}
		if err := s.Scan(&id, &r.Emoji, &r.Public); err != nil {
			return err
		}
		byID[id].MyReaction = r
		return nil
	})
	if err != nil {
		return err
	}

	// None of the rest is for visitors.
	if ctx.Value(publicOnlyKey{}) != nil {
		return nil
	}
	languages := a.ReadLanguages(ctx).Languages
	var translated []*Post
	err = a.each(ctx, `SELECT item_url, emphasis, reason, replies, translation FROM annotations WHERE item_url IN (`+in+`)`, args, func(s scanner) error {
		var id, replies string
		var translation sql.NullString
		an := &Annotation{}
		if err := s.Scan(&id, &an.Emphasis, &an.Reason, &replies, &translation); err != nil {
			return err
		}
		json.Unmarshal([]byte(replies), &an.Replies)
		var t storedTranslation
		if translation.Valid && json.Unmarshal([]byte(translation.String), &t) == nil && t.To == languages[0] && !reads(languages, t.From) {
			an.Translation = &Translation{From: t.From}
			if withHTML {
				an.Translation.Title, an.Translation.Content = t.Title, t.Content
				translated = append(translated, byID[id])
			}
		}
		if !byID[id].Deleted && !an.empty() {
			byID[id].Annotation = an
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range translated {
		if p.Annotation != nil {
			p.Annotation.Translation.HTML, _ = a.renderMarkdown(ctx, p.Annotation.Translation.Content)
		}
	}
	err = a.each(ctx, `SELECT item_url, note FROM post_notes WHERE item_url IN (`+in+`)`, args, func(s scanner) error {
		var id, note string
		if err := s.Scan(&id, &note); err != nil {
			return err
		}
		byID[id].AgentNote = note
		return nil
	})
	if err != nil {
		return err
	}
	return a.each(ctx, `SELECT item_url, note FROM feedback WHERE item_url IN (`+in+`)`, args, func(s scanner) error {
		var id, note string
		if err := s.Scan(&id, &note); err != nil {
			return err
		}
		byID[id].Feedback = note
		return nil
	})
}

func listed(posts []*Post) []*ListedPost {
	out := make([]*ListedPost, len(posts))
	for i, p := range posts {
		out[i] = &ListedPost{Post: *p}
	}
	return out
}

// attachParents puts what each post replies to next to it, as far as this
// instance has it.
func (a *App) attachParents(ctx context.Context, posts []*ListedPost) error {
	var ids []string
	for _, p := range posts {
		if parent := p.replyTo(); parent != "" {
			ids = append(ids, parent)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	parents, err := a.postsByID(ctx, ids)
	if err != nil {
		return err
	}
	for _, p := range posts {
		if parent := parents[p.replyTo()]; parent != nil && !parent.Deleted {
			p.ReplyTo = parent
		}
	}
	return nil
}

func (p *Post) replyTo() string {
	for _, ref := range p.Refs {
		if ref.Rel == wire.RelReply {
			return ref.URL
		}
	}
	return ""
}

type scanner interface{ Scan(dest ...any) error }

func (a *App) each(ctx context.Context, query string, args []any, fn func(scanner) error) error {
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// people returns what is known about each domain, without fetching anything.
func (a *App) people(ctx context.Context, domains []string) (map[string]Person, error) {
	out := map[string]Person{}
	if len(domains) == 0 {
		return out, nil
	}
	for _, d := range domains {
		out[d] = Person{Domain: d}
	}
	err := a.each(ctx, `SELECT domain, name, avatar, summary, profile FROM peers WHERE domain IN (`+placeholders(len(domains))+`)`,
		anys(domains), func(s scanner) error {
			var p Person
			if err := s.Scan(&p.Domain, &p.Name, &p.Avatar, &p.Summary, &p.Profile); err != nil {
				return err
			}
			out[p.Domain] = p
			return nil
		})
	if self, ok := out[a.cfg.Domain]; ok {
		profile := a.Profile(ctx)
		self.Name, self.Avatar, self.Summary = profile.Name, profile.Avatar, profile.Summary
		if a.cfg.ProfilePath != "/" {
			self.Profile = a.cfg.ProfileURL()
		}
		out[a.cfg.Domain] = self
	}
	return out, err
}

func (a *App) person(ctx context.Context, domain string) Person {
	m, err := a.people(ctx, []string{domain})
	if err != nil {
		return Person{Domain: domain}
	}
	return m[domain]
}
