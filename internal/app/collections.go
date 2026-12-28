package app

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jysperm/Atoll/internal/wire"
)

// A collection is posts of the owner's that they chose to show together on
// their page, in an order and a layout of their own. It only refers to posts:
// whoever looks at it sees those they may see anyway, and to someone who may
// see none of them it does not exist.

const (
	layoutPhotos   = "photos"
	layoutCards    = "cards"
	layoutList     = "list"
	layoutTimeline = "timeline"

	orderManual = "manual"
	orderNewest = "newest"
	orderOldest = "oldest"

	maxCollectionName    = 100
	maxCollectionSummary = 500
	// What a collection is introduced with where its posts are not listed.
	coverImages   = 4
	coverTitles   = 3
	coverLookedAt = 12
	maxCoverTitle = 100
)

var collectionSort = map[string]string{
	orderManual: `c.position`,
	orderNewest: `i.published_at DESC, i.id DESC`,
	orderOldest: `i.published_at, i.id`,
}

type Collection struct {
	URL         string   `json:"url" jsonschema:"the collection's address, which identifies it"`
	Owner       Person   `json:"owner"`
	Mine        bool     `json:"mine"`
	Name        string   `json:"name"`
	Summary     string   `json:"summary,omitempty"`
	SummaryHTML string   `json:"summary_html,omitempty" jsonschema:"in collection_get only"`
	Layout      string   `json:"layout" jsonschema:"photos, cards, list or timeline"`
	Order       string   `json:"order,omitempty" jsonschema:"own collections only: manual, newest or oldest"`
	Count       int      `json:"count" jsonschema:"how many posts are in it"`
	Images      []string `json:"images,omitempty" jsonschema:"the first pictures in it, for a cover"`
	Titles      []string `json:"titles,omitempty" jsonschema:"the titles or opening words of the first posts in it"`
	Contains    bool     `json:"contains,omitempty" jsonschema:"whether the post asked about is in it"`

	id string
}

type CollectionInput struct {
	Name    string   `json:"name" jsonschema:"at most 100 characters"`
	Summary string   `json:"summary,omitempty" jsonschema:"a sentence or two about it, in Markdown, of which links, mentions, emphasis, inline code and lists are shown"`
	Layout  string   `json:"layout,omitempty" jsonschema:"how it is shown: photos (a wall of all pictures, for photography), cards (two columns of small cards), list (a title, two lines and a small picture for each, for articles or projects; the default) or timeline (each post in full, as on a timeline; for short texts)"`
	Order   string   `json:"order,omitempty" jsonschema:"manual (as in posts; the default), newest (newest first) or oldest (oldest first)"`
	Posts   []string `json:"posts,omitempty" jsonschema:"URLs of the owner's own posts, in order"`
}

type CollectionUpdate struct {
	URL     string    `json:"url" jsonschema:"URL of one of the owner's collections"`
	Name    *string   `json:"name,omitempty"`
	Summary *string   `json:"summary,omitempty"`
	Layout  *string   `json:"layout,omitempty" jsonschema:"photos, cards, list or timeline"`
	Order   *string   `json:"order,omitempty" jsonschema:"manual, newest or oldest. Changing it to manual without posts keeps the order shown until then."`
	Posts   *[]string `json:"posts,omitempty" jsonschema:"the full new list of posts, in order. To add or remove some, collection_add and collection_remove are simpler."`
}

type CollectionPage struct {
	Collection *Collection   `json:"collection"`
	Posts      []*ListedPost `json:"posts"`
	Next       string        `json:"next,omitempty" jsonschema:"pass as 'after' to get the next page; absent on the last page"`
}

// collectionID takes the URL of a collection apart.
func (a *App) collectionID(raw string) (domain, id string, ok bool) {
	domain = a.hostOf(raw)
	if domain == "" {
		return "", "", false
	}
	id, ok = strings.CutPrefix(raw, a.collectionURLAt(domain, ""))
	return domain, id, ok && itemIDPattern.MatchString(id)
}

func (a *App) ownCollections(ctx context.Context, tail string, args ...any) ([]*Collection, error) {
	owner := a.person(ctx, a.cfg.Domain)
	var out []*Collection
	err := a.each(ctx, `SELECT id, name, summary, layout, sort FROM collections `+tail, args, func(s scanner) error {
		c := &Collection{Owner: owner, Mine: true}
		if err := s.Scan(&c.id, &c.Name, &c.Summary, &c.Layout, &c.Order); err != nil {
			return err
		}
		c.URL = a.collectionURLAt(a.cfg.Domain, c.id)
		out = append(out, c)
		return nil
	})
	return out, err
}

func (a *App) ownCollection(ctx context.Context, rawURL string) (*Collection, error) {
	domain, id, ok := a.collectionID(strings.TrimSpace(rawURL))
	if !ok || !a.isSelf(domain) {
		return nil, invalid("%q is not one of the owner's collections", rawURL)
	}
	return a.collectionByID(ctx, id)
}

func (a *App) collectionByID(ctx context.Context, id string) (*Collection, error) {
	list, err := a.ownCollections(ctx, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return list[0], nil
}

// reader is whom a collection is shown to. Without a domain it is a visitor or
// an anonymous request.
type reader struct {
	owner  bool
	domain string
}

// readable returns a SQL condition, on items i, for the posts of a collection
// that a reader may see. The same goes for posts in groups as elsewhere: those
// of a group are shown to whoever its feed is served to.
func (a *App) readable(ctx context.Context, id string, r reader) (string, []any, error) {
	cond := `i.deleted_at IS NULL AND i.listed = 1`
	if r.owner {
		return cond, nil, nil
	}
	visible, args := visibleTo(r.domain)
	cond += ` AND ` + visible
	var groups, allowed []string
	err := a.each(ctx, `SELECT DISTINCT i.group_url FROM collection_items c JOIN items i ON i.id = c.item_id
		WHERE c.collection_id = ? AND i.group_url <> ''`, []any{id}, func(s scanner) error {
		var g string
		if err := s.Scan(&g); err != nil {
			return err
		}
		groups = append(groups, g)
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	for _, g := range groups {
		if a.servesGroupTo(ctx, g, r.domain) {
			allowed = append(allowed, g)
		}
	}
	return cond + ` AND (i.group_url = '' OR i.group_url IN (` + placeholders(len(allowed)) + `))`, append(args, anys(allowed)...), nil
}

func (a *App) collectionPosts(ctx context.Context, c *Collection, r reader, offset, limit int) ([]*Post, error) {
	cond, args, err := a.readable(ctx, c.id, r)
	if err != nil {
		return nil, err
	}
	return a.loadOwn(ctx, `JOIN collection_items c ON c.item_id = i.id WHERE c.collection_id = ? AND `+cond+
		` ORDER BY `+collectionSort[c.Order]+` LIMIT ? OFFSET ?`, append(append([]any{c.id}, args...), limit, offset)...)
}

// introduce counts the posts that a reader may see, and picks the cover from
// the first of them. It reports whether there are any.
func (a *App) introduce(ctx context.Context, c *Collection, r reader) (bool, error) {
	cond, args, err := a.readable(ctx, c.id, r)
	if err != nil {
		return false, err
	}
	err = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM collection_items c JOIN items i ON i.id = c.item_id
		WHERE c.collection_id = ? AND `+cond, append([]any{c.id}, args...)...).Scan(&c.Count)
	if err != nil || c.Count == 0 {
		return false, err
	}
	// A feed leaves out what its items quote, but the cover needs it.
	ctx = context.WithValue(MarkdownOnly(ctx), noQuotesKey{}, nil)
	if !r.owner {
		ctx = withPublicOnly(ctx)
	}
	posts, err := a.collectionPosts(ctx, c, r, 0, coverLookedAt)
	if err != nil {
		return false, err
	}
	for _, p := range posts {
		if title := a.openingWords(ctx, p); title != "" && len(c.Titles) < coverTitles {
			c.Titles = append(c.Titles, title)
		}
		for _, image := range picturesOf(p) {
			if len(c.Images) < coverImages {
				c.Images = append(c.Images, image)
			}
		}
	}
	return true, nil
}

func (a *App) openingWords(ctx context.Context, p *Post) string {
	text := p.Title
	if text == "" && p.Warning != "" {
		return ""
	}
	if text == "" {
		text = oneLine(a.PlainText(ctx, p.Content))
	}
	if text == "" {
		for _, q := range p.Quotes {
			if q.Post != nil && q.Post.Warning != "" {
				text = q.Post.Title
			} else if q.Post != nil && !q.Post.Deleted {
				text = cmp.Or(q.Post.Title, oneLine(a.PlainText(ctx, q.Post.Content)))
			} else if q.Preview != nil {
				text = q.Preview.Title
			}
			if text != "" {
				break
			}
		}
	}
	if runes := []rune(text); len(runes) > maxCoverTitle {
		return string(runes[:maxCoverTitle-1]) + "…"
	}
	return text
}

// picturesOf returns the images of a post, or those of what it quotes.
func picturesOf(p *Post) []string {
	if p.Warning != "" {
		return nil
	}
	out := imagesIn(p.Media)
	for _, q := range p.Quotes {
		if len(out) > 0 {
			break
		}
		if q.Post != nil && !q.Post.Deleted && q.Post.Warning == "" {
			out = imagesIn(q.Post.Media)
		} else if q.Preview != nil && q.Preview.Image != "" {
			out = []string{q.Preview.Image}
		}
	}
	return out
}

func imagesIn(media []Media) []string {
	var out []string
	for _, m := range media {
		if !strings.HasPrefix(m.Mime, "image/") {
			continue
		}
		if m.Thumbnail != "" {
			out = append(out, m.Thumbnail)
		} else {
			out = append(out, m.URL)
		}
	}
	return out
}

func (a *App) collectionsFor(ctx context.Context, r reader) ([]*Collection, error) {
	list, err := a.ownCollections(ctx, `ORDER BY position`)
	if err != nil {
		return nil, err
	}
	out := []*Collection{}
	for _, c := range list {
		some, err := a.introduce(ctx, c, r)
		if err != nil {
			return nil, err
		}
		if !some && !r.owner {
			continue
		}
		if !r.owner {
			c.Order = ""
		}
		out = append(out, c)
	}
	return out, nil
}

func (a *App) collectionPage(ctx context.Context, id string, r reader, after string, limit int) (*CollectionPage, error) {
	c, err := a.collectionByID(ctx, id)
	if err != nil {
		return nil, err
	}
	some, err := a.introduce(ctx, c, r)
	if err != nil {
		return nil, err
	}
	if !some && !r.owner {
		return nil, ErrNotFound
	}
	offset := 0
	if after != "" {
		if offset, err = strconv.Atoi(after); err != nil || offset < 0 {
			return nil, invalid("invalid page cursor")
		}
	}
	limit = clampLimit(limit)
	posts, err := a.collectionPosts(ctx, c, r, offset, limit+1)
	if err != nil {
		return nil, err
	}
	if !r.owner {
		c.Order = ""
	}
	c.SummaryHTML = a.RenderSummary(ctx, c.Summary)
	out := &CollectionPage{Collection: c, Posts: listed(posts)}
	if len(posts) > limit {
		out.Posts = out.Posts[:limit]
		out.Next = strconv.Itoa(offset + limit)
	}
	return out, a.attachParents(ctx, out.Posts)
}

// --- For the owner ---

// Collections lists the owner's collections, empty ones included. With a
// post, each says whether that post is in it.
func (a *App) Collections(ctx context.Context, postURL string) ([]*Collection, error) {
	list, err := a.collectionsFor(ctx, reader{owner: true})
	if err != nil || postURL == "" {
		return list, err
	}
	localID, _ := a.localItemID(postURL)
	in := map[string]bool{}
	err = a.each(ctx, `SELECT collection_id FROM collection_items WHERE item_id = ?`, []any{localID}, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		in[id] = true
		return nil
	})
	for _, c := range list {
		c.Contains = in[c.id]
	}
	return list, err
}

// Collection returns a collection of anyone's, as far as the owner may see it.
func (a *App) Collection(ctx context.Context, rawURL, after string, limit int) (*CollectionPage, error) {
	domain, id, ok := a.collectionID(strings.TrimSpace(rawURL))
	if !ok {
		return nil, invalid("%q is not the address of a collection", rawURL)
	}
	if a.isSelf(domain) {
		return a.collectionPage(ctx, id, reader{owner: true}, after, limit)
	}
	return a.remoteCollection(ctx, domain, id, after)
}

// PersonCollections lists the collections someone shows on their page, as far
// as the owner may see them.
func (a *App) PersonCollections(ctx context.Context, domain string) ([]*Collection, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if a.isSelf(domain) {
		return a.Collections(ctx, "")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	peer, err := a.peer(ctx, domain, peerDocMaxAge)
	if err != nil {
		return nil, &Error{Status: http.StatusBadGateway, Message: "could not reach " + domain}
	}
	out := []*Collection{}
	// Earlier versions have none, and may answer anything at that path.
	if peer.Atoll < 4 {
		return out, nil
	}
	var doc wire.Collections
	status, err := a.getJSON(ctx, a.origin(domain)+"/collections.json", true, &doc)
	if err == nil && status >= 500 {
		err = errors.New(http.StatusText(status))
	}
	if err != nil {
		return nil, &Error{Status: http.StatusBadGateway, Message: "could not get the collections of " + domain}
	}
	owner := a.person(ctx, domain)
	for i := range doc.Collections {
		if c := a.receivedCollection(domain, owner, &doc.Collections[i]); c != nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// receivedCollection cleans up what another instance says of a collection.
func (a *App) receivedCollection(domain string, owner Person, in *wire.Collection) *Collection {
	if !itemIDPattern.MatchString(in.ID) || oneLine(in.Name) == "" {
		return nil
	}
	// In bytes: room for that many characters of any script.
	c := &Collection{URL: a.collectionURLAt(domain, in.ID), Owner: owner, Name: clip(oneLine(in.Name), 4*maxCollectionName),
		Summary: clip(strings.TrimSpace(in.Summary), 4*maxCollectionSummary), Layout: in.Layout, Count: max(in.Count, 0)}
	if !slices.Contains(layouts, c.Layout) {
		c.Layout = layoutList // from a later version of the protocol
	}
	for _, image := range in.Images {
		if wire.HostOf(image) != "" && len(image) <= maxPreviewImage && len(c.Images) < coverImages {
			c.Images = append(c.Images, image)
		}
	}
	for _, title := range in.Titles {
		if len(c.Titles) < coverTitles {
			c.Titles = append(c.Titles, clip(oneLine(title), 4*maxCoverTitle))
		}
	}
	return c
}

// remoteCollection fetches a page of someone else's collection. The cursor of
// a further page is its address, as their instance gave it.
func (a *App) remoteCollection(ctx context.Context, domain, id, after string) (*CollectionPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := a.requirePeer(ctx, domain); err != nil {
		return nil, err
	}
	base := a.collectionURLAt(domain, id) + ".json"
	from := base
	if after != "" {
		if from = after; !strings.HasPrefix(after, base+"?") {
			return nil, invalid("invalid page cursor")
		}
	}
	var feed wire.Feed
	status, err := a.getJSON(ctx, from, true, &feed)
	if err == nil && status == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if err == nil && status != http.StatusOK {
		err = errors.New(http.StatusText(status))
	}
	if err != nil {
		return nil, &Error{Status: http.StatusBadGateway, Message: "could not get the collection from " + domain}
	}
	if feed.Atoll == nil || feed.Atoll.Collection == nil {
		return nil, ErrNotFound
	}
	about := *feed.Atoll.Collection
	about.ID = id
	out := &CollectionPage{Collection: a.receivedCollection(domain, a.person(ctx, domain), &about), Posts: []*ListedPost{}}
	if out.Collection == nil {
		return nil, ErrNotFound
	}
	out.Collection.SummaryHTML = a.RenderSummary(ctx, out.Collection.Summary)

	var urls []string
	for i := range feed.Items {
		item := &feed.Items[i]
		if !itemIDPattern.MatchString(item.ID) || item.Meta().Deleted || len(urls) == 100 {
			continue
		}
		if err := a.storeRemoteItem(ctx, domain, item, false, nil); err != nil {
			return nil, err
		}
		urls = append(urls, a.itemURLAt(domain, item.ID))
	}
	a.prefetchQuotes(ctx, feed.Items)
	posts, err := a.postsByID(ctx, urls)
	if err != nil {
		return nil, err
	}
	for _, u := range urls {
		if p := posts[u]; p != nil && !p.Deleted {
			out.Posts = append(out.Posts, listed([]*Post{p})...)
			delete(posts, u) // one listed twice is shown once
		}
	}
	if strings.HasPrefix(feed.NextURL, base+"?") {
		out.Next = feed.NextURL
	}
	return out, a.attachParents(ctx, out.Posts)
}

var layouts = []string{layoutPhotos, layoutCards, layoutList, layoutTimeline}

func collectionName(s string) (string, error) {
	name := oneLine(s)
	if name == "" || utf8.RuneCountInString(name) > maxCollectionName {
		return "", invalid("the name must be between 1 and %d characters", maxCollectionName)
	}
	return name, nil
}

func collectionSummary(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxCollectionSummary {
		return "", invalid("the summary must be at most %d characters", maxCollectionSummary)
	}
	return s, nil
}

func collectionLook(layout, order string) error {
	if !slices.Contains(layouts, layout) {
		return invalid("layout must be photos, cards, list or timeline")
	}
	if collectionSort[order] == "" {
		return invalid("order must be manual, newest or oldest")
	}
	return nil
}

// ownPostIDs checks that URLs are of posts the owner can put in a collection.
func (a *App) ownPostIDs(ctx context.Context, urls []string) ([]string, error) {
	var ids []string
	seen := map[string]bool{}
	for _, u := range urls {
		id, ok := a.localItemID(strings.TrimSpace(u))
		var one int
		if !ok || a.db.QueryRowContext(ctx, `SELECT 1 FROM items WHERE id = ? AND deleted_at IS NULL AND listed = 1`, id).Scan(&one) != nil {
			return nil, invalid("%q is not one of the owner's posts", u)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func collectionItems(ctx context.Context, tx *sql.Tx, collection, order string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.item_id FROM collection_items c JOIN items i ON i.id = c.item_id
		WHERE c.collection_id = ? ORDER BY `+collectionSort[order], collection)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func setCollectionItems(ctx context.Context, tx *sql.Tx, collection string, ids []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id = ?`, collection); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO collection_items (collection_id, item_id, position) VALUES (?, ?, ?)`, collection, id, i); err != nil {
			return err
		}
	}
	return nil
}

// addToCollection puts items on top, where what is new is noticed. Those
// already in it stay where they are.
func addToCollection(ctx context.Context, tx *sql.Tx, collection string, ids []string) error {
	current, err := collectionItems(ctx, tx, collection, orderManual)
	if err != nil {
		return err
	}
	inside := map[string]bool{}
	for _, id := range current {
		inside[id] = true
	}
	added := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return inside[id] })
	return setCollectionItems(ctx, tx, collection, append(added, current...))
}

// describeOwn is the collection as the owner's clients get it after a change.
func (a *App) describeOwn(ctx context.Context, id string) (*Collection, error) {
	c, err := a.collectionByID(ctx, id)
	if err != nil {
		return nil, err
	}
	_, err = a.introduce(ctx, c, reader{owner: true})
	return c, err
}

func (a *App) CreateCollection(ctx context.Context, in CollectionInput) (*Collection, error) {
	name, err := collectionName(in.Name)
	if err != nil {
		return nil, err
	}
	summary, err := collectionSummary(in.Summary)
	if err != nil {
		return nil, err
	}
	if in.Layout == "" {
		in.Layout = layoutList
	}
	if in.Order == "" {
		in.Order = orderManual
	}
	if err := collectionLook(in.Layout, in.Order); err != nil {
		return nil, err
	}
	posts, err := a.ownPostIDs(ctx, in.Posts)
	if err != nil {
		return nil, err
	}
	id := NewID(12)
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var last int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) FROM collections`).Scan(&last); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO collections (id, name, summary, layout, sort, position, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, name, summary, in.Layout, in.Order, last+1, a.nowMs()); err != nil {
			return err
		}
		return setCollectionItems(ctx, tx, id, posts)
	})
	if err != nil {
		return nil, err
	}
	return a.describeOwn(ctx, id)
}

func (a *App) UpdateCollection(ctx context.Context, in CollectionUpdate) (*Collection, error) {
	c, err := a.ownCollection(ctx, in.URL)
	if err != nil {
		return nil, err
	}
	shown := c.Order
	if in.Name != nil {
		if c.Name, err = collectionName(*in.Name); err != nil {
			return nil, err
		}
	}
	if in.Summary != nil {
		if c.Summary, err = collectionSummary(*in.Summary); err != nil {
			return nil, err
		}
	}
	if in.Layout != nil {
		c.Layout = *in.Layout
	}
	if in.Order != nil {
		c.Order = *in.Order
	}
	if err := collectionLook(c.Layout, c.Order); err != nil {
		return nil, err
	}
	var posts []string
	if in.Posts != nil {
		if posts, err = a.ownPostIDs(ctx, *in.Posts); err != nil {
			return nil, err
		}
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE collections SET name = ?, summary = ?, layout = ?, sort = ? WHERE id = ?`,
			c.Name, c.Summary, c.Layout, c.Order, c.id); err != nil {
			return err
		}
		if in.Posts == nil {
			if c.Order != orderManual || shown == orderManual {
				return nil
			}
			// Arranging by hand starts from what is shown now.
			if posts, err = collectionItems(ctx, tx, c.id, shown); err != nil {
				return err
			}
		}
		return setCollectionItems(ctx, tx, c.id, posts)
	})
	if err != nil {
		return nil, err
	}
	return a.describeOwn(ctx, c.id)
}

func (a *App) DeleteCollection(ctx context.Context, rawURL string) error {
	c, err := a.ownCollection(ctx, rawURL)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `DELETE FROM collections WHERE id = ?`, c.id)
	return err
}

func (a *App) AddToCollection(ctx context.Context, rawURL string, posts []string) (*Collection, error) {
	c, err := a.ownCollection(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	ids, err := a.ownPostIDs(ctx, posts)
	if err != nil {
		return nil, err
	}
	if err := a.tx(ctx, func(tx *sql.Tx) error { return addToCollection(ctx, tx, c.id, ids) }); err != nil {
		return nil, err
	}
	return a.describeOwn(ctx, c.id)
}

func (a *App) RemoveFromCollection(ctx context.Context, rawURL string, posts []string) (*Collection, error) {
	c, err := a.ownCollection(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	for _, u := range posts {
		id, _ := a.localItemID(strings.TrimSpace(u))
		if _, err := a.db.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id = ? AND item_id = ?`, c.id, id); err != nil {
			return nil, err
		}
	}
	return a.describeOwn(ctx, c.id)
}

// ArrangeCollections puts collections in the order given; those left out
// follow in the order they had.
func (a *App) ArrangeCollections(ctx context.Context, urls []string) ([]*Collection, error) {
	list, err := a.ownCollections(ctx, `ORDER BY position`)
	if err != nil {
		return nil, err
	}
	var order []string
	for _, u := range urls {
		c, err := a.ownCollection(ctx, u)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(order, c.id) {
			order = append(order, c.id)
		}
	}
	for _, c := range list {
		if !slices.Contains(order, c.id) {
			order = append(order, c.id)
		}
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		for i, id := range order {
			if _, err := tx.ExecContext(ctx, `UPDATE collections SET position = ? WHERE id = ?`, i, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.Collections(ctx, "")
}

// --- For visitors and other instances ---

func (a *App) PublicCollections(ctx context.Context) ([]*Collection, error) {
	return a.collectionsFor(withPublicOnly(ctx), reader{})
}

func (a *App) PublicCollection(ctx context.Context, id, after string, limit int) (*CollectionPage, error) {
	ctx = withPublicOnly(ctx)
	page, err := a.collectionPage(ctx, id, reader{}, after, limit)
	if err != nil {
		return nil, err
	}
	return page, a.publicListed(ctx, page.Posts...)
}

func wireCollection(c *Collection) wire.Collection {
	return wire.Collection{ID: c.id, URL: c.URL, Name: c.Name, Summary: c.Summary, Layout: c.Layout, Count: c.Count, Images: c.Images, Titles: c.Titles}
}

// CollectionsDocument is /collections.json.
func (a *App) CollectionsDocument(ctx context.Context, requester string) (*wire.Collections, error) {
	list, err := a.collectionsFor(ctx, reader{domain: requester})
	if err != nil {
		return nil, err
	}
	doc := &wire.Collections{Collections: []wire.Collection{}}
	for _, c := range list {
		doc.Collections = append(doc.Collections, wireCollection(c))
	}
	return doc, nil
}

// CollectionFeed is the data of a collection: a feed of its items, in its order.
func (a *App) CollectionFeed(ctx context.Context, id, requester, after string) (*wire.Feed, error) {
	page, err := a.collectionPage(context.WithValue(ctx, noQuotesKey{}, true), id, reader{domain: requester}, after, feedPageSize)
	if err != nil {
		return nil, err
	}
	profile := a.Profile(ctx)
	about := wireCollection(page.Collection)
	base := page.Collection.URL + ".json"
	feed := &wire.Feed{
		Version:     wire.JSONFeedVersion,
		Title:       page.Collection.Name,
		HomePageURL: page.Collection.URL,
		FeedURL:     base,
		Description: a.PlainText(ctx, page.Collection.Summary),
		Icon:        profile.Avatar,
		Authors:     []wire.Author{{Name: profile.Name, URL: a.cfg.ProfileURL(), Avatar: profile.Avatar}},
		Items:       []wire.Item{},
		Atoll:       &wire.FeedMeta{Collection: &about},
	}
	posts := make([]*Post, len(page.Posts))
	for i, p := range page.Posts {
		posts[i] = &p.Post
	}
	items, full, err := a.wireItems(ctx, posts, requester)
	if err != nil {
		return nil, err
	}
	feed.Items = append(feed.Items, items...)
	next := page.Next
	if full {
		offset, _ := strconv.Atoi(after)
		next = strconv.Itoa(offset + len(items))
	}
	if next != "" {
		feed.NextURL = base + "?" + url.Values{"after": {next}}.Encode()
	}
	return feed, nil
}
