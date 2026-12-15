package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func wantReach(t *testing.T, what string, got *app.Reach, visitors, nonFollowers int) {
	t.Helper()
	if got == nil || got.Visitors == nil || *got.Visitors != visitors || *got.NonFollowers != nonFollowers {
		raw, _ := json.Marshal(got)
		t.Errorf("%s: reach = %s, want %d visitors, %d of them not followers", what, raw, visitors, nonFollowers)
	}
}

func TestInsights(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(true)))
	w.settle()
	w.advance(24 * time.Hour)
	w.settle()

	// Dave only looks: at the profile, then at a post, twice.
	must[*app.PostList](t)(dave.app.PersonPosts(ctx, "alice.test", false, "", 0))
	must[*app.Thread](t)(dave.app.Thread(ctx, post.URL))
	w.advance(2 * time.Minute)
	must[*app.Thread](t)(dave.app.Thread(ctx, post.URL))
	// So does someone without an instance.
	w.fetch("GET", "https://alice.test/feed.json", "", "")
	w.fetch("GET", byID(post.URL), "", "")
	must[*app.OwnReaction](t)(bob.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: "🔥"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "self", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	w.settle()

	in := must[*app.Insights](t)(alice.app.Insights(ctx, app.InsightsQuery{Days: 7}))
	if len(in.Days) != 7 || in.To != "2026-12-13" || in.From != "2026-12-07" || in.Since != "2026-12-12" {
		t.Fatalf("period = %s to %s, %d days, since %s", in.From, in.To, len(in.Days), in.Since)
	}
	if in.Subscribers == nil || *in.Subscribers != 2 || in.Followers != 1 || in.FollowersGained != 1 || in.FollowersLost != 0 {
		t.Errorf("subscribers %v, followers %d (+%d -%d)", in.Subscribers, in.Followers, in.FollowersGained, in.FollowersLost)
	}
	today, before := in.Days[6], in.Days[4]
	wantReach(t, "feed today", today.Feed, 3, 2) // Bob follows; Carol does so quietly, and Dave does not.
	wantReach(t, "posts today", today.Posts, 1, 1)
	if today.Posts.Requests != 3 || today.Interactions != (app.Interactions{Reactions: 1}) {
		t.Errorf("today: %d requests for posts, %+v", today.Posts.Requests, today.Interactions)
	}
	if before.Feed != nil || before.Subscribers != nil || before.Followers != 0 {
		t.Errorf("there are numbers for a day before the first: %+v", before)
	}
	wantReach(t, "posts", in.Posts, 1, 1)
	if len(in.TopPosts) != 1 || in.TopPosts[0].Post.URL != post.URL || in.TopPosts[0].Interactions.Reactions != 1 {
		t.Errorf("top posts = %+v", in.TopPosts)
	}

	one := must[*app.PostInsights](t)(alice.app.PostInsights(ctx, post.URL))
	wantReach(t, "the post", &one.Reach, 1, 1)
	if len(one.Days) != 1 || one.Interactions.Reactions != 1 {
		t.Errorf("the post's insights = %+v", one)
	}

	// The owner is never told who came.
	raw := string(must[[]byte](t)(json.Marshal([]any{in, one})))
	for _, name := range []string{"bob", "carol", "dave"} {
		if strings.Contains(raw, name) {
			t.Errorf("insights name %s: %s", name, raw)
		}
	}

	check(t, bob.app.Unfollow(ctx, "alice.test"))
	check(t, alice.app.DeletePost(ctx, post.URL))
	w.settle()
	in = must[*app.Insights](t)(alice.app.Insights(ctx, app.InsightsQuery{Days: 7}))
	if in.Followers != 0 || in.FollowersLost != 1 || in.Days[5].Followers != 1 {
		t.Errorf("after the unfollow: %d followers, %d lost, %d the day before", in.Followers, in.FollowersLost, in.Days[5].Followers)
	}
	// What a deleted post got stays in the totals.
	if len(in.TopPosts) != 0 || in.Interactions.Reactions != 1 || *in.Posts.Visitors != 1 {
		t.Errorf("after the deletion: %d posts, %+v, %+v", len(in.TopPosts), in.Interactions, in.Posts)
	}
}

// Who visited is dropped after 90 days. The numbers of each day stay.
func TestInsightsOutliveVisits(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	for _, visitors := range [][]*instance{{bob}, {bob, carol}} {
		for _, in := range visitors {
			must[*app.Thread](t)(in.app.Thread(ctx, post.URL))
		}
		must[*app.Insights](t)(alice.app.Insights(ctx, app.InsightsQuery{}))
		w.advance(24 * time.Hour)
	}
	query := app.InsightsQuery{Days: 7, Until: "2026-12-14"}
	wantReach(t, "while the visits are kept", must[*app.Insights](t)(alice.app.Insights(ctx, query)).Posts, 2, 2)

	w.advance(100 * 24 * time.Hour)
	in := must[*app.Insights](t)(alice.app.Insights(ctx, query))
	if in.Posts == nil || in.Posts.Visitors != nil || in.Posts.Requests != 3 {
		t.Errorf("a period without its visits = %+v, want requests only", in.Posts)
	}
	wantReach(t, "a day", in.Days[5].Posts, 2, 2)
	if len(in.TopPosts) != 1 || *in.TopPosts[0].Reach.Visitors != 2 {
		t.Errorf("top posts = %+v", in.TopPosts)
	}
	var left int
	check(t, alice.app.DB().QueryRow(`SELECT COUNT(*) FROM visits`).Scan(&left))
	if left != 0 {
		t.Errorf("%d visits are still kept", left)
	}
	one := must[*app.PostInsights](t)(alice.app.PostInsights(ctx, post.URL))
	wantReach(t, "the post over all time", &one.Reach, 2, 2)
}

func TestInsightsSortPosts(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	seen := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "seen"}))
	answered := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "answered"}))
	for _, in := range []*instance{bob, carol} {
		must[*app.Thread](t)(in.app.Thread(ctx, seen.URL))
	}
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "an answer", Refs: []wire.Ref{{Rel: "reply", URL: answered.URL}}}))
	w.settle()

	for sort, first := range map[string]string{"": seen.URL, "visitors": seen.URL, "interactions": answered.URL} {
		top := must[*app.Insights](t)(alice.app.Insights(ctx, app.InsightsQuery{Sort: sort})).TopPosts
		if len(top) != 2 || top[0].Post.URL != first {
			t.Errorf("sorted by %q: %+v, want %s first of 2", sort, top, first)
		}
	}
	if _, err := alice.app.Insights(ctx, app.InsightsQuery{Sort: "reactions"}); err == nil {
		t.Error("an unknown sort is accepted")
	}
}
