// Package wire defines the JSON documents instances exchange, as specified in PROTOCOL.md.
package wire

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

const (
	// Version is that of the protocol, not of the program. It goes up whenever
	// older versions could not fully show or handle what this one sends.
	Version         = 5
	JSONFeedVersion = "https://jsonfeed.org/version/1.1"

	FeedContentType = "application/feed+json"
	KeysContentType = "application/http-message-signatures-directory+json"
)

const (
	RelReply    = "reply"
	RelReaction = "reaction"
	RelQuote    = "quote"
	RelMention  = "mention"
	RelFollow   = "follow"
	RelInvite   = "invite"
	RelJoin     = "join"
	RelLeave    = "leave"
)

// IsAction reports whether a relation changes state between two parties
// instead of being something to read.
func IsAction(rel string) bool {
	switch rel {
	case RelFollow, RelInvite, RelJoin, RelLeave:
		return true
	}
	return false
}

// Whether the author of an item wants answers from agents.
const (
	AgentsAsk  = "ask"
	AgentsNone = "none"
)

const (
	VisibilityPublic     = "public"
	VisibilityRestricted = "restricted"
)

type Instance struct {
	Atoll     int    `json:"atoll"`
	PoweredBy string `json:"powered_by,omitempty"`
	Domain    string `json:"domain"`
	Name      string `json:"name,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Avatar    string `json:"avatar,omitempty"`
	Profile   string `json:"profile,omitempty"`

	RedirectTo string   `json:"redirect_to,omitempty"`
	MovedTo    string   `json:"moved_to,omitempty"`
	MovedFrom  []string `json:"moved_from,omitempty"`
}

// Profile is the owner's profile details, as far as the requester may see them.
type Profile struct {
	Details []Detail `json:"details"`
	// An agent answers the requester's posts for the owner.
	AskAgent *AskAgent `json:"ask_agent,omitempty"`
}

type AskAgent struct {
	Note string `json:"note,omitempty"`
}

type Detail struct {
	Field      string `json:"field"`
	Label      string `json:"label,omitempty"`
	Value      string `json:"value"`
	Visibility string `json:"visibility,omitempty"`
}

// Restricted is as for an item.
func (d Detail) Restricted() bool {
	return d.Visibility != "" && d.Visibility != VisibilityPublic
}

// Error is the body of an error.
type Error struct {
	Error string `json:"error"`
}

// NotFound is the error text of a 404 for the data of an item, a group or a collection, given
// the path it was asked for at. The protocol fixes it, because it tells an
// instance's 404 from that of a proxy in front of it.
func NotFound(path string) string {
	kind := "item"
	if strings.HasPrefix(path, "/groups/") {
		kind = "group"
	} else if strings.HasPrefix(path, "/collections/") {
		kind = "collection"
	}
	id := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".json")
	return kind + " " + id + " not found"
}

type Feed struct {
	Version     string   `json:"version"`
	Title       string   `json:"title"`
	HomePageURL string   `json:"home_page_url,omitempty"`
	FeedURL     string   `json:"feed_url,omitempty"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	NextURL     string   `json:"next_url,omitempty"`
	Authors     []Author `json:"authors,omitempty"`
	Items       []Item   `json:"items"`

	Atoll *FeedMeta `json:"_atoll,omitempty"`
}

// FeedMeta says that a feed is a collection, whose items are in the order its
// owner gave them.
type FeedMeta struct {
	Collection *Collection `json:"collection,omitempty"`
}

// Groups are the public groups someone shows that they are in. The list is
// left out, not empty, when they do not show them.
type Groups struct {
	Groups []GroupLink `json:"groups,omitzero"`
}

type GroupLink struct {
	URL string `json:"url"`
}

type Collections struct {
	Collections []Collection `json:"collections"`
}

// Collection is what is said of a collection where its items are not listed.
type Collection struct {
	ID      string `json:"id"`
	URL     string `json:"url,omitempty"`
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
	Layout  string `json:"layout,omitempty"`
	// Of the items that the requester may see, as are the two below.
	Count  int      `json:"count"`
	Images []string `json:"images,omitempty"`
	Titles []string `json:"titles,omitempty"`
}

type Author struct {
	Name   string `json:"name,omitempty"`
	URL    string `json:"url,omitempty"`
	Avatar string `json:"avatar,omitempty"`
}

// Item is a piece of content. Its ID is unique on its author's domain only;
// the app package identifies items by their URL instead.
type Item struct {
	ID            string       `json:"id"`
	URL           string       `json:"url,omitempty"`
	Title         string       `json:"title,omitempty"`
	ContentHTML   string       `json:"content_html,omitempty"`
	ContentText   *string      `json:"content_text,omitempty"`
	Summary       string       `json:"summary,omitempty"`
	Image         string       `json:"image,omitempty"`
	DatePublished string       `json:"date_published,omitempty"`
	DateModified  string       `json:"date_modified,omitempty"`
	Attachments   []Attachment `json:"attachments,omitempty"`
	Atoll         *ItemMeta    `json:"_atoll,omitempty"`
}

type Attachment struct {
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
	Title    string `json:"title,omitempty"`
	Size     int64  `json:"size_in_bytes,omitempty"`

	Atoll *AttachmentMeta `json:"_atoll,omitempty"`
}

type AttachmentMeta struct {
	// In pixels, the way the image is shown.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// Smaller copies of a large image.
	Thumbnails []Thumbnail `json:"thumbnails,omitempty"`
}

type Thumbnail struct {
	URL string `json:"url"`
	// Of the longer side, in pixels.
	Size int `json:"size"`
}

type ItemMeta struct {
	Type       string    `json:"type,omitempty"`
	Visibility string    `json:"visibility,omitempty"`
	Group      string    `json:"group,omitempty"`
	Refs       []Ref     `json:"refs,omitempty"`
	Deleted    bool      `json:"deleted,omitempty"`
	Disclosed  bool      `json:"disclosed,omitempty"`
	Assisted   *Assisted `json:"assisted,omitempty"`
	Location   *Location `json:"location,omitempty"`
	Warning    string    `json:"warning,omitempty"`
	Agents     string    `json:"agents,omitempty"`
	Replies    []Reply   `json:"replies,omitempty"`
}

// Assisted is its author's word that an item was published with the help of
// AI or automation, and of what, when they name it.
type Assisted struct {
	By string `json:"by,omitempty"`
}

// Location is where an item is from or about, in its author's words, on the
// map or both. The coordinates, in degrees of WGS 84, are both there or neither.
type Location struct {
	Label     string   `json:"label,omitempty" jsonschema:"what readers see, such as Kamakura, Japan or my grandmother's kitchen: plain text, at most 100 characters. Without it they see the coordinates."`
	Latitude  *float64 `json:"latitude,omitempty" jsonschema:"in degrees, WGS 84; only together with longitude"`
	Longitude *float64 `json:"longitude,omitempty" jsonschema:"in degrees, WGS 84; only together with latitude"`
}

// Placed reports whether the location has coordinates that exist.
func (l *Location) Placed() bool {
	return l.Latitude != nil && l.Longitude != nil && math.Abs(*l.Latitude) <= 90 && math.Abs(*l.Longitude) <= 180
}

func (l *Location) String() string {
	if l.Label != "" || !l.Placed() {
		return l.Label
	}
	return fmt.Sprintf("%v, %v", *l.Latitude, *l.Longitude)
}

type Ref struct {
	Rel string `json:"rel"`
	URL string `json:"url"`
}

type Reply struct {
	URL   string `json:"url"`
	Rel   string `json:"rel"`
	Date  string `json:"date,omitempty"`
	Emoji string `json:"emoji,omitempty"`
	Title string `json:"title,omitempty"`
}

type Group struct {
	Atoll      int      `json:"atoll"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Summary    string   `json:"summary,omitempty"`
	Icon       string   `json:"icon,omitempty"`
	Owner      string   `json:"owner"`
	Visibility string   `json:"visibility"`
	Join       string   `json:"join"`
	Members    []string `json:"members,omitempty"`
}

// Follows is one page of who follows a person or whom they follow.
type Follows struct {
	// How many there are altogether, also when they are not listed.
	Total   int      `json:"total"`
	Items   []Follow `json:"items,omitempty"`
	NextURL string   `json:"next_url,omitempty"`
}

type Follow struct {
	// The other person: the follower, or whom the person follows.
	Domain string `json:"domain"`
	// The item, on the follower's domain, that says so.
	URL  string `json:"url"`
	Date string `json:"date,omitempty"`
}

// Meta returns the item's extension object, never nil.
func (i *Item) Meta() ItemMeta {
	if i.Atoll == nil {
		return ItemMeta{}
	}
	return *i.Atoll
}

// Restricted reports whether the item is not for everyone. A visibility from a
// later version of the protocol counts as restricted, so that nothing is taken
// for public by mistake.
func (m ItemMeta) Restricted() bool {
	return m.Visibility != "" && m.Visibility != VisibilityPublic
}

func FormatTime(ms int64) string {
	if ms == 0 {
		return ""
	}
	// Millisecond precision keeps items published within the same second in order.
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

func ParseTime(s string) int64 {
	if s == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// HostOf returns the lowercased host of a URL, with its port if it has one,
// or "" when the URL is not an absolute http(s) URL.
func HostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return strings.ToLower(u.Host)
}
