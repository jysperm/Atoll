package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func followsDoc(t *testing.T, w *world, address string) wire.Follows {
	t.Helper()
	return readJSON[wire.Follows](t, w.fetch("GET", address, "", ""))
}

func TestFollowsArePublicUnlessSilent(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	bob, carol, dave := w.get("bob"), w.get("carol"), w.get("dave")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(bob.app.Follow(ctx, "dave.test", new(true)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(true)))
	w.settle()

	list := followsDoc(t, w, "https://alice.test/followers.json")
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].Domain != "bob.test" {
		t.Fatalf("alice's followers = %+v, want bob alone", list)
	}
	// Anyone can check it with Bob, but it is not something to read.
	entry := list.Items[0]
	item := readJSON[wire.Item](t, w.fetch("GET", byID(entry.URL), "", ""))
	if refs := item.Meta().Refs; len(refs) != 1 || refs[0] != (wire.Ref{Rel: "follow", URL: "https://alice.test/"}) {
		t.Errorf("the follow refers to %+v", refs)
	}
	if res := w.fetch("GET", entry.URL, "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("the follow has a page: %d", res.StatusCode)
	}
	for _, requester := range []string{"", "alice.test"} {
		feed := must[*wire.Feed](t)(bob.app.Feed(ctx, app.FeedQuery{Requester: requester, Since: "2020-01-01T00:00:00Z"}))
		if len(feed.Items) != 0 {
			t.Errorf("%q finds the follow in bob's feed", requester)
		}
	}

	// Whom Bob follows is a number until he shows it, and never includes Dave.
	if got := followsDoc(t, w, "https://bob.test/following.json"); got.Total != 1 || got.Items != nil {
		t.Errorf("bob's following = %+v, want the number alone", got)
	}
	show := true
	must[app.Profile](t)(bob.app.UpdateProfile(ctx, app.ProfileUpdate{ShowFollowing: &show}))
	if got := followsDoc(t, w, "https://bob.test/following.json"); got.Total != 1 || len(got.Items) != 1 || got.Items[0].Domain != "alice.test" || got.Items[0].URL != entry.URL {
		t.Errorf("bob's following = %+v, want alice", got)
	}
	if got := must[*app.FollowCounts](t)(dave.app.FollowCounts(ctx, "bob.test")); *got != (app.FollowCounts{Following: 1, ShowFollowing: true}) {
		t.Errorf("dave sees %+v of bob", got)
	}

	// Asking again without saying how leaves a silent follow alone.
	if c := must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", nil)); !c.Silent {
		t.Error("a silent follow became public by itself")
	}
	// Both ways between public and silent.
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(true)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(false)))
	w.settle()
	list = followsDoc(t, w, "https://alice.test/followers.json")
	if list.Total != 1 || list.Items[0].Domain != "carol.test" {
		t.Errorf("alice's followers = %+v, want carol alone", list)
	}
	if res := w.fetch("GET", byID(entry.URL), "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("bob's withdrawn follow answers %d", res.StatusCode)
	}
	if mine := must[[]app.Connection](t)(bob.app.Following(ctx)); len(mine) != 2 || !mine[0].Silent || !mine[1].Silent {
		t.Errorf("bob follows %+v, want two people silently", mine)
	}
	if err := carol.app.DeletePost(ctx, list.Items[0].URL); err == nil {
		t.Error("a follow was deleted as a post")
	}
}

// Stopping and following again gives a new item. Word of the two can arrive
// in any order.
func TestFollowingAgain(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	w.settle()
	old := followsDoc(t, w, "https://alice.test/followers.json").Items[0].URL
	check(t, bob.app.Unfollow(ctx, "alice.test"))
	w.advance(time.Minute)
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	var current string
	check(t, bob.app.DB().QueryRow(`SELECT id FROM items WHERE type = 'follow'`).Scan(&current))
	current = "https://bob.test/posts/" + current

	for _, source := range []string{current, old} {
		check(t, alice.app.ReceiveWebmention(ctx, "bob.test", source, "https://alice.test/"))
		alice.app.ProcessInbox(ctx)
	}
	if got := followsDoc(t, w, "https://alice.test/followers.json"); got.Total != 1 || got.Items[0].URL != current {
		t.Errorf("alice's followers = %+v, want bob's new follow", got)
	}
}

// Word that someone stopped can get lost. The owner's list is checked again
// when they look at it.
func TestLostUnfollowIsNoticed(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(w.get("carol").app.Follow(ctx, "alice.test", new(false)))
	w.settle()
	check(t, bob.app.Unfollow(ctx, "alice.test"))
	_, err := bob.app.DB().Exec(`DELETE FROM outbox`)
	check(t, err)
	// A domain that answers nothing of Atoll's proves nothing.
	w.hosts["carol.test"] = http.NotFoundHandler()
	w.advance(time.Hour)
	if got := must[[]app.Connection](t)(alice.app.Followers(ctx)); len(got) != 1 || got[0].Domain != "carol.test" {
		t.Errorf("followers = %+v, want carol alone", got)
	}
}

func TestFollowersOfOthersAreChecked(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	carol := w.get("carol")
	must[*app.Connection](t)(w.get("bob").app.Follow(ctx, "alice.test", new(false)))
	w.settle()

	// Alice's instance makes up Dave, Carol herself and an item on another domain.
	real := w.hosts["alice.test"]
	w.hosts["alice.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/followers.json" {
			real.ServeHTTP(rw, r)
			return
		}
		doc := must[*wire.Follows](t)(w.get("alice").app.FollowsDocument(ctx, app.ListFollowers, ""))
		doc.Items = append(doc.Items,
			wire.Follow{Domain: "dave.test", URL: "https://dave.test/posts/madeup"},
			wire.Follow{Domain: "carol.test", URL: "https://carol.test/posts/madeup"},
			wire.Follow{Domain: "gone.test", URL: "https://gone.test/posts/whatever"},
			wire.Follow{Domain: "erin.test", URL: "https://dave.test/posts/other"})
		doc.Total = 9000
		json.NewEncoder(rw).Encode(doc)
	})
	// Looking at the list does not tell those on it who looks.
	bobUp := w.hosts["bob.test"]
	w.hosts["bob.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if by := r.Header.Get("Signature-Agent"); by != "" {
			t.Errorf("bob learns that %s looks at alice's followers", by)
		}
		bobUp.ServeHTTP(rw, r)
	})
	list := must[*app.FollowList](t)(carol.app.PersonFollows(ctx, "alice.test", app.ListFollowers, ""))
	var got []string
	for _, p := range list.People {
		mark := map[[2]bool]string{{false, false}: "ok", {true, false}: "failed", {false, true}: "unverifiable"}[[2]bool{p.Unconfirmed, p.Unverifiable}]
		got = append(got, p.Domain+" "+mark)
	}
	if s := strings.Join(got, ", "); s != "bob.test ok, dave.test failed, carol.test failed, gone.test unverifiable" {
		t.Errorf("alice's followers: %s", s)
	}
	if list.Total != 4 {
		t.Errorf("total = %d, want the entries counted", list.Total)
	}
}

func TestFollowersArePaged(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	for i := range 120 {
		_, err := alice.app.DB().Exec(`INSERT INTO followers (domain, source, followed_at) VALUES (?, ?, ?)`,
			fmt.Sprintf("p%d.test", i), fmt.Sprintf("https://p%d.test/posts/x", i), i/7)
		check(t, err)
	}
	seen := map[string]bool{}
	pages, next := 0, ""
	for {
		list := must[*app.FollowList](t)(w.get("bob").app.PersonFollows(ctx, "alice.test", app.ListFollowers, next))
		pages++
		for _, p := range list.People {
			seen[p.Domain] = true
		}
		if list.Total != 120 {
			t.Errorf("total = %d", list.Total)
		}
		if next = list.Next; next == "" {
			break
		}
	}
	if pages != 3 || len(seen) != 120 {
		t.Errorf("%d people on %d pages, want 120 on 3", len(seen), pages)
	}
	if _, err := w.get("bob").app.PersonFollows(ctx, "alice.test", app.ListFollowers, "https://elsewhere.test/followers.json"); err == nil {
		t.Error("followed a page to another domain")
	}
}
