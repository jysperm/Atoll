package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jysperm/Atoll/internal/wire"
)

const (
	audiencePublic    = "public"
	audienceFollowing = "following"
	audienceDirect    = "direct"
	audienceGroup     = "group"
	// The owner alone: such an item is never served and nobody is told of it.
	audienceSelf = "self"

	typeNote    = "note"
	typeArticle = "article"
	// Defined in version 1 of the protocol and replaced by profile details.
	// Such items from earlier instances are shown as notes.
	typeStatus   = "status"
	typeReaction = "reaction"
	typeFollow   = "follow"
)

// customType starts the types that anyone may make up. Others are reserved, so
// that an unknown one always means that a later version of Atoll knows it.
const customType = "x-"

// supportedType reports whether this version knows what a type of item is, or
// that there is nothing to know.
func supportedType(typ string) bool {
	switch typ {
	case typeNote, typeArticle, typeStatus, typeReaction, typeFollow:
		return true
	}
	return strings.HasPrefix(typ, customType)
}

var typePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

type PostInput struct {
	Type          string            `json:"type,omitempty" jsonschema:"what kind of content this is: note (default) or article (long form with a title). A type of your own starts with x-, such as x-recipe, and is shown as a note."`
	Title         string            `json:"title,omitempty" jsonschema:"a title, for articles"`
	Content       string            `json:"content,omitempty" jsonschema:"the body, in Markdown. Write @domain to mention someone."`
	Audience      string            `json:"audience,omitempty" jsonschema:"who may see it: public (default), following (only people the owner follows), direct (only the domains in 'to'), group (only members of 'audience_group') or self (nobody but the owner). Ignored when 'group' is set."`
	To            []string          `json:"to,omitempty" jsonschema:"domains that may see it, when audience is direct"`
	AudienceGroup string            `json:"audience_group,omitempty" jsonschema:"URL of the group whose members may see it, when audience is group. The post still appears on the owner's own timeline, not in the group."`
	Group         string            `json:"group,omitempty" jsonschema:"URL of a group to post in. The post then appears in the group and is visible to whoever may read the group."`
	Refs          []wire.Ref        `json:"refs,omitempty" jsonschema:"what this content refers to. rel is reply (a reply to or comment on the URL), quote (shown as a card under the post; first full, others compact) or mention; url is an Atoll post or any web page."`
	Media         []string          `json:"media,omitempty" jsonschema:"ids of uploaded media to attach, in order"`
	Alts          map[string]string `json:"alts,omitempty" jsonschema:"descriptions of the attached media by id, for people who cannot see them and for discovery. Media left out keep theirs."`
	PublishedAt   string            `json:"published_at,omitempty" jsonschema:"RFC 3339 time the content was originally written, for imported history. Posts older than a day do not notify the people they refer to."`
	Assisted      bool              `json:"assisted,omitempty" jsonschema:"mark the post as published with the help of AI or automation. Readers see the mark beside the post."`
	AssistedBy    string            `json:"assisted_by,omitempty" jsonschema:"the tool or model that helped, as readers should see it, such as Claude Opus 5.5; implies assisted. Plain text, at most 64 characters."`
	Location      *wire.Location    `json:"location,omitempty" jsonschema:"where the post is from or about, shown below it. To share a particular shop or place, quote its link on a map instead."`
	Warning       string            `json:"warning,omitempty" jsonschema:"warns of what the post contains: readers see this instead of the content until they ask for it. The title stays visible. One of spoiler, nudity, violence and sensitive (without saying why), which readers see in their language, or a few words of your own, such as Ending of Dune. Plain text, at most 100 characters."`
	Agents        string            `json:"agents,omitempty" jsonschema:"ask: the owner expects an answer from the agents of the people the post mentions or replies to. none: only people are to answer, and agents stop answering by themselves. Without it the post is meant for people. Either holds for the whole conversation below the post."`
	Collections   []string          `json:"collections,omitempty" jsonschema:"URLs of the owner's collections to add it to"`
}

const (
	maxAssistedBy = 64
	maxLocation   = 100
	maxWarning    = 100
)

func encodeLocation(l *wire.Location) *string {
	if l == nil {
		return nil
	}
	encoded, _ := json.Marshal(l)
	s := string(encoded)
	return &s
}

func decodeLocation(s sql.NullString) *wire.Location {
	if !s.Valid {
		return nil
	}
	l := &wire.Location{}
	if json.Unmarshal([]byte(s.String), l) != nil {
		return nil
	}
	return l
}

type itemSpec struct {
	typ, title, content            string
	audience, audienceGroup, group string
	to                             []string
	refs                           []wire.Ref
	media                          []string
	alts                           map[string]string
	publishedAt                    int64
	listed                         bool
	disclosed                      bool
	notify                         bool
	// nil without the mark; otherwise what helped, which may be empty.
	assisted *string
	location *wire.Location
	warning  string
	agents   string
}

func (a *App) CreatePost(ctx context.Context, in PostInput) (*Post, error) {
	spec, err := a.resolveInput(ctx, in, nil)
	if err != nil {
		return nil, err
	}
	var collections []string
	for _, u := range in.Collections {
		c, err := a.ownCollection(ctx, u)
		if err != nil {
			return nil, err
		}
		collections = append(collections, c.id)
	}
	var id string
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if id, err = a.insertItem(ctx, tx, spec); err != nil {
			return err
		}
		for _, c := range collections {
			if err := addToCollection(ctx, tx, c, []string{id}); err != nil {
				return err
			}
		}
		for _, ref := range spec.refs {
			if ref.Rel == wire.RelReply {
				entry := wire.Reply{URL: a.itemURL(id), Rel: wire.RelReply, Date: wire.FormatTime(spec.publishedAt)}
				if err := a.listOwn(ctx, tx, ref.URL, entry); err != nil {
					return err
				}
				if spec.audience != audienceSelf {
					if err := settleDraft(ctx, tx, ref.URL, in.Content); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeOutbox)
	return a.OwnPost(ctx, id)
}

// resolveInput validates what the owner asked for and fills in everything
// derived from it. existing is the item being edited, if any.
func (a *App) resolveInput(ctx context.Context, in PostInput, existing *Post) (*itemSpec, error) {
	spec := &itemSpec{typ: strings.TrimSpace(in.Type), title: strings.TrimSpace(in.Title), content: strings.TrimSpace(in.Content),
		publishedAt: a.nowMs(), notify: true}
	if spec.typ == "" {
		spec.typ = typeNote
	}
	switch spec.typ {
	case typeNote, typeArticle:
	case typeReaction:
		return nil, invalid("use react to react to something")
	case typeFollow:
		return nil, invalid("use follow to follow someone")
	default:
		if !strings.HasPrefix(spec.typ, customType) || !typePattern.MatchString(spec.typ) {
			return nil, invalid("type must be note, article or a short lowercase word of your own that starts with x-")
		}
	}
	if len(spec.title) > 300 {
		return nil, invalid("the title must be at most 300 characters")
	}
	if len(spec.content) > 200_000 {
		return nil, invalid("the content is too long")
	}
	if by := oneLine(in.AssistedBy); in.Assisted || by != "" {
		if utf8.RuneCountInString(by) > maxAssistedBy {
			return nil, invalid("assisted_by must be at most %d characters", maxAssistedBy)
		}
		spec.assisted = &by
	}
	if in.Location != nil {
		l := *in.Location
		l.Label = oneLine(l.Label)
		located := l.Latitude != nil || l.Longitude != nil
		if located && !l.Placed() {
			return nil, invalid("a location needs both latitude, from -90 to 90, and longitude, from -180 to 180, or neither")
		}
		if utf8.RuneCountInString(l.Label) > maxLocation {
			return nil, invalid("the label of a location must be at most %d characters", maxLocation)
		}
		if l.Label != "" || located {
			spec.location = &l
		}
	}
	if spec.warning = oneLine(in.Warning); utf8.RuneCountInString(spec.warning) > maxWarning {
		return nil, invalid("the warning must be at most %d characters", maxWarning)
	}

	if in.PublishedAt != "" {
		t, err := time.Parse(time.RFC3339, in.PublishedAt)
		if err != nil {
			return nil, invalid("published_at must be an RFC 3339 time, such as 2024-05-01T12:00:00Z")
		}
		if t.After(a.now().Add(time.Minute)) {
			return nil, invalid("published_at cannot be in the future")
		}
		spec.publishedAt = t.UnixMilli()
		spec.notify = a.now().Sub(t) < 24*time.Hour
	}
	if existing != nil {
		spec.publishedAt = existing.publishedMs
	}

	seen := map[wire.Ref]bool{}
	for _, ref := range in.Refs {
		ref.Rel, ref.URL = strings.TrimSpace(ref.Rel), strings.TrimSpace(ref.URL)
		switch ref.Rel {
		case wire.RelReply, wire.RelQuote, wire.RelMention:
		default:
			return nil, invalid("refs: rel must be reply, quote or mention")
		}
		u, err := url.Parse(ref.URL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, invalid("refs: %q is not a web address", ref.URL)
		}
		if ref.Rel == wire.RelMention {
			domain, ok := a.domainOfHome(ref.URL)
			if !ok {
				return nil, invalid("refs: a mention's url must be a person's home, such as https://alice.example/")
			}
			ref.URL = a.homeOf(domain)
		}
		if !seen[ref] {
			seen[ref] = true
			spec.refs = append(spec.refs, ref)
		}
	}

	_, mentions := a.renderMarkdown(ctx, spec.content)
	for _, domain := range mentions {
		if a.isSelf(domain) {
			continue
		}
		ref := wire.Ref{Rel: wire.RelMention, URL: a.homeOf(domain)}
		if !seen[ref] {
			seen[ref] = true
			spec.refs = append(spec.refs, ref)
		}
	}

	seenMedia := map[string]bool{}
	for _, id := range in.Media {
		if seenMedia[id] {
			continue
		}
		seenMedia[id] = true
		var one int
		if err := a.db.QueryRowContext(ctx, `SELECT 1 FROM media WHERE id = ?`, id).Scan(&one); err != nil {
			return nil, invalid("media %q has not been uploaded", id)
		}
		spec.media = append(spec.media, id)
	}
	spec.alts = map[string]string{}
	for id, alt := range in.Alts {
		if !seenMedia[id] {
			return nil, invalid("media %q is described but not attached", id)
		}
		spec.alts[id] = cleanAlt(alt)
	}
	if len(spec.media) > 20 {
		return nil, invalid("at most 20 attachments")
	}
	if spec.content == "" && spec.title == "" && len(spec.media) == 0 && len(spec.refs) == 0 {
		return nil, invalid("there is nothing to publish: give content, a title, media or a reference")
	}

	switch spec.agents = in.Agents; spec.agents {
	case "", wire.AgentsAsk, wire.AgentsNone:
	default:
		return nil, invalid("agents must be ask or none")
	}

	spec.listed = true

	// An edit keeps the item where it was posted.
	group := strings.TrimSpace(in.Group)
	if existing != nil {
		group = ""
		if existing.Group != nil {
			group = existing.Group.URL
		}
	}
	if existing == nil {
		if err := a.checkReplyTargets(ctx, spec.refs); err != nil {
			return nil, err
		}
	}
	audience := strings.TrimSpace(in.Audience)
	if group == "" && audience == "" && existing == nil {
		// A reply with no audience of its own goes where the thing it replies to is.
		group, audience, spec.to = a.audienceOfTarget(ctx, spec.refs)
	}

	if group != "" {
		g, err := a.activeGroup(ctx, group)
		if err != nil {
			return nil, err
		}
		spec.group = g.URL
		if g.Visibility == "private" {
			spec.audience, spec.audienceGroup = audienceGroup, g.URL
		} else {
			spec.audience = audiencePublic
		}
		return spec, a.checkAsked(spec)
	}

	switch audience {
	case "", audiencePublic:
		spec.audience = audiencePublic
	case audienceFollowing:
		spec.audience = audienceFollowing
	case audienceDirect:
		spec.audience = audienceDirect
		if spec.to == nil {
			for _, d := range in.To {
				domain, err := a.NormalizeDomain(d)
				if err != nil {
					return nil, err
				}
				if !a.isSelf(domain) {
					spec.to = append(spec.to, domain)
				}
			}
		}
		if len(spec.to) == 0 {
			return nil, invalid("audience direct needs at least one domain in 'to'")
		}
	case audienceGroup:
		g, err := a.activeGroup(ctx, strings.TrimSpace(in.AudienceGroup))
		if err != nil {
			return nil, err
		}
		spec.audience, spec.audienceGroup = audienceGroup, g.URL
	case audienceSelf:
		spec.audience, spec.notify = audienceSelf, false
	default:
		return nil, invalid("audience must be public, following, direct, group or self")
	}
	if spec.audience == audienceDirect && a.repliesToSelf(spec.refs) {
		// The other person is told of a reply to what they wrote, but not of
		// one the owner adds to their own.
		for _, domain := range spec.to {
			if ref := (wire.Ref{Rel: wire.RelMention, URL: a.homeOf(domain)}); !seen[ref] {
				spec.refs = append(spec.refs, ref)
			}
		}
	}
	return spec, a.checkAsked(spec)
}

func (a *App) checkAsked(spec *itemSpec) error {
	if spec.agents == wire.AgentsAsk && !a.addressesSomeone(spec.refs) {
		return invalid("to ask someone's agent, mention them or reply to them")
	}
	return nil
}

func (a *App) repliesToSelf(refs []wire.Ref) bool {
	return slices.ContainsFunc(refs, func(ref wire.Ref) bool {
		_, own := a.localItemID(ref.URL)
		return own && ref.Rel == wire.RelReply
	})
}

// checkReplyTargets refuses replies to what is posted in groups the owner is not
// in: a reply belongs in the group, where only members post. It gets a target
// there is no copy of yet, since where it was posted also decides where the reply
// goes. One that cannot be had now does not keep the owner from replying.
func (a *App) checkReplyTargets(ctx context.Context, refs []wire.Ref) error {
	for _, ref := range refs {
		if ref.Rel != wire.RelReply {
			continue
		}
		posts, err := a.postsByID(ctx, []string{ref.URL})
		if err == nil && posts[ref.URL] == nil {
			a.fetchItems(ctx, []string{ref.URL}, true)
			posts, err = a.postsByID(ctx, []string{ref.URL})
		}
		if err != nil {
			return err
		}
		if p := posts[ref.URL]; p != nil && p.Group != nil && !p.Group.Member {
			return invalid("only members can reply to posts in a group")
		}
	}
	return nil
}

// audienceOfTarget looks at what a new item replies to, and returns
// the audience that keeps it in the same circle: the same group for a group
// item, the author alone for another restricted item.
func (a *App) audienceOfTarget(ctx context.Context, refs []wire.Ref) (group, audience string, to []string) {
	for _, ref := range refs {
		if ref.Rel != wire.RelReply {
			continue
		}
		posts, err := a.postsByID(ctx, []string{ref.URL})
		if err != nil || posts[ref.URL] == nil {
			return "", "", nil
		}
		target := posts[ref.URL]
		if target.Group != nil {
			var status string
			a.db.QueryRowContext(ctx, `SELECT status FROM groups WHERE url = ?`, target.Group.URL).Scan(&status)
			if status == "active" {
				return target.Group.URL, "", nil
			}
		}
		if target.Visibility == wire.VisibilityRestricted && !target.Mine {
			return "", audienceDirect, []string{target.Author.Domain}
		}
		if target.Mine && target.Audience != nil && target.Audience.Kind != audiencePublic {
			switch target.Audience.Kind {
			case audienceDirect:
				return "", audienceDirect, target.Audience.To
			case audienceFollowing, audienceSelf:
				return "", target.Audience.Kind, nil
			}
		}
		return "", "", nil
	}
	return "", "", nil
}

// insertItem stores a new item and queues the notifications it calls for.
func (a *App) insertItem(ctx context.Context, tx *sql.Tx, spec *itemSpec) (string, error) {
	id := NewID(12)
	// A new item has not been modified, whenever it says it was written.
	modified := spec.publishedAt
	_, err := tx.ExecContext(ctx, `
		INSERT INTO items (id, type, title, content, audience, audience_group, group_url,
			listed, disclosed, assisted, location, warning, agents, published_at, modified_at, changed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, spec.typ, spec.title, spec.content, spec.audience, spec.audienceGroup, spec.group,
		spec.listed, spec.disclosed, spec.assisted, encodeLocation(spec.location), spec.warning, spec.agents, spec.publishedAt, modified, a.nowMs())
	if err != nil {
		return "", err
	}
	if err := a.writeItemParts(ctx, tx, id, spec); err != nil {
		return "", err
	}
	if spec.notify {
		for _, ref := range spec.refs {
			if err := a.queueWebmention(ctx, tx, a.itemURL(id), ref.URL); err != nil {
				return "", err
			}
		}
	}
	return id, nil
}

func (a *App) writeItemParts(ctx context.Context, tx *sql.Tx, id string, spec *itemSpec) error {
	for _, table := range []string{"item_audience", "item_refs", "item_media"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE item_id = ?`, id); err != nil {
			return err
		}
	}
	for _, domain := range spec.to {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO item_audience (item_id, domain) VALUES (?, ?)`, id, domain); err != nil {
			return err
		}
	}
	for _, ref := range spec.refs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO item_refs (item_id, rel, url) VALUES (?, ?, ?)`, id, ref.Rel, ref.URL); err != nil {
			return err
		}
	}
	for i, media := range spec.media {
		if _, err := tx.ExecContext(ctx, `INSERT INTO item_media (item_id, media_id, position) VALUES (?, ?, ?)`, id, media, i); err != nil {
			return err
		}
	}
	for media, alt := range spec.alts {
		res, err := tx.ExecContext(ctx, `UPDATE media SET alt = ? WHERE id = ? AND alt != ?`, alt, media, alt)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			continue
		}
		// The description belongs to the file, so other items showing it changed too.
		if _, err := tx.ExecContext(ctx, `
			UPDATE items SET changed_at = ?
			WHERE id != ? AND id IN (SELECT item_id FROM item_media WHERE media_id = ?)`, a.nowMs(), id, media); err != nil {
			return err
		}
	}
	return nil
}

type PostUpdate struct {
	URL           string            `json:"url" jsonschema:"URL of one of the owner's own posts"`
	Type          *string           `json:"type,omitempty"`
	Title         *string           `json:"title,omitempty"`
	Content       *string           `json:"content,omitempty" jsonschema:"the new body, in Markdown"`
	Audience      *string           `json:"audience,omitempty" jsonschema:"public, following, direct, group or self. People who lose access are not told; to withdraw content, delete it and publish again."`
	To            *[]string         `json:"to,omitempty"`
	AudienceGroup *string           `json:"audience_group,omitempty"`
	Media         *[]string         `json:"media,omitempty" jsonschema:"the full new list of attached media ids"`
	Alts          map[string]string `json:"alts,omitempty" jsonschema:"new descriptions of attached media by id; empty removes one. Media left out keep theirs."`
	Quotes        *[]string         `json:"quotes,omitempty" jsonschema:"the full new list of quoted URLs, in order; empty removes all quotes"`
	Assisted      *bool             `json:"assisted,omitempty" jsonschema:"false removes the mark of AI or automation, and the name with it"`
	AssistedBy    *string           `json:"assisted_by,omitempty" jsonschema:"the tool or model that helped; a name adds the mark, an empty one keeps the mark without a name"`
	Location      *wire.Location    `json:"location,omitempty" jsonschema:"the whole new location; an empty one removes it"`
	Warning       *string           `json:"warning,omitempty" jsonschema:"the new warning; empty removes it"`
	Agents        *string           `json:"agents,omitempty" jsonschema:"ask or none, as in post_create; empty takes it back"`
}

func (a *App) UpdatePost(ctx context.Context, in PostUpdate) (*Post, error) {
	existing, err := a.OwnPost(ctx, in.URL)
	if err != nil {
		return nil, err
	}
	if existing.Deleted {
		return nil, ErrNotFound
	}
	if existing.Type == typeReaction {
		return nil, invalid("use react to change a reaction")
	}
	localID, _ := a.localItemID(existing.URL)

	merged := PostInput{Type: existing.Type, Title: existing.Title, Content: existing.Content,
		Audience: existing.Audience.Kind, To: existing.Audience.To, AudienceGroup: existing.Audience.Group,
		Assisted: existing.Assisted, AssistedBy: existing.AssistedBy, Location: existing.Location, Warning: existing.Warning, Agents: existing.Agents}
	for _, m := range existing.Media {
		merged.Media = append(merged.Media, m.ID)
	}
	// Mentions are derived from the text again; quotes stay unless replaced;
	// every other reference stays.
	for _, ref := range existing.Refs {
		if wire.IsAction(ref.Rel) {
			return nil, invalid("this item records a follow, invitation or membership and cannot be edited")
		}
		if ref.Rel == wire.RelMention {
			continue
		}
		if ref.Rel == wire.RelQuote && in.Quotes != nil {
			continue
		}
		merged.Refs = append(merged.Refs, ref)
	}
	if in.Quotes != nil {
		for _, u := range *in.Quotes {
			merged.Refs = append(merged.Refs, wire.Ref{Rel: wire.RelQuote, URL: u})
		}
	}
	if in.Type != nil {
		merged.Type = *in.Type
	}
	if in.Title != nil {
		merged.Title = *in.Title
	}
	if in.Content != nil {
		merged.Content = *in.Content
	}
	if in.Audience != nil {
		merged.Audience = *in.Audience
	}
	if in.To != nil {
		merged.To = *in.To
	}
	if in.AudienceGroup != nil {
		merged.AudienceGroup = *in.AudienceGroup
	}
	if in.Media != nil {
		merged.Media = *in.Media
	}
	merged.Alts = in.Alts
	if in.AssistedBy != nil {
		merged.AssistedBy = *in.AssistedBy
	}
	if in.Assisted != nil {
		merged.Assisted = *in.Assisted
		if !*in.Assisted {
			merged.AssistedBy = ""
		}
	}
	if in.Location != nil {
		merged.Location = in.Location
	}
	if in.Warning != nil {
		merged.Warning = *in.Warning
	}
	if in.Agents != nil {
		merged.Agents = *in.Agents
	}

	spec, err := a.resolveInput(ctx, merged, existing)
	if err != nil {
		return nil, err
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		now := a.nowMs()
		_, err := tx.ExecContext(ctx, `
			UPDATE items SET type = ?, title = ?, content = ?,
				audience = ?, audience_group = ?, listed = ?, assisted = ?, location = ?, warning = ?, agents = ?, modified_at = ?, changed_at = ?
			WHERE id = ?`,
			spec.typ, spec.title, spec.content, spec.audience, spec.audienceGroup,
			spec.listed, spec.assisted, encodeLocation(spec.location), spec.warning, spec.agents, now, now, localID)
		if err != nil {
			return err
		}
		if err := a.writeItemParts(ctx, tx, localID, spec); err != nil {
			return err
		}
		// Tell both the places still referred to and those no longer referred
		// to; the latter drop what they had recorded.
		targets := map[string]bool{}
		for _, ref := range existing.Refs {
			targets[ref.URL] = existing.Audience.Kind != audienceSelf
			if ref.Rel == wire.RelReply && spec.audience == audienceSelf && existing.Audience.Kind != audienceSelf {
				if err := leavePost(ctx, tx, ref.URL, now); err != nil {
					return err
				}
			}
		}
		for _, ref := range spec.refs {
			targets[ref.URL] = targets[ref.URL] || spec.audience != audienceSelf
			if ref.Rel == wire.RelReply && spec.audience != audienceSelf && existing.Audience.Kind == audienceSelf {
				if err := settleDraft(ctx, tx, ref.URL, spec.content); err != nil {
					return err
				}
			}
		}
		for target, tell := range targets {
			if !tell {
				continue
			}
			if err := a.queueWebmention(ctx, tx, existing.URL, target); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeOutbox)
	return a.OwnPost(ctx, localID)
}

// DeletePost turns one of the owner's items into a deletion marker: everyone
// else gets its id and that it is gone. This instance keeps the content and
// the replies and reactions; loadOwn and the queries on those leave them out.
// A reaction has no content worth a marker and is removed outright.
func (a *App) DeletePost(ctx context.Context, id string) error {
	existing, err := a.OwnPost(ctx, id)
	if err != nil {
		return err
	}
	if existing.Deleted {
		return nil
	}
	if existing.Type == typeFollow {
		return invalid("use unfollow to stop following someone")
	}
	localID, _ := a.localItemID(existing.URL)
	err = a.tx(ctx, func(tx *sql.Tx) error {
		now := a.nowMs()
		if existing.Type == typeReaction {
			_, err = tx.ExecContext(ctx, `DELETE FROM items WHERE id = ?`, localID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE items SET deleted_at = ?, changed_at = ? WHERE id = ?`, now, now, localID)
		}
		if err != nil {
			return err
		}
		for _, ref := range existing.Refs {
			if existing.Audience.Kind != audienceSelf {
				if err := a.queueWebmention(ctx, tx, existing.URL, ref.URL); err != nil {
					return err
				}
				// The owner took the answer back, so an agent must not send another.
				if ref.Rel == wire.RelReply {
					if err := leavePost(ctx, tx, ref.URL, now); err != nil {
						return err
					}
				}
			}
			if err := a.listOwn(ctx, tx, ref.URL, wire.Reply{URL: existing.URL}); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM notifications WHERE kind = 'reaction' AND target = ?`, existing.URL)
		return err
	})
	if err != nil {
		return err
	}
	wake(a.wakeOutbox)
	return nil
}

func (a *App) OwnPost(ctx context.Context, id string) (*Post, error) {
	localID, ok := a.localItemID(id)
	if !ok {
		if strings.Contains(id, "/") {
			return nil, ErrNotFound
		}
		localID = id
	}
	posts, err := a.loadOwn(ctx, `WHERE i.id = ?`, localID)
	if err != nil {
		return nil, err
	}
	if len(posts) == 0 {
		return nil, ErrNotFound
	}
	return posts[0], nil
}

type PostList struct {
	Posts []*ListedPost `json:"posts"`
	Next  string        `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

const (
	onlyPosts   = "posts"
	onlyGroups  = "groups"
	onlyReplies = "replies"
)

// OwnPosts lists what the owner wrote. only narrows it to posts or replies
// outside groups, or to everything posted in groups.
func (a *App) OwnPosts(ctx context.Context, only, before string, limit int) (*PostList, error) {
	return a.ownPosts(ctx, `i.deleted_at IS NULL AND i.listed = 1`, only, before, limit)
}

func (a *App) ownPosts(ctx context.Context, cond, only, before string, limit int) (*PostList, error) {
	limit = clampLimit(limit)
	where := `WHERE ` + cond
	const isReply = `EXISTS (SELECT 1 FROM item_refs ir WHERE ir.item_id = i.id AND ir.rel = 'reply')`
	switch only {
	case "":
	case onlyPosts:
		where += ` AND i.group_url = '' AND NOT ` + isReply
	case onlyGroups:
		where += ` AND i.group_url <> ''`
	case onlyReplies:
		where += ` AND i.group_url = '' AND ` + isReply
	default:
		return nil, invalid("only must be posts, groups or replies")
	}
	args := []any{}
	if before != "" {
		t, id, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		where += ` AND (i.published_at, i.id) < (?, ?)`
		args = append(args, t, id)
	}
	posts, err := a.loadOwn(ctx, where+` ORDER BY i.published_at DESC, i.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	out := &PostList{Posts: listed(posts)}
	if len(posts) > limit {
		out.Posts = out.Posts[:limit]
		last := out.Posts[limit-1]
		localID, _ := a.localItemID(last.URL)
		out.Next = pageCursor(last.publishedMs, localID)
	}
	return out, a.attachParents(ctx, out.Posts)
}

func clampLimit(n int) int {
	if n <= 0 {
		return 30
	}
	if n > 100 {
		return 100
	}
	return n
}
