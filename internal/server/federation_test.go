package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

var ctx = context.Background()

func readFeed(t *testing.T, res *http.Response) wire.Feed {
	t.Helper()
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("feed answered %d: %s", res.StatusCode, body)
	}
	var feed wire.Feed
	if err := json.NewDecoder(res.Body).Decode(&feed); err != nil {
		t.Fatal(err)
	}
	return feed
}

func feedTexts(feed wire.Feed) []string {
	var out []string
	for _, item := range feed.Items {
		if item.ContentText != nil {
			out = append(out, *item.ContentText)
		}
	}
	return out
}

func TestFollowAndVisibility(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")

	// Alice follows Carol, so Carol is among "people Alice follows".
	must[*app.Connection](t)(alice.app.Follow(ctx, "carol.test", false))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", false))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", true))

	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello world"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "for people I follow", Audience: "following"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "just for bob", Audience: "direct", To: []string{"bob.test"}}))
	w.settle()

	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}),
		[]string{"hello world", "just for bob"}, []string{"for people I follow"})
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}),
		[]string{"hello world", "for people I follow"}, []string{"just for bob"})

	// An anonymous reader gets an ordinary JSON Feed with public content only.
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed", "", ""))
	if feed.Version != wire.JSONFeedVersion || feed.Title == "" {
		t.Errorf("not a JSON Feed: %+v", feed)
	}
	wantTexts(t, feedTexts(feed), []string{"hello world"}, []string{"for people I follow", "just for bob"})

	// Bob announced his follow; Carol followed silently.
	followers := must[[]app.Connection](t)(alice.app.Followers(ctx))
	if len(followers) != 1 || followers[0].Domain != "bob.test" {
		t.Errorf("followers = %+v, want only bob", followers)
	}
	notes := must[*app.NotificationList](t)(alice.app.Notifications(ctx, 0, 0))
	if len(notes.Notifications) != 1 || notes.Notifications[0].Kind != "follow" {
		t.Errorf("notifications = %+v, want one follow", notes.Notifications)
	}

	// Unfollowing is a new message, and Alice's list follows it.
	check(t, bob.app.Unfollow(ctx, "alice.test"))
	w.settle()
	if followers := must[[]app.Connection](t)(alice.app.Followers(ctx)); len(followers) != 0 {
		t.Errorf("followers after unfollow = %+v", followers)
	}
	if texts := timelineTexts(t, bob, app.TimelineQuery{}); len(texts) != 0 {
		t.Errorf("bob still has %q after unfollowing", texts)
	}
}

func TestEditAndDeletePropagate(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", false))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "first draft"}))
	keep := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "staying"}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"first draft", "staying"}, nil)

	edited := "second draft"
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{ID: post.ID, Content: &edited}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"second draft", "staying"}, []string{"first draft"})

	check(t, alice.app.DeletePost(ctx, post.ID))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"staying"}, []string{"second draft"})

	// The deleted item stays as a marker with its content erased, and is left
	// out of what a plain feed reader gets.
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?id="+url.QueryEscape(post.ID), "", ""))
	if len(feed.Items) != 1 || !feed.Items[0].Meta().Deleted || feed.Items[0].ContentHTML != "" {
		t.Errorf("deleted item = %+v, want a bare marker", feed.Items)
	}
	plain := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed", "", ""))
	if len(plain.Items) != 1 || plain.Items[0].ID != keep.ID {
		t.Errorf("plain feed has %d items, want only the surviving one", len(plain.Items))
	}
}

func TestReplyLikeAndModeration(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", false))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "the reef is beautiful"}))
	w.settle()

	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{
		Content: "it really is", Refs: []wire.Ref{{Rel: "reply", URL: post.ID}}}))
	check(t, bob.app.React(ctx, "like", post.ID, true))
	check(t, bob.app.React(ctx, "like", post.ID, true)) // liking twice is liking once
	w.settle()

	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.ID))
	if thread.Post.Counts == nil || thread.Post.Counts.Replies != 1 || thread.Post.Counts.Likes != 1 {
		t.Errorf("counts = %+v, want 1 reply and 1 like", thread.Post.Counts)
	}
	var replyEntry *app.ThreadReply
	for i := range thread.Replies {
		if thread.Replies[i].Rel == "reply" {
			replyEntry = &thread.Replies[i]
		}
	}
	if replyEntry == nil || replyEntry.Post == nil || replyEntry.Post.Content != "it really is" {
		t.Fatalf("alice's thread does not show bob's reply: %+v", thread.Replies)
	}
	kinds := map[string]bool{}
	for _, n := range must[*app.NotificationList](t)(alice.app.Notifications(ctx, 0, 0)).Notifications {
		kinds[n.Kind] = true
	}
	if !kinds["reply"] || !kinds["like"] {
		t.Errorf("alice was notified of %v, want reply and like", kinds)
	}

	// A third party sees the reply list as links, and reads the reply from Bob.
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?id="+url.QueryEscape(post.ID), "", ""))
	replies := feed.Items[0].Meta().Replies
	found := false
	for _, r := range replies {
		if r.URL == reply.ID && r.Rel == "reply" {
			found = true
		}
	}
	if !found {
		t.Errorf("reply list = %+v, want a link to %s", replies, reply.ID)
	}
	carolView := must[*app.Thread](t)(carol.app.Thread(ctx, post.ID))
	if len(carolView.Replies) == 0 || carolView.Replies[0].Post == nil {
		t.Errorf("carol cannot read the replies: %+v", carolView.Replies)
	}
	// Feed listings carry no reply list, so a new reply is not a change to the item.
	listing := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed", "", ""))
	if len(listing.Items[0].Meta().Replies) != 0 {
		t.Error("a feed listing should not carry reply lists")
	}

	// Alice hides the reply: it leaves the list others are shown.
	check(t, alice.app.ModerateMention(ctx, replyEntry.MentionID, "hide"))
	feed = readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?id="+url.QueryEscape(post.ID), "", ""))
	for _, r := range feed.Items[0].Meta().Replies {
		if r.URL == reply.ID {
			t.Error("a hidden reply is still listed")
		}
	}
	check(t, alice.app.ModerateMention(ctx, replyEntry.MentionID, "show"))

	// Bob takes back the like and deletes the reply; Alice's side follows.
	check(t, bob.app.React(ctx, "like", post.ID, false))
	check(t, bob.app.DeletePost(ctx, reply.ID))
	w.settle()
	thread = must[*app.Thread](t)(alice.app.Thread(ctx, post.ID))
	if len(thread.Replies) != 0 {
		t.Errorf("replies after bob deleted his = %+v", thread.Replies)
	}
}

func TestReplyKeepsToTheSameCircle(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", false))

	private := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "between us", Audience: "direct", To: []string{"bob.test"}}))
	w.settle()

	// Bob replies without choosing an audience: the reply goes to Alice alone.
	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{
		Content: "understood", Refs: []wire.Ref{{Rel: "reply", URL: private.ID}}}))
	if reply.Audience.Kind != "direct" || len(reply.Audience.To) != 1 || reply.Audience.To[0] != "alice.test" {
		t.Fatalf("reply audience = %+v, want direct to alice", reply.Audience)
	}
	w.settle()

	thread := must[*app.Thread](t)(alice.app.Thread(ctx, private.ID))
	if len(thread.Replies) != 1 || thread.Replies[0].Post == nil {
		t.Fatalf("alice does not see bob's private reply: %+v", thread.Replies)
	}
	// Nobody else learns of the restricted item or the reply.
	for _, target := range []string{private.ID, reply.ID} {
		host := "alice.test"
		if strings.Contains(target, "bob.test") {
			host = "bob.test"
		}
		res := w.fetch("GET", "https://"+host+"/atoll/feed?id="+url.QueryEscape(target), "", "")
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("anonymous fetch of %s answered %d, want 404", target, res.StatusCode)
		}
	}
	if _, err := w.get("carol").app.Thread(ctx, private.ID); err == nil {
		t.Error("carol could load an item addressed to bob")
	}
}

func TestIncrementalSyncPaging(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", true))
	w.settle()

	// More changes than fit in one response.
	for i := range 120 {
		must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "post " + string(rune('a'+i%26)) + string(rune('0'+i/26))}))
	}
	w.settle()
	tl := must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological", Limit: 100}))
	count := len(tl.Entries)
	for tl.Next != "" {
		tl = must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological", Limit: 100, Before: tl.Next}))
		count += len(tl.Entries)
	}
	if count != 120 {
		t.Errorf("bob has %d of alice's 120 posts", count)
	}

	res := w.fetch("GET", "https://alice.test/atoll/feed?since=c999999", "", "")
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("a since that is not a time answered %d, want 400", res.StatusCode)
	}
}

// History an agent imports is old by its publication date and new to everyone
// who already follows.
func TestImportedHistoryReachesFollowers(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", true))
	w.settle()
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "from 2019", PublishedAt: "2019-05-01T12:00:00Z"}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"from 2019"}, nil)
}

// Content for "people I follow" is open to whoever is followed now, also what
// was posted before.
func TestPeopleFollowedLaterGetEarlierContent(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", false))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", false))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "for friends", Audience: "following"}))
	w.settle()
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), nil, []string{"for friends"})

	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", false))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"for friends"}, nil)
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}), nil, []string{"for friends"})
}

func TestSpoofedItemsAreDropped(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	victim := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "genuine"}))

	// Mallory runs something that looks like an instance and serves a feed
	// with one item of her own and one claiming to be Alice's.
	forged := "forged by mallory"
	own := "mallory's own\n\n<script>alert(1)</script><img src=x onerror=alert(2)>"
	w.hosts["mallory.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case wire.PathInstance:
			json.NewEncoder(rw).Encode(wire.Instance{Atoll: wire.Version, Domain: "mallory.test", Name: "Mallory"})
		case wire.PathFeed:
			json.NewEncoder(rw).Encode(wire.Feed{Version: wire.JSONFeedVersion, Title: "Mallory", Items: []wire.Item{
				{ID: victim.ID, ContentText: &forged, DatePublished: "2026-12-12T08:00:00Z"},
				{ID: "https://mallory.test/p/1", ContentText: &own, DatePublished: "2099-01-01T00:00:00Z"},
			}})
		default:
			http.NotFound(rw, r)
		}
	})
	must[*app.Connection](t)(bob.app.Follow(ctx, "mallory.test", true))
	w.settle()

	tl := must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological"}))
	if len(tl.Entries) != 1 {
		t.Fatalf("bob has %d items from mallory, want only her own", len(tl.Entries))
	}
	p := tl.Entries[0].Post
	if p.Author.Domain != "mallory.test" || strings.Contains(p.HTML, "script") || strings.Contains(p.HTML, "onerror") {
		t.Errorf("item not attributed or not sanitized: %+v", p)
	}
	// A date in the future must not pin the item above everything else.
	if p.PublishedAt > wire.FormatTime(w.clock().UnixMilli()) {
		t.Errorf("published_at = %s is in the future", p.PublishedAt)
	}
}

func TestSignaturesAreEnforced(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "secret", Audience: "direct", To: []string{"bob.test"}}))

	// A signature that does not verify is refused outright, not treated as anonymous.
	req, _ := http.NewRequest("GET", "https://alice.test/atoll/feed", nil)
	req.Header.Set("Signature-Agent", `sig="https://bob.test/.well-known/http-message-signatures-directory"`)
	req.Header.Set("Signature-Input", `sig=("@method" "@target-uri" "signature-agent";key="sig");created=1;expires=2;keyid="nope";tag="web-bot-auth"`)
	req.Header.Set("Signature", `sig=:AAAA:`)
	res, err := w.RoundTrip(req)
	check(t, err)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a bad signature answered %d, want 401", res.StatusCode)
	}

	// A Webmention claiming to be from Bob but unsigned is handled as one
	// from outside Atoll, which cannot refer to restricted content at all.
	res = w.fetch("POST", "https://alice.test/atoll/webmention", "application/x-www-form-urlencoded",
		url.Values{"source": {"https://bob.test/p/x"}, "target": {"https://alice.test/p/nope"}}.Encode())
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("a webmention for a missing target answered %d, want 400", res.StatusCode)
	}
}

func TestReposts(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", true))
	must[*app.Connection](t)(carol.app.Follow(ctx, "bob.test", true))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "worth passing on"}))
	check(t, bob.app.React(ctx, "repost", post.ID, true))
	w.settle()

	// Bob's followers get the repost as an entry that points at the original.
	tl := must[*app.Timeline](t)(carol.app.Timeline(ctx, app.TimelineQuery{View: "chronological"}))
	if len(tl.Entries) != 1 || len(tl.Entries[0].Post.Refs) != 1 || tl.Entries[0].Post.Refs[0] != (wire.Ref{Rel: "repost", URL: post.ID}) {
		t.Fatalf("carol's timeline = %+v, want bob's repost", tl.Entries)
	}
	original := must[*app.Thread](t)(carol.app.Thread(ctx, post.ID))
	if original.Post.Content != "worth passing on" {
		t.Errorf("carol cannot read the reposted item: %+v", original.Post)
	}

	// Alice is told, and is not shown her own post a second time.
	if texts := timelineTexts(t, alice, app.TimelineQuery{}); len(texts) != 1 {
		t.Errorf("alice's timeline has %d entries, want only her own post: %q", len(texts), texts)
	}
	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.ID))
	if thread.Post.Counts == nil || thread.Post.Counts.Reposts != 1 {
		t.Errorf("counts = %+v, want one repost", thread.Post.Counts)
	}
}
