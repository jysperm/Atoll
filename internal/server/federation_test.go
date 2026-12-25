package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

var ctx = context.Background()

func readJSON[T any](t *testing.T, res *http.Response) T {
	t.Helper()
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answered %d: %s", res.StatusCode, body)
	}
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func readFeed(t *testing.T, res *http.Response) wire.Feed {
	t.Helper()
	return readJSON[wire.Feed](t, res)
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
	must[*app.Connection](t)(alice.app.Follow(ctx, "carol.test", new(false)))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(true)))

	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello world"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "for people I follow", Audience: "following"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "just for bob", Audience: "direct", To: []string{"bob.test"}}))
	w.settle()

	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}),
		[]string{"hello world", "just for bob"}, []string{"for people I follow"})
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}),
		[]string{"hello world", "for people I follow"}, []string{"just for bob"})

	// An anonymous reader gets an ordinary JSON Feed with public content only.
	feed := readFeed(t, w.fetch("GET", "https://alice.test/feed.json", "", ""))
	if feed.Version != wire.JSONFeedVersion || feed.Title == "" {
		t.Errorf("not a JSON Feed: %+v", feed)
	}
	wantTexts(t, feedTexts(feed), []string{"hello world"}, []string{"for people I follow", "just for bob"})

	// Bob followed openly; Carol followed silently.
	followers := must[[]app.Connection](t)(alice.app.Followers(ctx))
	if len(followers) != 1 || followers[0].Domain != "bob.test" {
		t.Errorf("followers = %+v, want only bob", followers)
	}
	notes := must[*app.NotificationList](t)(alice.app.Notifications(ctx, "", 0))
	if len(notes.Notifications) != 1 || notes.Notifications[0].Kind != "follow" {
		t.Errorf("notifications = %+v, want one follow", notes.Notifications)
	}

	// Alice's list follows when Bob stops.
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
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "first draft"}))
	keep := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "staying"}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"first draft", "staying"}, nil)

	edited := "second draft"
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: post.URL, Content: &edited}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"second draft", "staying"}, []string{"first draft"})

	check(t, alice.app.DeletePost(ctx, post.URL))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"staying"}, []string{"second draft"})

	// The deleted item stays as a marker without its content, and is left
	// out of what a plain feed reader gets.
	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	if !item.Meta().Deleted || item.ContentHTML != "" {
		t.Errorf("deleted item = %+v, want a bare marker", item)
	}
	plain := readFeed(t, w.fetch("GET", "https://alice.test/feed.json", "", ""))
	if len(plain.Items) != 1 || plain.Items[0].URL != keep.URL || !strings.HasSuffix(keep.URL, "/posts/"+plain.Items[0].ID) {
		t.Errorf("plain feed has %d items, want only the surviving one", len(plain.Items))
	}
}

func TestReplyReactionAndModeration(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "the reef is beautiful"}))
	w.settle()

	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{
		Content: "it really is", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	react(t, bob, post.URL, "❤️", true)
	react(t, bob, post.URL, "🔥", true) // there is one reaction per person
	w.settle()

	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if thread.Post.Counts == nil || thread.Post.Counts.Replies != 1 || reactionText(thread.Post) != "🔥1" {
		t.Errorf("counts = %+v, want 1 reply and one 🔥", thread.Post.Counts)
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
	for _, n := range must[*app.NotificationList](t)(alice.app.Notifications(ctx, "", 0)).Notifications {
		kinds[n.Kind] = true
	}
	if !kinds["reply"] || !kinds["reaction"] {
		t.Errorf("alice was notified of %v, want reply and reaction", kinds)
	}

	// A third party sees the reply list as links, and reads the reply from Bob.
	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	replies := item.Meta().Replies
	found := false
	for _, r := range replies {
		if r.URL == reply.URL && r.Rel == "reply" {
			found = true
		}
	}
	if !found {
		t.Errorf("reply list = %+v, want a link to %s", replies, reply.URL)
	}
	carolView := must[*app.Thread](t)(carol.app.Thread(ctx, post.URL))
	if len(carolView.Replies) == 0 || carolView.Replies[0].Post == nil {
		t.Errorf("carol cannot read the replies: %+v", carolView.Replies)
	}
	// The feed lists the same for the item as fetching it alone does.
	listing := readFeed(t, w.fetch("GET", "https://alice.test/feed.json", "", ""))
	if !reflect.DeepEqual(listing.Items[0].Meta().Replies, replies) {
		t.Errorf("the feed lists %+v, the item alone %+v", listing.Items[0].Meta().Replies, replies)
	}

	// Alice hides the reply: it leaves the list others are shown.
	check(t, alice.app.ModerateMention(ctx, replyEntry.MentionID, "hide"))
	item = readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	for _, r := range item.Meta().Replies {
		if r.URL == reply.URL {
			t.Error("a hidden reply is still listed")
		}
	}
	check(t, alice.app.ModerateMention(ctx, replyEntry.MentionID, "show"))

	// Bob takes back the reaction and deletes the reply; Alice's side follows.
	react(t, bob, post.URL, "", false)
	check(t, bob.app.DeletePost(ctx, reply.URL))
	w.settle()
	thread = must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if len(thread.Replies) != 0 {
		t.Errorf("replies after bob deleted his = %+v", thread.Replies)
	}
	if thread.Post.Counts != nil {
		t.Errorf("counts after bob took everything back = %+v", thread.Post.Counts)
	}
	for _, n := range must[*app.NotificationList](t)(alice.app.Notifications(ctx, "", 0)).Notifications {
		if n.Kind == "reaction" {
			t.Error("the notification about reactions outlived them")
		}
	}
}

func TestReplyKeepsToTheSameCircle(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	private := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "between us", Audience: "direct", To: []string{"bob.test"}}))
	w.settle()

	// Bob replies without choosing an audience: the reply goes to Alice alone.
	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{
		Content: "understood", Refs: []wire.Ref{{Rel: "reply", URL: private.URL}}}))
	if reply.Audience.Kind != "direct" || len(reply.Audience.To) != 1 || reply.Audience.To[0] != "alice.test" {
		t.Fatalf("reply audience = %+v, want direct to alice", reply.Audience)
	}
	w.settle()

	thread := must[*app.Thread](t)(alice.app.Thread(ctx, private.URL))
	if len(thread.Replies) != 1 || thread.Replies[0].Post == nil {
		t.Fatalf("alice does not see bob's private reply: %+v", thread.Replies)
	}
	// Nobody else learns of the restricted item or the reply.
	for _, target := range []string{private.URL, reply.URL} {
		res := w.fetch("GET", byID(target), "", "")
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("anonymous fetch of %s answered %d, want 404", target, res.StatusCode)
		}
	}
	if _, err := w.get("carol").app.Thread(ctx, private.URL); err == nil {
		t.Error("carol could load an item addressed to bob")
	}
}

func TestIncrementalSyncPaging(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(true)))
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

	// Long items make for shorter pages, so no response grows without bound.
	for range 8 {
		must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: strings.Repeat("long ", 39_000)}))
	}
	long := 0
	for next := "https://alice.test/feed.json"; next != ""; {
		feed := readFeed(t, w.fetch("GET", next, "", ""))
		if n := len(feed.Items); n == 8 {
			t.Error("eight very long posts came in one page")
		}
		for _, text := range feedTexts(feed) {
			if len(text) > 1000 {
				long++
			}
		}
		next = feed.NextURL
	}
	if long != 8 {
		t.Errorf("read %d of the 8 long posts", long)
	}

	res := w.fetch("GET", "https://alice.test/feed.json?since=c999999", "", "")
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("a since that is not a time answered %d, want 400", res.StatusCode)
	}
}

// History an agent imports is old by its publication date and new to everyone
// who already follows.
func TestImportedHistoryReachesFollowers(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(true)))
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
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "for friends", Audience: "following"}))
	w.settle()
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), nil, []string{"for friends"})

	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"for friends"}, nil)
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}), nil, []string{"for friends"})
}

func TestSpoofedItemsAreDropped(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	victim := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "genuine"}))
	_, victimID, _ := strings.Cut(victim.URL, "/posts/")

	// Mallory runs something that looks like an instance and serves a feed
	// with one item of her own and two claiming to be Alice's: by URL, and by
	// an id that Alice's item has too.
	forged := "forged by mallory"
	own := "mallory's own\n\n<script>alert(1)</script><img src=x onerror=alert(2)>"
	w.hosts["mallory.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/atoll":
			json.NewEncoder(rw).Encode(wire.Instance{Atoll: wire.Version, Domain: "mallory.test", Name: "Mallory"})
		case "/feed.json":
			json.NewEncoder(rw).Encode(wire.Feed{Version: wire.JSONFeedVersion, Title: "Mallory", Items: []wire.Item{
				{ID: victim.URL, ContentText: &forged, DatePublished: "2026-12-12T08:00:00Z"},
				{ID: victimID, URL: victim.URL, ContentText: &own, DatePublished: "2099-01-01T00:00:00Z"},
			}})
		default:
			http.NotFound(rw, r)
		}
	})
	must[*app.Connection](t)(bob.app.Follow(ctx, "mallory.test", new(true)))
	w.settle()

	tl := must[*app.Timeline](t)(bob.app.Timeline(ctx, app.TimelineQuery{View: "chronological"}))
	if len(tl.Entries) != 1 {
		t.Fatalf("bob has %d items from mallory, want only her own", len(tl.Entries))
	}
	p := tl.Entries[0].Post
	if p.URL != "https://mallory.test/posts/"+victimID {
		t.Errorf("mallory's item is known as %s", p.URL)
	}
	if p.Author.Domain != "mallory.test" || strings.Contains(p.HTML, "script") || strings.Contains(p.HTML, "onerror") {
		t.Errorf("item not attributed or not sanitized: %+v", p)
	}
	// A date in the future must not pin the item above everything else.
	if p.PublishedAt > wire.FormatTime(w.clock().UnixMilli()) {
		t.Errorf("published_at = %s is in the future", p.PublishedAt)
	}
	if thread := must[*app.Thread](t)(bob.app.Thread(ctx, victim.URL)); thread.Post.Content != "genuine" || thread.Post.Author.Domain != "alice.test" {
		t.Errorf("alice's item = %+v", thread.Post)
	}
}

func TestSignaturesAreEnforced(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "secret", Audience: "direct", To: []string{"bob.test"}}))

	// A signature that does not verify is refused outright, not treated as anonymous.
	req, _ := http.NewRequest("GET", "https://alice.test/feed.json", nil)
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
	res = w.fetch("POST", "https://alice.test/webmention", "application/x-www-form-urlencoded",
		url.Values{"source": {"https://bob.test/posts/x"}, "target": {"https://alice.test/posts/nope"}}.Encode())
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("a webmention for a missing target answered %d, want 400", res.StatusCode)
	}
}

func TestMediaNeedsOnlyItsAddress(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	png := "\x89PNG\r\n\x1a\n rest of the file"
	media := must[*app.Media](t)(alice.app.SaveMedia(ctx, strings.NewReader(png), ""))
	status := func() int { return w.fetch("GET", media.URL, "", "").StatusCode }

	if got := status(); got != http.StatusNotFound {
		t.Errorf("an upload not posted yet answered %d, want 404", got)
	}
	if f := must[*app.MediaFile](t)(alice.app.OpenMedia(ctx, media.URL[strings.LastIndex(media.URL, "/")+1:], true)); !f.Private {
		t.Error("an upload not posted yet may be kept by shared caches")
	}
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "look", Audience: "direct", To: []string{"bob.test"}, Media: []string{media.ID}}))
	if got := status(); got != http.StatusOK {
		t.Errorf("media of a restricted post answered %d, want 200", got)
	}
	check(t, alice.app.DeletePost(ctx, post.URL))
	if got := status(); got != http.StatusNotFound {
		t.Errorf("media of a deleted post answered %d, want 404", got)
	}
}

// Feed readers that do not know Atoll show only content_html, so media the
// text does not show already is added to it.
func TestFeedReadersSeeMedia(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	png := "\x89PNG\r\n\x1a\n rest of the file"
	shown := must[*app.Media](t)(alice.app.SaveMedia(ctx, strings.NewReader(png), "in the text"))
	added := must[*app.Media](t)(alice.app.SaveMedia(ctx, strings.NewReader(png), `a "quoted" view`))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "look ![in the text](" + shown.URL + ")", Audience: "public", Media: []string{shown.ID, added.ID}}))

	got := readFeed(t, w.fetch("GET", "https://alice.test/feed.json", "", "")).Items[0].ContentHTML
	if n := strings.Count(got, shown.URL); n != 1 {
		t.Errorf("media in the text appears %d times in %s, want once", n, got)
	}
	if want := `<img src="` + added.URL + `" alt="a &#34;quoted&#34; view">`; !strings.Contains(got, want) {
		t.Errorf("content_html %s lacks %s", got, want)
	}
}

// Deleting hides a post from everyone, its author's interface included, but
// the instance keeps what was written and what came in reply.
func TestDeletedPostIsKeptButShownToNobody(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	root := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "the root"}))
	w.advance(time.Minute)
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Title: "A title", Content: "the secret",
		Refs: []wire.Ref{{Rel: "reply", URL: root.URL}}}))
	w.settle()
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "an answer", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	must[*app.OwnReaction](t)(bob.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: "🔥", Public: true}))
	w.settle()
	if got := must[*app.Post](t)(alice.app.OwnPost(ctx, post.URL)).Counts; got == nil || got.Replies != 1 || len(got.Reactions) != 1 {
		t.Fatalf("counts before the deletion = %+v", got)
	}
	check(t, alice.app.DeletePost(ctx, post.URL))
	w.settle()

	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if p := thread.Post; !p.Deleted || p.Title != "" || p.Content != "" || p.Refs != nil || p.Counts != nil || len(thread.Replies) != 0 {
		t.Errorf("alice sees %+v with %d replies, want a bare marker", p, len(thread.Replies))
	}
	for _, list := range [][]app.Reactor{
		must[[]app.Reactor](t)(alice.app.Reactors(ctx, post.URL)),
		must[[]app.Reactor](t)(alice.app.PublicReactors(ctx, post.URL)),
	} {
		if len(list) != 0 {
			t.Errorf("reactions to a deleted post are still listed: %+v", list)
		}
	}
	for _, requester := range []string{"", "bob.test"} {
		for _, since := range []string{"", "2020-01-01T00:00:00Z"} {
			feed := must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{Requester: requester, Since: since}))
			raw := must[[]byte](t)(json.Marshal(feed))
			for _, s := range []string{"the secret", "A title", "bob.test", "🔥"} {
				if strings.Contains(string(raw), s) {
					t.Errorf("the feed for %q since %q has %q", requester, since, s)
				}
			}
		}
	}
	tl := must[*app.Timeline](t)(alice.app.Timeline(ctx, app.TimelineQuery{}))
	raw := must[[]byte](t)(json.Marshal(tl))
	if strings.Contains(string(raw), "the secret") {
		t.Errorf("the timeline has the deleted post: %s", raw)
	}

	var content string
	var refs, mentions int
	check(t, alice.app.DB().QueryRow(`
		SELECT i.content, (SELECT COUNT(*) FROM item_refs WHERE item_id = i.id), (SELECT COUNT(*) FROM mentions WHERE target = ?)
		FROM items i WHERE i.deleted_at IS NOT NULL`, post.URL).Scan(&content, &refs, &mentions))
	if content != "the secret" || refs != 1 || mentions != 2 {
		t.Errorf("kept content %q, %d references, %d mentions", content, refs, mentions)
	}
}

func TestAssistedMarkTravelsWithThePost(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))

	named := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "drafted together", AssistedBy: "  Claude\nOpus 5.5 "}))
	unnamed := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "from a script", Assisted: true}))
	plain := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "by hand"}))
	w.settle()

	item := readJSON[wire.Item](t, w.fetch("GET", byID(named.URL), "", ""))
	if a := item.Meta().Assisted; a == nil || a.By != "Claude Opus 5.5" {
		t.Errorf("assisted in the item = %+v, want by Claude Opus 5.5", a)
	}
	seen := func(url string) (bool, string) {
		t.Helper()
		th := must[*app.Thread](t)(bob.app.Thread(ctx, url))
		return th.Post.Assisted, th.Post.AssistedBy
	}
	for _, c := range []struct {
		url  string
		mark bool
		by   string
	}{{named.URL, true, "Claude Opus 5.5"}, {unnamed.URL, true, ""}, {plain.URL, false, ""}} {
		if mark, by := seen(c.url); mark != c.mark || by != c.by {
			t.Errorf("bob sees %s as assisted %v by %q, want %v by %q", c.url, mark, by, c.mark, c.by)
		}
	}

	// Taking the mark off is an edit like any other.
	must[*app.Post](t)(alice.app.UpdatePost(ctx, app.PostUpdate{URL: named.URL, Assisted: new(false)}))
	w.settle()
	if mark, by := seen(named.URL); mark || by != "" {
		t.Errorf("after removing the mark bob sees assisted %v by %q", mark, by)
	}

	if _, err := alice.app.CreatePost(ctx, app.PostInput{Content: "x", AssistedBy: strings.Repeat("a", 65)}); err == nil {
		t.Error("a name of 65 characters was accepted")
	}
}

// A reply to the owner's own reply is shown under both posts, and hiding it
// takes it from both.
func TestHiddenReplyIsHiddenEverywhere(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	reply := func(in *instance, to *app.Post, text string) *app.Post {
		return must[*app.Post](t)(in.app.CreatePost(ctx, app.PostInput{Content: text, Refs: []wire.Ref{{Rel: wire.RelReply, URL: to.URL}}}))
	}
	parent := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "parent"}))
	own := reply(alice, parent, "my addition")
	w.settle()
	reply(bob, own, "rude words")
	reply(bob, own, "kind words")
	w.settle()

	shown := func(want bool) {
		t.Helper()
		for _, post := range []*app.Post{own, parent} {
			page, _ := io.ReadAll(w.fetch("GET", post.URL, "", "").Body)
			api := string(must[[]byte](t)(json.Marshal(must[*app.Thread](t)(alice.app.PublicThread(ctx, post.URL)))))
			if strings.Contains(string(page), "rude words") != want || strings.Contains(api, "rude words") != want {
				t.Errorf("under %q the reply is on the page: %v, in the API: %v, want %v", post.Content,
					strings.Contains(string(page), "rude words"), strings.Contains(api, "rude words"), want)
			}
			if !strings.Contains(string(page), "kind words") {
				t.Errorf("under %q the other reply is gone", post.Content)
			}
		}
	}
	shown(true)
	var id int64
	for _, r := range must[*app.Thread](t)(alice.app.Thread(ctx, own.URL)).Replies {
		if r.Post != nil && r.Post.Content == "rude words" {
			id = r.MentionID
		}
	}
	check(t, alice.app.ModerateMention(ctx, id, "hide"))
	shown(false)
	check(t, alice.app.ModerateMention(ctx, id, "show"))
	shown(true)
}

// What someone hides under their own reply is not shown there by others either.
func TestReplyHiddenByItsTargetsAuthor(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	must[*app.Connection](t)(alice.app.Follow(ctx, "carol.test", new(false)))
	reply := func(in *instance, to *app.Post, text string) *app.Post {
		return must[*app.Post](t)(in.app.CreatePost(ctx, app.PostInput{Content: text, Refs: []wire.Ref{{Rel: wire.RelReply, URL: to.URL}}}))
	}
	parent := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "parent"}))
	w.settle()
	bobs := reply(bob, parent, "bob's reply")
	w.settle()
	reply(carol, bobs, "rude words")
	reply(alice, bobs, "thanks, bob")
	w.settle()

	shown := func(want bool) {
		t.Helper()
		page, _ := io.ReadAll(w.fetch("GET", parent.URL, "", "").Body)
		for text, want := range map[string]bool{"rude words": want, "thanks, bob": true} {
			if got := strings.Contains(string(page), text); got != want {
				t.Errorf("a visitor sees %q: %v, want %v", text, got, want)
			}
		}
	}
	shown(true)
	var id int64
	for _, r := range must[*app.Thread](t)(bob.app.Thread(ctx, bobs.URL)).Replies {
		if r.Post != nil && r.Post.Content == "rude words" {
			id = r.MentionID
		}
	}
	check(t, bob.app.ModerateMention(ctx, id, "hide"))
	w.settle()
	shown(false)
	check(t, bob.app.ModerateMention(ctx, id, "show"))
	w.settle()
	shown(true)
}
