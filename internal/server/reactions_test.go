package server

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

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
		if e.Post.ID == id {
			return e.Post
		}
	}
	return nil
}

func follow(t *testing.T, w *world, pairs ...string) {
	t.Helper()
	for _, pair := range pairs {
		who, whom, _ := strings.Cut(pair, ">")
		must[*app.Connection](t)(w.get(who).app.Follow(ctx, whom+".test", true))
	}
	w.settle()
}

func TestReactionsArePrivateUntilMadePublic(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	follow(t, w, "bob>alice", "carol>bob", "dave>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "worth passing on"}))
	w.settle()

	react(t, bob, post.ID, "🤗", false)
	w.settle()
	w.settle() // well past the overlap of two pulls, so nothing arrives by chance

	// Alice alone knows.
	own := must[*app.Post](t)(alice.app.OwnPost(ctx, post.ID))
	if own.Counts == nil || own.Counts.Private != 1 || len(own.Counts.Reactions) != 0 {
		t.Errorf("alice's counts = %+v, want one private reaction", own.Counts)
	}
	list := must[[]app.Reactor](t)(alice.app.Reactors(ctx, post.ID))
	if len(list) != 1 || list[0].Person.Domain != "bob.test" || list[0].Emoji != "🤗" || !list[0].Private {
		t.Errorf("reactors = %+v, want bob's private one", list)
	}
	if got := reactionText(&timelinePost(t, dave, post.ID).Post); got != "" {
		t.Errorf("dave sees %q", got)
	}
	if timelinePost(t, carol, post.ID) != nil {
		t.Error("a private reaction brought the post to carol")
	}
	for _, host := range []string{"alice.test", "bob.test"} {
		feed := readFeed(t, w.fetch("GET", "https://"+host+"/atoll/feed?since=2020-01-01T00:00:00Z", "", ""))
		for _, item := range feed.Items {
			if item.Meta().Type == "reaction" {
				t.Errorf("%s shows the reaction to anyone: %+v", host, item)
			}
		}
	}
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?id="+url.QueryEscape(post.ID), "", ""))
	if len(feed.Items[0].Meta().Replies) != 0 {
		t.Errorf("alice's instance lists %+v", feed.Items[0].Meta().Replies)
	}
	if mine := timelinePost(t, bob, post.ID).MyReaction; mine == nil || mine.Emoji != "🤗" || mine.Public {
		t.Errorf("bob's own reaction = %+v", mine)
	}

	react(t, bob, post.ID, "🤗", true)
	react(t, bob, post.ID, "💯", false) // another emoji does not make it private again
	w.settle()

	if got := reactionText(&timelinePost(t, dave, post.ID).Post); got != "💯1" {
		t.Errorf("dave sees %q, want one 💯", got)
	}
	surfaced := timelinePost(t, carol, post.ID)
	if surfaced == nil || len(surfaced.ReactedBy) != 1 || surfaced.ReactedBy[0].Person.Domain != "bob.test" || surfaced.ReactedBy[0].Emoji != "💯" {
		t.Fatalf("carol has %+v, want the post through bob's reaction", surfaced)
	}
	if timelinePost(t, dave, post.ID).ReactedBy != nil {
		t.Error("dave follows alice and needs no one to bring her post")
	}

	react(t, bob, post.ID, "", false)
	w.settle()
	if timelinePost(t, carol, post.ID) != nil || reactionText(&timelinePost(t, dave, post.ID).Post) != "" {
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
	react(t, bob, post.ID, "😡", true)
	w.settle()

	if got := reactionText(&timelinePost(t, carol, post.ID).Post); got != "😡1" {
		t.Errorf("carol sees %q, want bob's reaction", got)
	}
	list := must[[]app.Reactor](t)(carol.app.Reactors(ctx, post.ID))
	if len(list) != 1 || list[0].Person.Domain != "bob.test" {
		t.Errorf("carol is told of %+v", list)
	}
	dave := w.get("dave")
	if timelinePost(t, dave, post.ID) != nil {
		t.Error("dave got a post that is not for them")
	}
	feed := readFeed(t, w.fetch("GET", "https://bob.test/atoll/feed?since=2020-01-01T00:00:00Z", "", ""))
	if len(feed.Items) != 0 {
		t.Errorf("bob's feed tells anyone of %+v", feed.Items)
	}
}

func TestCountsFollowAnUnchangedItem(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	follow(t, w, "bob>alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "an older post"}))
	for range 3 {
		w.settle()
	}

	// Bob does not follow Carol, so only Alice's instance can tell him.
	must[*app.Post](t)(carol.app.CreatePost(ctx, app.PostInput{Content: "a reply", Refs: []wire.Ref{{Rel: "reply", URL: post.ID}}}))
	react(t, carol, post.ID, "👀", true)
	w.settle()
	got := timelinePost(t, bob, post.ID)
	if got.Counts == nil || got.Counts.Replies != 1 || reactionText(&got.Post) != "👀1" {
		t.Errorf("bob sees %+v, want one reply and one 👀", got.Counts)
	}
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?since="+url.QueryEscape(wire.FormatTime(w.clock().UnixMilli()-int64(90*60*1000))), "", ""))
	if len(feed.Items) != 0 || feed.Atoll == nil || len(feed.Atoll.Counts) != 1 {
		t.Errorf("feed = %+v, want numbers without the item", feed)
	}
}

func TestReactionsShareANotification(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	react(t, bob, post.ID, "👏", false)
	w.settle()
	check(t, alice.app.MarkNotificationsRead(ctx))

	react(t, bob, post.ID, "🎉", false)
	w.settle()
	if n := alice.app.UnreadNotifications(ctx); n != 0 {
		t.Errorf("changing the emoji made %d notifications unread", n)
	}

	react(t, carol, post.ID, "👎", true)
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
	for _, bad := range []string{"nice", "👍👍", "1", "👍 ok", "\u200d"} {
		if _, err := bob.app.React(ctx, app.ReactInput{URL: post.ID, Emoji: bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, good := range []string{"❤️", "👍🏽", "👩‍💻", "🇵🇹"} {
		react(t, bob, post.ID, good, false)
	}
}

func TestNoReactionToOwnPost(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	if _, err := alice.app.React(ctx, app.ReactInput{URL: post.ID, Emoji: "👍"}); err == nil {
		t.Error("the owner reacted to their own post")
	}
}
