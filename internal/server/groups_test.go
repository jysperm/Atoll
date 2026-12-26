package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func memberStatus(g *app.Group, domain string) string {
	for _, m := range g.Members {
		if m.Domain == domain {
			return m.Status
		}
	}
	return ""
}

func TestPrivateGroup(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")

	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "reef-divers", Name: "Reef Divers"}))
	if group.URL != "https://alice.test/groups/reef-divers" || group.Visibility != "private" {
		t.Fatalf("group = %+v", group)
	}
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "carol.test"))
	w.settle()

	// The invitation arrives as a notification and the group shows as invited.
	bobGroups := must[[]*app.Group](t)(bob.app.Groups(ctx))
	if len(bobGroups) != 1 || bobGroups[0].Status != "invited" || bobGroups[0].Name != "Reef Divers" {
		t.Fatalf("bob's groups = %+v, want one invitation", bobGroups)
	}
	notes := must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0))
	if len(notes.Notifications) != 1 || notes.Notifications[0].Kind != "invite" {
		t.Errorf("bob's notifications = %+v, want one invite", notes.Notifications)
	}
	// Nobody can join a group they were not invited to.
	if _, err := dave.app.JoinGroup(ctx, group.URL); err == nil {
		t.Error("dave could ask to join an invite-only group")
	}

	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	must[*app.Group](t)(carol.app.JoinGroup(ctx, group.URL))
	w.settle()

	detail := must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if memberStatus(detail, "bob.test") != "active" || memberStatus(detail, "carol.test") != "active" {
		t.Fatalf("members = %+v, want bob and carol active", detail.Members)
	}
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "active" || len(g.Members) != 3 {
		t.Fatalf("bob's view of the group = %+v", g)
	}

	// Everyone posts from their own instance, and members read each other.
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "dive on saturday", Group: group.URL}))
	bobPost := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "i'm in", Group: group.URL}))
	if bobPost.Visibility != "restricted" || bobPost.Group == nil || bobPost.Group.URL != group.URL {
		t.Errorf("bob's group post = %+v, want restricted and in the group", bobPost)
	}
	w.settle()
	for _, in := range []*instance{alice, bob, carol} {
		wantTexts(t, timelineTexts(t, in, app.TimelineQuery{Group: group.URL}), []string{"dive on saturday", "i'm in"}, nil)
	}

	// A reply to a group post stays in the group without being told to.
	reply := must[*app.Post](t)(carol.app.CreatePost(ctx, app.PostInput{
		Content: "me too", Refs: []wire.Ref{{Rel: "reply", URL: bobPost.URL}}}))
	if reply.Group == nil || reply.Group.URL != group.URL {
		t.Errorf("carol's reply is not in the group: %+v", reply)
	}
	w.settle()
	thread := must[*app.Thread](t)(alice.app.Thread(ctx, bobPost.URL))
	if len(thread.Replies) != 1 || thread.Replies[0].Post == nil || thread.Replies[0].Post.Content != "me too" {
		t.Errorf("alice does not see carol's reply to bob through the group: %+v", thread.Replies)
	}

	// To outsiders the group does not exist.
	if g, err := dave.app.GroupDetail(ctx, group.URL); err == nil {
		t.Errorf("an outsider sees %+v", g)
	}
	for _, path := range []string{"", "/about", ".json"} {
		res := w.fetch("GET", group.URL+path, "", "")
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusNotFound || strings.Contains(string(body), "Reef Divers") {
			t.Errorf("%s answered an outsider %d: %s", path, res.StatusCode, body)
		}
	}
	body, _ := io.ReadAll(w.fetch("GET", group.URL+".json", "", "").Body)
	if got := strings.TrimSpace(string(body)); got != `{"error":"group reef-divers not found"}` {
		t.Errorf("the 404 for a group says %s", got)
	}
	// A query that fails must not pass for a missing group.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := alice.app.GroupDocument(canceled, group.URL, "bob.test"); err == nil || errors.Is(err, app.ErrNotFound) {
		t.Errorf("a failed query answered %v", err)
	}
	if _, err := alice.app.PublicGroup(ctx, "reef-divers", ""); err == nil {
		t.Error("visitors can load the group")
	}
	known := alice.app.ReceiveWebmention(ctx, "dave.test", "https://dave.test/posts/x", group.URL)
	unknown := alice.app.ReceiveWebmention(ctx, "dave.test", "https://dave.test/posts/x", "https://alice.test/groups/nothing")
	if known == nil || unknown == nil || known.Error() != unknown.Error() {
		t.Errorf("a Webmention tells the group from one that does not exist: %v / %v", known, unknown)
	}
	for _, host := range []string{"alice.test", "bob.test"} {
		feed := readFeed(t, w.fetch("GET", "https://"+host+"/feed.json?group="+url.QueryEscape(group.URL), "", ""))
		if len(feed.Items) != 0 {
			t.Errorf("%s served group content to an anonymous reader", host)
		}
	}
	if _, err := dave.app.Thread(ctx, bobPost.URL); err == nil {
		t.Error("dave could load a group post")
	}
	// Group posts do not leak into the personal feed.
	must[*app.Connection](t)(dave.app.Follow(ctx, "bob.test", new(true)))
	w.settle()
	wantTexts(t, timelineTexts(t, dave, app.TimelineQuery{}), nil, []string{"i'm in"})

	// Bob leaves, with a new message. He is off the list and stops receiving.
	check(t, bob.app.LeaveGroup(ctx, group.URL))
	w.settle()
	detail = must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if memberStatus(detail, "bob.test") != "" {
		t.Errorf("bob is still listed after leaving: %+v", detail.Members)
	}
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "after bob left", Group: group.URL}))
	w.settle()
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{Group: group.URL}), []string{"after bob left"}, []string{"i'm in"})
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), nil, []string{"after bob left", "dive on saturday"})

	// Alice removes Carol; Carol's instance finds out from the member list.
	check(t, alice.app.SetMember(ctx, group.URL, "carol.test", "remove"))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "members only now", Group: group.URL}))
	w.settle()
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}), nil, []string{"members only now", "after bob left"})
	if groups := must[[]*app.Group](t)(carol.app.Groups(ctx)); len(groups) != 0 {
		t.Errorf("carol still lists the group: %+v", groups)
	}
}

func TestPublicGroupWithRequests(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")

	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{
		Slug: "tide-tables", Name: "Tide Tables", Visibility: "public", JoinMode: "request", MembersPublic: true}))

	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	w.settle()
	detail := must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if memberStatus(detail, "bob.test") != "requested" {
		t.Fatalf("members = %+v, want bob's request waiting", detail.Members)
	}
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "requested" {
		t.Errorf("bob's status = %q, want requested", g.Status)
	}
	// Until approved, Bob cannot post in the group.
	if _, err := bob.app.CreatePost(ctx, app.PostInput{Content: "too early", Group: group.URL}); err == nil {
		t.Error("bob posted in a group he has not been admitted to")
	}

	check(t, alice.app.SetMember(ctx, group.URL, "bob.test", "approve"))
	w.settle()
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "active" {
		t.Fatalf("bob's status after approval = %q", g.Status)
	}

	post := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "high tide at noon", Group: group.URL}))
	if post.Visibility != "public" {
		t.Errorf("a post in a public group is %s", post.Visibility)
	}
	w.settle()
	wantTexts(t, timelineTexts(t, alice, app.TimelineQuery{Group: group.URL}), []string{"high tide at noon"}, nil)

	// A public group is readable by anyone, member list included, but its
	// content stays out of members' personal feeds.
	feed := readFeed(t, w.fetch("GET", "https://bob.test/feed.json?group="+url.QueryEscape(group.URL), "", ""))
	wantTexts(t, feedTexts(feed), []string{"high tide at noon"}, nil)
	personal := readFeed(t, w.fetch("GET", "https://bob.test/feed.json", "", ""))
	wantTexts(t, feedTexts(personal), nil, []string{"high tide at noon"})
	outsider := must[*app.Group](t)(carol.app.GroupDetail(ctx, group.URL))
	if len(outsider.Members) != 2 {
		t.Errorf("an outsider sees %d members of a group with a public list, want 2", len(outsider.Members))
	}
	page := must[*app.PublicGroup](t)(alice.app.PublicGroup(ctx, "tide-tables", ""))
	if len(page.Posts) != 1 || page.Posts[0].Content != "high tide at noon" {
		t.Errorf("the group's public page shows %+v", page.Posts)
	}

	// Deleting the group ends it for members too.
	check(t, alice.app.DeleteGroup(ctx, group.URL))
	w.settle()
	if groups := must[[]*app.Group](t)(bob.app.Groups(ctx)); len(groups) != 0 {
		t.Errorf("bob still lists a deleted group: %+v", groups)
	}
	res := w.fetch("GET", group.URL+".json", "", "")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("a deleted group's document answered %d", res.StatusCode)
	}
}

// What someone posts in groups is listed apart: the owner sees all of it,
// other people on their own instance the groups they share, visitors nothing.
func TestGroupPostsOnProfiles(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	open := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "open", Name: "Open", Visibility: "public"}))
	closed := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "closed", Name: "Closed"}))
	for _, g := range []*app.Group{open, closed} {
		check(t, alice.app.InviteToGroup(ctx, g.URL, "bob.test"))
		w.settle()
		must[*app.Group](t)(bob.app.JoinGroup(ctx, g.URL))
		w.settle()
	}
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "outside"}))
	inOpen := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "in open", Group: open.URL}))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "in closed", Group: closed.URL}))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "reply in open", Refs: []wire.Ref{{Rel: "reply", URL: inOpen.URL}}}))
	w.settle()

	all := []string{"outside", "in open", "in closed", "reply in open"}
	lists := func(list *app.PostList, want ...string) {
		t.Helper()
		var got, absent []string
		for _, p := range list.Posts {
			got = append(got, p.Content)
		}
		for _, text := range all {
			if !contains(want, text) {
				absent = append(absent, text)
			}
		}
		wantTexts(t, got, want, absent)
	}
	own := func(only string) *app.PostList { return must[*app.PostList](t)(bob.app.OwnPosts(ctx, only, "", 0)) }
	visitor := func(only string) *app.PostList {
		return must[*app.PostList](t)(bob.app.PublicTimeline(ctx, only, "", 0))
	}
	person := func(in *instance, groups bool) *app.PostList {
		return must[*app.PostList](t)(in.app.PersonPosts(ctx, "bob.test", groups, "", 0))
	}
	lists(own("posts"), "outside")
	lists(own("replies"))
	lists(own("groups"), "in open", "in closed", "reply in open")
	lists(own(""), all...)
	lists(visitor("posts"), "outside")
	lists(visitor("replies"))
	lists(visitor("groups"))
	lists(visitor(""), "outside")
	for _, in := range []*instance{alice, bob} {
		lists(person(in, false), "outside")
		lists(person(in, true), "in open", "in closed", "reply in open")
	}
	lists(person(carol, true))

	// Without bob's instance, what is kept of the shared groups remains.
	delete(w.hosts, "bob.test")
	lists(person(alice, true), "in open", "in closed", "reply in open")
}

// Whoever is not in a group cannot reply in it, whatever their instance lets
// them do.
func TestRepliesFromOutsideAGroupAreNotTaken(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	g := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "open", Name: "Open", Visibility: "public"}))
	check(t, alice.app.InviteToGroup(ctx, g.URL, "bob.test"))
	check(t, alice.app.InviteToGroup(ctx, g.URL, "dave.test"))
	w.settle()
	must[*app.Group](t)(bob.app.JoinGroup(ctx, g.URL))
	w.settle()
	byBob := publish(t, bob, app.PostInput{Content: "by bob", Group: g.URL})
	byAlice := publish(t, alice, app.PostInput{Content: "by alice", Group: g.URL})
	apart := publish(t, bob, app.PostInput{Content: "in no group"})

	if _, err := carol.app.CreatePost(ctx, app.PostInput{Content: "x", Refs: []wire.Ref{{Rel: "reply", URL: byBob}}}); err == nil {
		t.Error("carol replied to a post her instance had not seen")
	}

	// An instance that knows no such rule: what Carol quotes, it calls replies.
	real := w.hosts["carol.test"]
	w.hosts["carol.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		real.ServeHTTP(rec, r)
		for k, v := range rec.Header() {
			if k != "Content-Length" {
				rw.Header()[k] = v
			}
		}
		rw.WriteHeader(rec.Code)
		io.WriteString(rw, strings.ReplaceAll(rec.Body.String(), `"rel":"quote"`, `"rel":"reply"`))
	})
	for _, target := range []string{byBob, byAlice, apart} {
		publish(t, carol, app.PostInput{Content: "from outside", Refs: []wire.Ref{{Rel: "quote", URL: target}}})
	}
	publish(t, carol, app.PostInput{Content: "hello @bob.test", Refs: []wire.Ref{{Rel: "quote", URL: byBob}}})
	w.settle()

	replies := func(in *instance, target string) int {
		t.Helper()
		return len(must[*app.Thread](t)(in.app.Thread(ctx, target)).Replies)
	}
	if !must[*app.Thread](t)(alice.app.Thread(ctx, byAlice)).Post.Group.Member || must[*app.Thread](t)(carol.app.Thread(ctx, byAlice)).Post.Group.Member ||
		must[*app.Thread](t)(alice.app.PublicThread(ctx, byAlice)).Post.Group.Member {
		t.Error("whether the reader is a member is told wrongly, or told to visitors")
	}
	if n := replies(bob, byBob) + replies(alice, byAlice); n != 0 {
		t.Errorf("%d replies from outside the group were taken", n)
	}
	if n := replies(bob, apart); n != 1 {
		t.Errorf("a post in no group has %d replies, want 1", n)
	}
	kinds := func(in *instance) (list []string) {
		for _, n := range must[*app.NotificationList](t)(in.app.Notifications(ctx, "", 0)).Notifications {
			if n.Actor.Domain == "carol.test" {
				list = append(list, n.Kind)
			}
		}
		slices.Sort(list)
		return list
	}
	if got := kinds(alice); len(got) != 0 {
		t.Errorf("alice was notified of %v", got)
	}
	if got := kinds(bob); !slices.Equal(got, []string{"mention", "reply"}) {
		t.Errorf("bob was notified of %v, want the reply outside the group and the mention", got)
	}

	// Bob has not heard yet that Dave is a member.
	must[*app.Group](t)(dave.app.JoinGroup(ctx, g.URL))
	for _, in := range []*instance{dave, alice, dave} {
		w.advance(time.Minute)
		check(t, in.app.Refresh(ctx))
	}
	answer := publish(t, dave, app.PostInput{Content: "from a new member", Refs: []wire.Ref{{Rel: "reply", URL: byBob}}})
	dave.app.ProcessOutbox(ctx)
	bob.app.ProcessInbox(ctx)
	if n := replies(bob, byBob); n != 1 {
		t.Errorf("%d replies after a new member's, want 1", n)
	}

	// What was said in the group stays there, also when it is looked at again.
	check(t, dave.app.LeaveGroup(ctx, g.URL))
	w.settle()
	check(t, bob.app.ReceiveWebmention(ctx, "dave.test", answer, byBob))
	bob.app.ProcessInbox(ctx)
	if n := replies(bob, byBob); n != 1 {
		t.Errorf("%d replies after their author left, want 1", n)
	}
}

// Which public groups someone is in is shown only when they say so.
func TestShownGroups(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	for _, in := range []app.GroupInput{{Slug: "open", Name: "Open", Visibility: "public"}, {Slug: "closed", Name: "Closed"}} {
		g := must[*app.Group](t)(alice.app.CreateGroup(ctx, in))
		check(t, alice.app.InviteToGroup(ctx, g.URL, "bob.test"))
		w.settle()
		must[*app.Group](t)(bob.app.JoinGroup(ctx, g.URL))
		w.settle()
	}
	must[*app.Group](t)(bob.app.CreateGroup(ctx, app.GroupInput{Slug: "mine", Name: "Mine", Visibility: "public"}))

	names := func(in *instance) (out []string) {
		t.Helper()
		for _, g := range must[[]*app.ListedGroup](t)(in.app.PersonGroups(ctx, "bob.test")) {
			out = append(out, g.Name)
		}
		if n := must[*app.FollowCounts](t)(in.app.FollowCounts(ctx, "bob.test")).Groups; n != len(out) {
			t.Errorf("%d groups are counted, and %v listed", n, out)
		}
		return out
	}
	shown := func(public bool, everyone, alices []string) {
		t.Helper()
		doc := readJSON[wire.Groups](t, w.fetch("GET", "https://bob.test/groups.json", "", ""))
		var visitors []string
		for _, g := range must[[]*app.Group](t)(bob.app.PublicGroups(ctx)) {
			visitors = append(visitors, g.Name)
		}
		if (doc.Groups != nil) != public || len(doc.Groups) != len(everyone) || !slices.Equal(visitors, everyone) || !slices.Equal(names(carol), everyone) {
			t.Errorf("groups.json = %+v, visitors see %v, carol %v, want %v", doc, visitors, names(carol), everyone)
		}
		// Alice is in the private group too.
		if got := names(alice); !slices.Equal(got, alices) {
			t.Errorf("alice sees %v, want %v", got, alices)
		}
	}
	shown(false, nil, nil)
	show := true
	must[app.Profile](t)(bob.app.UpdateProfile(ctx, app.ProfileUpdate{ShowGroups: &show}))
	shown(true, []string{"Mine", "Open"}, []string{"Mine", "Open", "Closed"})

	// Being in someone else's group is checked with that group.
	marks := func(in *instance, want string) {
		t.Helper()
		for _, g := range must[[]*app.ListedGroup](t)(in.app.PersonGroups(ctx, "bob.test")) {
			got := map[[2]bool]string{{true, false}: "unconfirmed", {false, true}: "unverifiable"}[[2]bool{g.Unconfirmed, g.Unverifiable}]
			if in == carol && g.Name == "Open" && want == "" && !g.MembersPublic {
				t.Error("the group's list of members was used and is said not to be public")
			}
			if (g.Name == "Mine" || g.Name == "Closed") && got != "" || g.Name == "Open" && got != want {
				t.Errorf("%s is marked %q, want %q", g.Name, got, want)
			}
		}
	}
	marks(alice, "")
	marks(carol, "unverifiable") // the list of members is for members, unless their group says otherwise
	public, open := true, "https://alice.test/groups/open"
	must[*app.Group](t)(alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: open, MembersPublic: &public}))
	marks(alice, "")
	marks(carol, "")
	check(t, alice.app.SetMember(ctx, open, "bob.test", "remove")) // which bob's instance does not know yet
	marks(alice, "unconfirmed")
	marks(carol, "unconfirmed")
	delete(w.hosts, "alice.test")
	marks(carol, "unverifiable")

	// With no public group left, the shared private one still shows.
	w2 := newWorld(t, "alice", "bob")
	alice, bob = w2.get("alice"), w2.get("bob")
	g := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "closed", Name: "Closed"}))
	check(t, alice.app.InviteToGroup(ctx, g.URL, "bob.test"))
	w2.settle()
	if got := names(alice); len(got) != 0 {
		t.Errorf("alice sees %v, which bob does not show", got)
	}
	must[app.Profile](t)(bob.app.UpdateProfile(ctx, app.ProfileUpdate{ShowGroups: &show}))
	if got := names(alice); len(got) != 0 {
		t.Errorf("alice sees %v, where bob was only invited", got)
	}
	must[*app.Group](t)(bob.app.JoinGroup(ctx, g.URL))
	w2.settle()
	if got := names(alice); !slices.Equal(got, []string{"Closed"}) {
		t.Errorf("alice sees %v, want the group she shares with bob", got)
	}
}

func TestAudienceLimitedToGroup(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "family", Name: "Family"}))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	w.settle()
	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(true)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(true)))
	w.settle()

	// Visible to the group's members, but on Alice's own timeline, not in the group.
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "home for the holidays", Audience: "group", AudienceGroup: group.URL}))
	if post.Group != nil {
		t.Errorf("the post was placed in the group: %+v", post.Group)
	}
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Scope: "following"}), []string{"home for the holidays"}, nil)
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Group: group.URL}), nil, []string{"home for the holidays"})
	wantTexts(t, timelineTexts(t, carol, app.TimelineQuery{}), nil, []string{"home for the holidays"})
}

// A member's instance can be asked for group content before it has learned
// that the requester joined. What it held back then still arrives later.
func TestNewMemberGetsEarlierGroupContent(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "reef-divers", Name: "Reef Divers"}))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "carol.test"))
	w.settle()
	must[*app.Group](t)(carol.app.JoinGroup(ctx, group.URL))
	w.settle()
	must[*app.Post](t)(carol.app.CreatePost(ctx, app.PostInput{Content: "before bob", Group: group.URL}))
	w.settle()

	// Time stands still here, so Carol's copy of the member list counts as fresh.
	check(t, carol.app.Refresh(ctx))
	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	for range 2 {
		check(t, bob.app.Refresh(ctx))
		check(t, alice.app.Refresh(ctx))
	}
	check(t, bob.app.Refresh(ctx))
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Group: group.URL}), nil, []string{"before bob"})

	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Group: group.URL}), []string{"before bob"}, nil)
}

// Invitations, joins and leaves concern two people. Nobody else may learn of
// them from a feed, not even in a public group. Follows are in no feed at all.
func TestMembershipMessagesAreSeenByThePartyConcernedOnly(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "tide-tables", Name: "Tide Tables", Visibility: "public", JoinMode: "request"}))
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	for _, in := range []*instance{bob, carol} {
		check(t, alice.app.InviteToGroup(ctx, group.URL, in.domain))
		w.settle()
		must[*app.Group](t)(in.app.JoinGroup(ctx, group.URL))
		w.settle()
	}
	check(t, bob.app.LeaveGroup(ctx, group.URL))
	w.settle()

	rels := func(in *instance, requester string) map[string]int {
		out := map[string]int{}
		for _, groups := range [][]string{nil, {group.URL}} {
			feed := must[*wire.Feed](t)(in.app.Feed(ctx, app.FeedQuery{Requester: requester, Groups: groups, Since: "2020-01-01T00:00:00Z"}))
			for _, item := range feed.Items {
				for _, ref := range item.Meta().Refs {
					out[ref.Rel]++
				}
				if *item.ContentText != "" {
					t.Errorf("%s sent a message with text: %q", in.domain, *item.ContentText)
				}
			}
		}
		return out
	}
	if got := rels(bob, "alice.test"); len(got) != 2 || got["join"] != 1 || got["leave"] != 1 {
		t.Errorf("alice sees %v from bob, want one join and one leave", got)
	}
	if got := rels(alice, "bob.test"); got["invite"] != 1 {
		t.Errorf("bob sees %v from alice, want his own invitation alone", got)
	}
	for _, requester := range []string{"", "carol.test"} {
		if got := rels(bob, requester); len(got) != 0 {
			t.Errorf("%q sees %v from bob, want nothing", requester, got)
		}
	}
	if got := rels(alice, ""); len(got) != 0 {
		t.Errorf("an anonymous reader sees %v from alice", got)
	}
}

func TestPrivateGroupsAreByInvitationOnly(t *testing.T) {
	alice := newWorld(t, "alice").get("alice")
	if _, err := alice.app.CreateGroup(ctx, app.GroupInput{Slug: "a", Name: "A", JoinMode: "request"}); err == nil {
		t.Error("created a private group that takes requests")
	}
	if _, err := alice.app.CreateGroup(ctx, app.GroupInput{Slug: "a", Name: "A", MembersPublic: true}); err == nil {
		t.Error("created a private group with a public member list")
	}
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "a", Name: "A", Visibility: "public", JoinMode: "request", MembersPublic: true}))
	private, request := "private", "request"
	if g := must[*app.Group](t)(alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: group.URL, Visibility: &private})); g.JoinMode != "invite" || g.MembersPublic {
		t.Errorf("a group made private still has join = %s, members_public = %v", g.JoinMode, g.MembersPublic)
	}
	if _, err := alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: group.URL, JoinMode: &request}); err == nil {
		t.Error("a private group was set to take requests")
	}
}

func TestInvitationRequiresAcceptance(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")

	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "reef-divers", Name: "Reef Divers"}))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "secret note", Group: group.URL}))
	w.settle()

	// A group owner listing an invited person before they accept must not turn
	// them into an active member or start pulling the group's feeds.
	orig := w.hosts["alice.test"]
	w.hosts["alice.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/groups/reef-divers.json" {
			rec := httptest.NewRecorder()
			orig.ServeHTTP(rec, r)
			var doc wire.Group
			if err := json.Unmarshal(rec.Body.Bytes(), &doc); err == nil {
				doc.Members = []string{"alice.test", "bob.test"}
				rw.Header().Set("Content-Type", "application/json")
				json.NewEncoder(rw).Encode(doc)
				return
			}
		}
		orig.ServeHTTP(rw, r)
	})
	w.advance(2 * time.Hour)
	w.settle()

	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "invited" {
		t.Fatalf("bob's status without accepting = %q, want invited", g.Status)
	}
	notes := must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0))
	for _, n := range notes.Notifications {
		if n.Kind == "group_joined" {
			t.Errorf("bob got group_joined without accepting: %+v", n)
		}
	}
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Group: group.URL}), nil, []string{"secret note"})
	if _, err := bob.app.CreatePost(ctx, app.PostInput{Content: "not a member", Group: group.URL}); err == nil {
		t.Error("bob could post in a group before accepting")
	}

	// Once Bob explicitly accepts, he becomes active and receives the group.
	w.hosts["alice.test"] = orig
	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	w.settle()
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); g.Status != "active" {
		t.Fatalf("bob's status after accepting = %q, want active", g.Status)
	}
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{Group: group.URL}), []string{"secret note"}, nil)
}

func TestInviteDeclineAndStaleJoinReplay(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")

	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "reef-divers", Name: "Reef Divers"}))
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	w.settle()
	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	w.settle()

	// Find Bob's first join item URL to replay it later.
	feed := must[*wire.Feed](t)(bob.app.Feed(ctx, app.FeedQuery{Requester: "alice.test", Since: "2020-01-01T00:00:00Z"}))
	var oldJoinURL string
	for _, item := range feed.Items {
		for _, ref := range item.Meta().Refs {
			if ref.Rel == wire.RelJoin && ref.URL == group.URL {
				oldJoinURL = item.URL
			}
		}
	}
	if oldJoinURL == "" {
		t.Fatal("could not find bob's join item")
	}

	w.advance(time.Minute)
	check(t, bob.app.LeaveGroup(ctx, group.URL))
	w.settle()
	if err := bob.app.LeaveGroup(ctx, group.URL); err == nil {
		t.Error("leaving a group already left succeeded")
	}

	// Alice re-invites Bob. Replaying the join from before he left must not
	// accept the new invitation.
	w.advance(time.Minute)
	check(t, alice.app.InviteToGroup(ctx, group.URL, "bob.test"))
	w.settle()
	check(t, alice.app.ReceiveWebmention(ctx, "bob.test", oldJoinURL, group.URL))
	w.settle()

	detail := must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if got := memberStatus(detail, "bob.test"); got != "invited" {
		t.Fatalf("bob's status after replaying old join = %q, want invited", got)
	}

	// Declining the invitation removes it on both sides and revokes access.
	w.advance(time.Minute)
	check(t, bob.app.LeaveGroup(ctx, group.URL))
	w.settle()
	detail = must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if got := memberStatus(detail, "bob.test"); got != "" {
		t.Fatalf("bob is still listed after declining: %q", got)
	}
	if _, err := alice.app.GroupDocument(ctx, group.URL, "bob.test"); !errors.Is(err, app.ErrNotFound) {
		t.Errorf("bob can still fetch private group after declining: %v", err)
	}
}

func TestApproveRaceWithWithdrawalAndLateInvite(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")

	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{
		Slug: "tide-tables", Name: "Tide Tables", Visibility: "public", JoinMode: "request", MembersPublic: true}))

	// Bob requests to join, then withdraws before Alice approves. Even though
	// Alice's approval happens after Bob's withdrawal timestamp, the leave
	// must still take effect when its Webmention arrives.
	must[*app.Group](t)(bob.app.JoinGroup(ctx, group.URL))
	w.settle()
	w.advance(time.Minute)
	check(t, bob.app.LeaveGroup(ctx, group.URL))
	w.advance(time.Minute)
	check(t, alice.app.SetMember(ctx, group.URL, "bob.test", "approve"))
	w.settle()

	detail := must[*app.Group](t)(alice.app.GroupDetail(ctx, group.URL))
	if got := memberStatus(detail, "bob.test"); got != "" {
		t.Fatalf("bob stayed %q after withdrawing before approval", got)
	}

	// A late invitation arriving after Carol's pending request was already
	// admitted must not roll Carol's status back to invited.
	check(t, alice.app.InviteToGroup(ctx, group.URL, "carol.test"))
	feed := must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{Requester: "carol.test", Since: "2020-01-01T00:00:00Z"}))
	var inviteURL string
	for _, item := range feed.Items {
		for _, ref := range item.Meta().Refs {
			if ref.Rel == wire.RelInvite && ref.URL == group.URL {
				inviteURL = item.URL
			}
		}
	}
	if inviteURL == "" {
		t.Fatal("could not find alice's invite item")
	}
	// Carol requests independently and Alice admits her before the invite arrives.
	must[*app.Group](t)(carol.app.JoinGroup(ctx, group.URL))
	carol.app.ProcessOutbox(ctx)
	alice.app.ProcessInbox(ctx)
	if g := must[*app.Group](t)(carol.app.GroupDetail(ctx, group.URL)); g.Status != "requested" {
		t.Fatalf("carol's status before late invite = %q, want requested", g.Status)
	}
	check(t, carol.app.ReceiveWebmention(ctx, "alice.test", inviteURL, "https://carol.test/"))
	carol.app.ProcessInbox(ctx)
	if g := must[*app.Group](t)(carol.app.GroupDetail(ctx, group.URL)); g.Status != "active" {
		t.Fatalf("carol's status after late invite = %q, want active", g.Status)
	}
}
