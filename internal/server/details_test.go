package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func TestProfileDetails(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	w.hosts["code.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		rw.Write([]byte(`<html><body><a rel="nofollow me" href="https://alice.test">alice.test</a></body></html>`))
	})
	w.hosts["photos.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		rw.Write([]byte(`<html><body><a href="https://alice.test/">alice.test</a></body></html>`))
	})

	for _, bad := range []app.Detail{
		{Field: "pronouns", Value: "she/her"},
		{Field: "x-crag", Value: "Sintra"},
		{Field: "x-Crag", Label: "Crag", Value: "Sintra"},
		{Field: "birthday", Value: "1990-02-30"},
		{Field: "birthday", Value: "May 14"},
		{Field: "timezone", Value: "Lisbon"},
		{Field: "language", Value: "not a language"},
		{Field: "link", Value: "javascript:alert(1)"},
		{Field: "location", Value: "  "},
		{Field: "location", Value: "Lisbon", Audience: "direct"},
	} {
		if _, err := alice.app.SetDetails(ctx, []app.Detail{bad}); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}

	must[*app.Connection](t)(alice.app.Follow(ctx, "bob.test", new(false)))
	w.settle()
	before := len(must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{Since: "2020-01-01T00:00:00Z"})).Items)
	set := must[[]app.Detail](t)(alice.app.SetDetails(ctx, []app.Detail{
		{Field: "location", Value: " Lisbon,\n Portugal "},
		{Field: "birthday", Value: "--02-29"},
		{Field: "language", Value: "PT-br"},
		{Field: "x-favourite-crag", Label: "Favourite crag", Value: "Sintra"},
		{Field: "link", Value: "https://code.test/alice"},
		{Field: "link", Value: "https://photos.test/alice"},
		{Field: "company", Value: "Acme", Audience: "direct", To: []string{"carol.test"}},
	}))
	if set[0].Value != "Lisbon, Portugal" || set[0].Audience != "public" || set[1].Audience != "following" || set[2].Value != "pt-BR" {
		t.Errorf("stored %+v", set)
	}
	w.settle()
	if after := len(must[*wire.Feed](t)(alice.app.Feed(ctx, app.FeedQuery{Since: "2020-01-01T00:00:00Z"})).Items); after != before {
		t.Errorf("changing details published %d items", after-before)
	}

	fields := func(list []app.PersonDetail) (out []string) {
		for _, d := range list {
			out = append(out, d.Field)
		}
		return out
	}
	anonymous := readJSON[wire.Profile](t, w.fetch("GET", "https://alice.test/profile.json", "", ""))
	if len(anonymous.Details) != 5 || anonymous.Details[1].Field != "language" {
		t.Errorf("everyone sees %+v", anonymous.Details)
	}

	res := w.fetch("GET", "https://alice.test/", "", "")
	page, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(page), `rel="me" href="https://code.test/alice"`) || strings.Contains(string(page), "Acme") {
		t.Errorf("alice's page shows details as\n%s", page)
	}

	seen := must[*app.PersonProfile](t)(bob.app.PersonProfile(ctx, "alice.test")).Details
	if got := fields(seen); len(got) != 6 || got[1] != "birthday" || !seen[1].Restricted || seen[0].Restricted {
		t.Errorf("bob sees %+v", seen)
	}
	if seen[3].Label != "Favourite crag" || !seen[4].Verified || seen[5].Verified {
		t.Errorf("bob sees %+v", seen)
	}
	seen = must[*app.PersonProfile](t)(carol.app.PersonProfile(ctx, "alice.test")).Details
	if got := fields(seen); len(got) != 6 || got[1] != "language" || got[5] != "company" || !seen[5].Restricted {
		t.Errorf("carol sees %+v", seen)
	}
	if own := must[*app.PersonProfile](t)(alice.app.PersonProfile(ctx, "alice.test")).Details; len(own) != 7 {
		t.Errorf("alice sees %d of her own details", len(own))
	}
	if none := must[*app.PersonProfile](t)(alice.app.PersonProfile(ctx, "bob.test")).Details; len(none) != 0 {
		t.Errorf("bob has details %+v", none)
	}
}
