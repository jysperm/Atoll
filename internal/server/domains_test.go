package server

import (
	"net/http"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// staticDoc is a site that serves nothing but an instance document.
func staticDoc(doc string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/atoll" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(doc))
	})
}

func TestRedirectedDomain(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	w.hosts["www.alice.test"] = staticDoc(`{"atoll": "0.1", "redirect_to": "alice.test"}`)
	w.hosts["older.test"] = staticDoc(`{"atoll": "0.1", "redirect_to": "www.alice.test"}`)
	w.hosts["loop1.test"] = staticDoc(`{"atoll": "0.1", "redirect_to": "loop2.test"}`)
	w.hosts["loop2.test"] = staticDoc(`{"atoll": "0.1", "redirect_to": "loop1.test"}`)
	w.hosts["fake.test"] = staticDoc(`{"atoll": "0.1", "domain": "bob.test", "redirect_to": "alice.test"}`)

	if c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "older.test")); c.Domain != "alice.test" || !c.Atoll {
		t.Errorf("looking up a redirecting domain found %+v, want alice.test", c)
	}
	if c := must[*app.Connection](t)(bob.app.Follow(ctx, "www.alice.test", new(false))); c.Domain != "alice.test" || !c.Following {
		t.Errorf("following a redirecting domain gave %+v, want alice.test", c)
	}
	if list := must[[]app.Connection](t)(bob.app.Following(ctx)); len(list) != 1 || list[0].Domain != "alice.test" {
		t.Errorf("bob follows %+v, want alice.test alone", list)
	}
	if _, err := bob.app.Follow(ctx, "loop1.test", new(false)); err == nil {
		t.Error("followed a domain that redirects in a loop")
	}
	if c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "fake.test")); c.Domain != "fake.test" || c.Atoll {
		t.Errorf("a document of another domain was believed: %+v", c)
	}
	if _, err := alice.app.Follow(ctx, "www.alice.test", new(false)); err == nil {
		t.Error("alice followed herself through a redirect")
	}

	group := must[*app.Group](t)(bob.app.CreateGroup(ctx, app.GroupInput{Slug: "harbour", Name: "Harbour"}))
	check(t, bob.app.InviteToGroup(ctx, group.URL, "www.alice.test"))
	if g := must[*app.Group](t)(bob.app.GroupDetail(ctx, group.URL)); memberStatus(g, "alice.test") != "invited" {
		t.Errorf("members = %+v, want alice.test invited", g.Members)
	}

	// Those who already follow a domain keep it when it starts to redirect.
	w.hosts["alice.test"] = staticDoc(`{"atoll": "0.1", "domain": "alice.test", "redirect_to": "carol.test"}`)
	w.settle()
	w.settle()
	if c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "alice.test")); c.Domain != "alice.test" || !c.Following {
		t.Errorf("bob's view of alice = %+v, want her own domain", c)
	}
}

func TestMovedDomain(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice, bob, carol, dave := w.get("alice"), w.get("bob"), w.get("carol"), w.get("dave")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	must[*app.Connection](t)(carol.app.Follow(ctx, "alice.test", new(true)))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "from the old place"}))
	w.settle()

	moved := func(in *instance) []string {
		var out []string
		for _, n := range must[*app.NotificationList](t)(in.app.Notifications(ctx, "", 0)).Notifications {
			if n.Kind == "moved" {
				out = append(out, n.Actor.Domain+" > "+n.MovedTo)
			}
		}
		return out
	}
	later := func() { w.settle(); w.settle() }

	// The old domain's word alone is not enough.
	setTo := func(domain string) error {
		_, err := alice.app.UpdateProfile(ctx, app.ProfileUpdate{MovedTo: &domain})
		return err
	}
	check(t, setTo("carol.test"))
	later()
	if got := moved(bob); len(got) != 0 {
		t.Errorf("bob was told %q before carol.test confirmed it", got)
	}
	if c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "alice.test")); c.MovedTo != "" {
		t.Errorf("an unconfirmed move is shown: %+v", c)
	}

	setFrom := func(domains ...string) {
		_, err := carol.app.UpdateProfile(ctx, app.ProfileUpdate{MovedFrom: &domains})
		check(t, err)
	}
	setFrom("alice.test")
	later()
	for _, in := range []*instance{bob, carol} { // carol.test is the new domain itself
		if got := moved(in); len(got) != 1 || got[0] != "alice.test > carol.test" {
			t.Errorf("%s was told %q, want one note that alice moved", in.domain, got)
		}
	}
	// Only the owner decides whom to follow, and the old domain stays as it was.
	c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "alice.test"))
	if c.Domain != "alice.test" || c.MovedTo != "carol.test" || !c.Following {
		t.Errorf("bob's view of alice = %+v", c)
	}
	if list := must[[]app.Connection](t)(bob.app.Following(ctx)); len(list) != 1 || list[0].MovedTo != "carol.test" {
		t.Errorf("bob follows %+v, want alice alone, marked as moved", list)
	}
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "still here"}))
	w.settle()
	wantTexts(t, timelineTexts(t, bob, app.TimelineQuery{}), []string{"from the old place", "still here"}, nil)

	// A new domain that is down for a while does not undo the move.
	up := w.hosts["carol.test"]
	delete(w.hosts, "carol.test")
	later()
	w.hosts["carol.test"] = up
	if got := moved(bob); len(got) != 1 {
		t.Errorf("bob is told %q while carol.test is down", got)
	}

	// Someone who follows later is not notified, but sees it on looking her up.
	if c := must[*app.Connection](t)(dave.app.Follow(ctx, "alice.test", new(false))); c.Domain != "alice.test" || c.MovedTo != "carol.test" {
		t.Errorf("dave's view of alice = %+v", c)
	}
	w.settle()
	if got := moved(dave); len(got) != 0 {
		t.Errorf("dave was told %q", got)
	}

	// Either side can take it back.
	for _, undo := range []func(){func() { setFrom() }, func() { check(t, setTo("")) }} {
		undo()
		later()
		if got := moved(bob); len(got) != 0 {
			t.Errorf("bob is still told %q", got)
		}
		if n := bob.app.UnreadNotifications(ctx); n != 0 {
			t.Errorf("bob has %d unread notifications for a move taken back", n)
		}
		setFrom("alice.test")
		check(t, setTo("carol.test"))
		later()
		if got := moved(bob); len(got) != 1 {
			t.Errorf("bob is told %q, want the move again", got)
		}
	}
	for _, domain := range []string{"alice.test", "nowhere.test", "not a domain"} {
		if setTo(domain) == nil {
			t.Errorf("alice could say she moved to %q", domain)
		}
	}
}

// A domain whose owner left may serve nothing but the document.
func TestMovedDomainWithoutInstance(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	bob := w.get("bob")
	must[*app.Connection](t)(bob.app.Follow(ctx, "alice.test", new(false)))
	w.settle()
	w.hosts["alice.test"] = staticDoc(`{"atoll": "0.1", "domain": "alice.test", "name": "Alice", "moved_to": "new.test"}`)
	w.hosts["new.test"] = staticDoc(`{"atoll": "0.1", "domain": "new.test", "moved_from": ["alice.test"]}`)
	w.settle()
	w.settle()
	if c := must[*app.Connection](t)(bob.app.LookupPerson(ctx, "alice.test")); c.MovedTo != "new.test" || c.LastError == "" {
		t.Errorf("bob's view of alice = %+v, want her marked as moved", c)
	}
}

// A reverse proxy in front of an instance that is down may answer 404 to
// everything. That must not be taken for the deletion of what is behind it.
func TestProxyInFrontOfAStoppedInstance(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "low tide"}))
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "seen it", Refs: []wire.Ref{{Rel: "reply", URL: post.URL}}}))
	must[*app.OwnReaction](t)(bob.app.React(ctx, app.ReactInput{URL: post.URL, Emoji: "👀", Public: true}))
	group := must[*app.Group](t)(bob.app.CreateGroup(ctx, app.GroupInput{Slug: "harbour", Name: "Harbour"}))
	check(t, bob.app.InviteToGroup(ctx, group.URL, "alice.test"))
	w.settle()
	must[*app.Group](t)(alice.app.JoinGroup(ctx, group.URL))
	w.settle()

	w.hosts["bob.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusNotFound)
		rw.Write([]byte(`{"error": "no route"}`))
	})
	w.settle()
	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if len(thread.Replies) != 1 || thread.Post.Counts == nil || len(thread.Post.Counts.Reactions) != 1 {
		t.Errorf("while bob is down the post has %d replies and counts %+v, want both kept", len(thread.Replies), thread.Post.Counts)
	}
	if list := must[[]*app.Group](t)(alice.app.Groups(ctx)); len(list) != 1 || list[0].Status != "active" {
		t.Errorf("while bob is down alice's groups are %+v, want harbour", list)
	}

	// What alice says meanwhile arrives once bob is back.
	check(t, alice.app.Unfollow(ctx, "bob.test"))
	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "are you there?", Audience: "direct", To: []string{"bob.test"},
		Refs: []wire.Ref{{Rel: "mention", URL: "https://bob.test/"}}}))
	check(t, alice.app.Refresh(ctx))
	w.hosts["bob.test"] = bob.handler
	w.settle()
	found := false
	for _, n := range must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0)).Notifications {
		found = found || n.Kind == "mention"
	}
	if !found {
		t.Error("a message sent while bob was down never arrived")
	}
}
