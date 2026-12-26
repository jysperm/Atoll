package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func react(t *testing.T, in *instance, id, emoji string, public bool) {
	t.Helper()
	must[*app.OwnReaction](t)(in.app.React(ctx, app.ReactInput{URL: id, Emoji: emoji, Public: public}))
}

// reactionText is what an item's public reactions come to, such as "🔥2 👍1".
func reactionText(p *app.Post) string {
	if p.Counts == nil {
		return ""
	}
	var parts []string
	for _, r := range p.Counts.Reactions {
		parts = append(parts, r.Emoji+strconv.Itoa(r.Count))
	}
	return strings.Join(parts, " ")
}

func timelinePost(t *testing.T, in *instance, id string) *app.ListedPost {
	t.Helper()
	for _, e := range must[*app.Timeline](t)(in.app.Timeline(ctx, app.TimelineQuery{View: "chronological"})).Entries {
		if e.Post.URL == id {
			return e.Post
		}
	}
	return nil
}

func follow(t *testing.T, w *world, pairs ...string) {
	t.Helper()
	for _, pair := range pairs {
		who, whom, _ := strings.Cut(pair, ">")
		must[*app.Connection](t)(w.get(who).app.Follow(ctx, whom+".test", new(true)))
	}
	w.settle()
}

func TestReactionsArePrivateUntilMadePublic(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	follow(t, w, "bob>alice", "carol>bob", "dave>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "worth passing on"}))
	w.settle()

	react(t, bob, post.URL, "🤗", false)
	w.settle()
	w.settle() // well past the overlap of two pulls, so nothing arrives by chance

	// Alice alone knows.
	own := must[*app.Post](t)(alice.app.OwnPost(ctx, post.URL))
	if own.Counts == nil || own.Counts.Private != 1 || len(own.Counts.Reactions) != 0 {
		t.Errorf("alice's counts = %+v, want one private reaction", own.Counts)
	}
	list := must[[]app.Reactor](t)(alice.app.Reactors(ctx, post.URL))
	if len(list) != 1 || list[0].Person.Domain != "bob.test" || list[0].Emoji != "🤗" || !list[0].Private {
		t.Errorf("reactors = %+v, want bob's private one", list)
	}
	if got := reactionText(&timelinePost(t, dave, post.URL).Post); got != "" {
		t.Errorf("dave sees %q", got)
	}
	if timelinePost(t, carol, post.URL) != nil {
		t.Error("a private reaction brought the post to carol")
	}
	for _, host := range []string{"alice.test", "bob.test"} {
		feed := readFeed(t, w.fetch("GET", "https://"+host+"/feed.json?since=2020-01-01T00:00:00Z", "", ""))
		for _, item := range feed.Items {
			if item.Meta().Type == "reaction" {
				t.Errorf("%s shows the reaction to anyone: %+v", host, item)
			}
		}
	}
	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	if len(item.Meta().Replies) != 0 {
		t.Errorf("alice's instance lists %+v", item.Meta().Replies)
	}
	if mine := timelinePost(t, bob, post.URL).MyReaction; mine == nil || mine.Emoji != "🤗" || mine.Public {
		t.Errorf("bob's own reaction = %+v", mine)
	}

	react(t, bob, post.URL, "🤗", true)
	react(t, bob, post.URL, "💯", false) // another emoji does not make it private again
	w.settle()

	if got := reactionText(&timelinePost(t, dave, post.URL).Post); got != "💯1" {
		t.Errorf("dave sees %q, want one 💯", got)
	}
	surfaced := timelinePost(t, carol, post.URL)
	if surfaced == nil || len(surfaced.ReactedBy) != 1 || surfaced.ReactedBy[0].Person.Domain != "bob.test" || surfaced.ReactedBy[0].Emoji != "💯" {
		t.Fatalf("carol has %+v, want the post through bob's reaction", surfaced)
	}
	if timelinePost(t, dave, post.URL).ReactedBy != nil {
		t.Error("dave follows alice and needs no one to bring her post")
	}

	// Nothing in Bob's feed says that a reaction was taken back. Carol's
	// instance asks for it again when she looks at the timeline.
	react(t, bob, post.URL, "", false)
	w.settle()
	eventually(t, "the reaction is gone from carol's timeline", func() bool { return timelinePost(t, carol, post.URL) == nil })
	if reactionText(&timelinePost(t, dave, post.URL).Post) != "" {
		t.Error("the reaction was taken back but still shows")
	}
}

// A public reaction reaches no further than the item it is about.
func TestPublicReactionsKeepToTheCircle(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "alice>bob", "alice>carol", "bob>alice", "carol>alice", "dave>bob", "dave>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "for friends", Audience: "following"}))
	w.settle()
	react(t, bob, post.URL, "😡", true)
	w.settle()

	if got := reactionText(&timelinePost(t, carol, post.URL).Post); got != "😡1" {
		t.Errorf("carol sees %q, want bob's reaction", got)
	}
	list := must[[]app.Reactor](t)(carol.app.Reactors(ctx, post.URL))
	if len(list) != 1 || list[0].Person.Domain != "bob.test" {
		t.Errorf("carol is told of %+v", list)
	}
	dave := w.get("dave")
	if timelinePost(t, dave, post.URL) != nil {
		t.Error("dave got a post that is not for them")
	}
	feed := readFeed(t, w.fetch("GET", "https://bob.test/feed.json?since=2020-01-01T00:00:00Z", "", ""))
	if len(feed.Items) != 0 {
		t.Errorf("bob's feed tells anyone of %+v", feed.Items)
	}

	// Who has the link from Alice's list can check it with Bob.
	listed := must[*wire.Item](t)(alice.app.Item(ctx, strings.TrimPrefix(post.URL, "https://alice.test/posts/"), "carol.test")).Meta().Replies
	if len(listed) != 1 {
		t.Fatalf("alice lists %+v for carol, want bob's reaction", listed)
	}
	item := readJSON[wire.Item](t, w.fetch("GET", byID(listed[0].URL), "", ""))
	if refs := item.Meta().Refs; *item.ContentText != "😡" || len(refs) != 1 || refs[0].URL != post.URL {
		t.Errorf("bob's reaction = %+v", item)
	}
	react(t, bob, post.URL, "", false)
	if res := w.fetch("GET", byID(listed[0].URL), "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("a reaction taken back answered %d, want 404", res.StatusCode)
	}
	if feed := must[*wire.Feed](t)(bob.app.Feed(ctx, app.FeedQuery{Requester: "alice.test", Since: "2020-01-01T00:00:00Z"})); len(feed.Items) != 0 {
		t.Errorf("a reaction taken back is still in the feed: %+v", feed.Items)
	}
	// One that is private stays between Bob and Alice, whoever has the link.
	react(t, bob, post.URL, "🤔", false)
	private := must[*wire.Feed](t)(bob.app.Feed(ctx, app.FeedQuery{Requester: "alice.test", Since: "2020-01-01T00:00:00Z"})).Items
	if len(private) != 1 {
		t.Fatalf("alice gets %+v from bob, want the private reaction", private)
	}
	if res := w.fetch("GET", byID(private[0].URL), "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("a private reaction answered %d, want 404", res.StatusCode)
	}
}

// A new reply or reaction brings the item again, with its full list, though
// the item itself has not changed.
func TestFeedCarriesRepliesAndReactions(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "bob>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "an older post"}))
	for range 3 {
		w.settle()
	}

	// Bob does not follow Carol, so only Alice's instance can tell him.
	must[*app.Post](t)(carol.app.CreatePost(ctx, app.PostInput{Content: "a reply", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	react(t, carol, post.URL, "👀", true)
	w.settle()
	got := timelinePost(t, bob, post.URL)
	if got.Counts == nil || got.Counts.Replies != 1 || reactionText(&got.Post) != "👀1" {
		t.Errorf("bob sees %+v, want one reply and one 👀", got.Counts)
	}
	feed := readFeed(t, w.fetch("GET", "https://alice.test/feed.json?since="+url.QueryEscape(wire.FormatTime(w.clock().UnixMilli()-int64(90*60*1000))), "", ""))
	if len(feed.Items) != 1 || feed.Items[0].URL != post.URL || feed.Items[0].DateModified != "" {
		t.Fatalf("feed = %+v, want the unchanged item", feed)
	}
	list := feed.Items[0].Meta().Replies
	if len(list) != 2 || list[0].Rel != "reply" || list[1].Rel != "reaction" || list[1].Emoji != "👀" || wire.HostOf(list[1].URL) != "carol.test" {
		t.Errorf("listed = %+v, want carol's reply and her 👀", list)
	}
	// The list that came with the feed is enough to say who reacted.
	asked := len(w.requests)
	if who := must[[]app.Reactor](t)(bob.app.Reactors(ctx, post.URL)); len(who) != 1 || who[0].Person.Domain != "carol.test" {
		t.Errorf("reactors = %+v, want carol", who)
	}
	for _, r := range w.requests[asked:] {
		if strings.Contains(r, "alice.test") {
			t.Errorf("bob asked alice's instance again: %s", r)
		}
	}
}

func TestReactionsShareANotification(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	react(t, bob, post.URL, "👏", false)
	w.settle()
	check(t, alice.app.MarkNotificationsRead(ctx))

	react(t, bob, post.URL, "🎉", false)
	w.settle()
	if n := alice.app.UnreadNotifications(ctx); n != 0 {
		t.Errorf("changing the emoji made %d notifications unread", n)
	}

	react(t, carol, post.URL, "👎", true)
	w.settle()
	list := must[*app.NotificationList](t)(alice.app.Notifications(ctx, "", 0))
	if len(list.Notifications) != 1 || list.Unread != 1 {
		t.Fatalf("notifications = %+v, want a single unread one", list)
	}
	who := list.Notifications[0].Reactors
	if len(who) != 2 || who[0].Person.Domain != "carol.test" || who[0].Private || who[1].Emoji != "🎉" || !who[1].Private {
		t.Errorf("reactors = %+v, want carol's public one, then bob's private one", who)
	}
}

func TestReactionIsOneEmoji(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	for _, bad := range []string{"nice", "👍👍", "1", "👍 ok", "\u200d",
		"1\ufe0f", "a\u20e3", "1️⃣2️⃣", "‼️‼️", "ab‼", "👍1️⃣", "🏴\U000e0068\U000e0069\U000e007f", "👍\U000e0067\U000e007f"} {
		if _, err := bob.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, good := range []string{"❤️", "👍🏽", "👩‍💻", "🇵🇹",
		"1️⃣", "#️⃣", "‼️", "⁉️", "〰️", "〽️", "ℹ️", "↔️", "⤴️", "◾", "🙂‍↔️", "🏴‍☠️"} {
		react(t, bob, post.URL, good, false)
	}
}

func TestNoReactionToOwnPost(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	if _, err := alice.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: "👍"}); err == nil {
		t.Error("the owner reacted to their own post")
	}
}

// Nobody can be counted twice, whatever an instance claims.
func TestListedReactionsCountOncePerPerson(t *testing.T) {
	w := newWorld(t, "bob", "alice")
	w.get("alice")
	bob := w.get("bob")
	follow(t, w, "bob>alice")
	real := w.hosts["alice.test"]
	w.hosts["alice.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.json" {
			real.ServeHTTP(rw, r)
			return
		}
		rw.Write([]byte(`{"version": "https://jsonfeed.org/version/1.1", "title": "a", "items": [{"id": "1", "content_text": "popular",
			"_atoll": {"replies": [
				{"rel": "reaction", "emoji": "🔥", "url": "https://carol.test/posts/1"},
				{"rel": "reaction", "emoji": "🔥", "url": "https://carol.test/posts/2"},
				{"rel": "reaction", "emoji": "not an emoji", "url": "https://dave.test/posts/1"},
				{"rel": "reaction", "emoji": "🔥", "url": "nowhere"}]}}]}`))
	})
	w.settle()
	if got := reactionText(&timelinePost(t, bob, "https://alice.test/posts/1").Post); got != "🔥1" {
		t.Errorf("bob sees %q, want one 🔥", got)
	}
}

// Someone who takes a reaction back and reacts again counts once, also where
// the first one is still remembered.
func TestReactingAgainReplacesTheReaction(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "carol>bob")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "worth passing on"}))
	react(t, bob, post.URL, "🔥", true)
	w.settle()
	react(t, bob, post.URL, "", false)
	react(t, bob, post.URL, "👏", true)
	w.settle()
	got := timelinePost(t, carol, post.URL)
	if got == nil || len(got.ReactedBy) != 1 || got.ReactedBy[0].Emoji != "👏" {
		t.Errorf("carol has %+v, want bob's 👏 alone", got)
	}
}

// The Webmentions about a deletion can get lost. What is recorded is checked
// again when the author opens the post, but not at every opening.
func TestOpeningAPostChecksItsReplies(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "carol>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	react(t, bob, post.URL, "🔥", true)
	react(t, carol, post.URL, "👏", true)
	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "hi", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	w.settle()

	asked := func(domain string) (n int) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, r := range w.requests {
			if strings.HasPrefix(r, "GET "+domain+"/posts/") {
				n++
			}
		}
		return n
	}
	open := func() *app.Thread { return must[*app.Thread](t)(alice.app.Thread(ctx, post.URL)) }
	changes := func() int {
		since := wire.FormatTime(w.clock().UnixMilli())
		w.advance(time.Second)
		open()
		return len(must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{Since: since})).Items)
	}

	// Nothing changed: the post does not go out to everyone again.
	before := asked("bob.test")
	if n := changes(); n != 0 {
		t.Error("opening the post marked its reply list as changed")
	}
	if n := asked("bob.test") - before; n != 2 {
		t.Errorf("opening the post asked bob %d times, want once for each of his items", n)
	}
	before = asked("bob.test")
	open()
	if n := asked("bob.test") - before; n != 0 {
		t.Errorf("opening it again at once asked bob %d times", n)
	}

	// Alice is away for so long that Bob's instance gives up telling her.
	up := w.hosts["alice.test"]
	delete(w.hosts, "alice.test")
	react(t, bob, post.URL, "", false)
	check(t, bob.app.DeletePost(ctx, reply.URL))
	for range 10 {
		w.advance(13 * time.Hour)
		bob.app.ProcessOutbox(ctx)
	}
	w.hosts["alice.test"] = up
	w.settle()
	if got := reactionText(must[*app.Post](t)(alice.app.OwnPost(ctx, post.URL))); got != "👏1 🔥1" {
		t.Fatalf("before opening the post alice has %q", got)
	}
	// A domain that has nothing to do with Atoll any more proves nothing.
	carolUp := w.hosts["carol.test"]
	w.hosts["carol.test"] = http.NotFoundHandler()
	w.advance(2 * time.Hour)
	thread := open()
	if got := reactionText(thread.Post); got != "👏1" || len(thread.Replies) != 0 {
		t.Errorf("after opening the post alice has %q and replies %+v, want carol's 👏 alone", got, thread.Replies)
	}
	w.hosts["carol.test"] = carolUp
	w.settle()
	if got := reactionText(&timelinePost(t, carol, post.URL).Post); got != "👏1" {
		t.Errorf("carol sees %q", got)
	}
}

// Who reacted is what the post's author says. Looking at the names asks the
// people themselves.
func TestReactorsAreChecked(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "bob>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	react(t, carol, post.URL, "🔥", true)
	w.settle()

	// Alice's instance adds one by Dave, who never reacted, and one by someone
	// who cannot be reached.
	real := w.hosts["alice.test"]
	w.hosts["alice.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.json" {
			real.ServeHTTP(rw, r)
			return
		}
		feed := must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{}))
		feed.Items[0].Atoll.Replies = append(feed.Items[0].Atoll.Replies,
			wire.Reply{URL: "https://dave.test/posts/madeup", Rel: "reaction", Emoji: "💯"},
			wire.Reply{URL: "https://gone.test/posts/whatever", Rel: "reaction", Emoji: "👏"})
		json.NewEncoder(rw).Encode(feed)
	})
	w.settle()

	look := func() string {
		var out []string
		for _, r := range must[[]app.Reactor](t)(bob.app.Reactors(ctx, post.URL)) {
			s := r.Person.Domain + r.Emoji
			if r.Unconfirmed {
				s += "!"
			}
			if r.Unverifiable {
				s += "?"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	requests := func() int {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.requests)
	}
	want := "gone.test👏? dave.test💯! carol.test🔥"
	if got := look(); got != want {
		t.Errorf("bob sees %q, want %q", got, want)
	}
	before := requests()
	if got := look(); got != want {
		t.Errorf("looking again bob sees %q, want %q", got, want)
	}
	w.mu.Lock()
	for _, r := range w.requests[before:] {
		if strings.Contains(r, "/posts/") {
			t.Errorf("looking again at once made the request %s", r)
		}
	}
	w.mu.Unlock()
}
