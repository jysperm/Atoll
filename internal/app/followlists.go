package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// The two lists every instance publishes about its owner, by the last part of
// their address.
const (
	ListFollowers = "followers"
	ListFollowing = "following"

	followsPageSize = 50
	// The most entries read from one page of another instance.
	maxFollowsPage = 500
)

// FollowsDocument is one page of who follows the owner, or of whom the owner
// follows. The latter only says how many, unless the owner shows the list;
// people followed silently are left out of both.
func (a *App) FollowsDocument(ctx context.Context, list, before string) (*wire.Follows, error) {
	// key breaks ties between entries of the same moment.
	from, at, key := `followers`, `followed_at`, `domain`
	columns := `domain, source, followed_at, domain`
	if list == ListFollowing {
		from, at, key = `items i JOIN item_refs ir ON ir.item_id = i.id AND ir.rel = 'follow'`, `i.published_at`, `i.id`
		columns = `ir.url, i.id, i.published_at, i.id`
	}
	out := &wire.Follows{}
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+from).Scan(&out.Total); err != nil {
		return nil, err
	}
	if list == ListFollowing && !a.Profile(ctx).ShowFollowing {
		return out, nil
	}

	where, args := ``, []any{}
	if before != "" {
		t, k, err := parsePageCursor(before)
		if err != nil {
			return nil, err
		}
		where, args = ` WHERE (`+at+`, `+key+`) < (?, ?)`, []any{t, k}
	}
	last := ""
	err := a.each(ctx, `SELECT `+columns+` FROM `+from+where+` ORDER BY `+at+` DESC, `+key+` DESC LIMIT ?`,
		append(args, followsPageSize+1), func(s scanner) error {
			var f wire.Follow
			var published int64
			var k string
			if err := s.Scan(&f.Domain, &f.URL, &published, &k); err != nil {
				return err
			}
			if len(out.Items) == followsPageSize {
				out.NextURL = a.cfg.BaseURL() + "/" + list + ".json?" + url.Values{"before": {last}}.Encode()
				return nil
			}
			if list == ListFollowing {
				f.Domain, _ = a.domainOfHome(f.Domain)
				f.URL = a.itemURL(f.URL)
			}
			f.Date = wire.FormatTime(published)
			out.Items = append(out.Items, f)
			last = pageCursor(published, k)
			return nil
		})
	return out, err
}

// followsOf gets a page of one of the two lists of any person. page is the
// address of a later page, as the one before it gave.
func (a *App) followsOf(ctx context.Context, domain, list, page string) (*wire.Follows, error) {
	first := page == ""
	if first {
		page = a.origin(domain) + "/" + list + ".json"
	}
	valid := func(address string) (*url.URL, bool) {
		u, err := url.Parse(address)
		return u, err == nil && a.hostOf(address) == domain && u.Path == "/"+list+".json"
	}
	u, ok := valid(page)
	if !ok {
		return nil, invalid("invalid page cursor")
	}
	if a.isSelf(domain) {
		return a.FollowsDocument(ctx, list, u.Query().Get("before"))
	}

	var doc wire.Follows
	// Unsigned: everyone gets the same, so there is no need to say who asks.
	status, err := a.getJSON(ctx, page, false, &doc)
	if err != nil || status != http.StatusOK {
		return nil, &Error{Status: http.StatusBadGateway, Message: "could not get the " + list + " list of " + domain}
	}
	if _, ok := valid(doc.NextURL); !ok {
		doc.NextURL = ""
	}
	seen := map[string]bool{}
	doc.Items = slices.DeleteFunc(doc.Items[:min(len(doc.Items), maxFollowsPage)], func(f wire.Follow) bool {
		d, err := a.NormalizeDomain(f.Domain)
		author := domain
		if list == ListFollowers {
			author = d
		}
		_, isItem := a.remoteItemID(author, f.URL)
		if err != nil || d != f.Domain || d == domain || !isItem || seen[d] {
			return true
		}
		seen[d] = true
		return false
	})
	// The number is that instance's word. Where the whole list is at hand,
	// its entries are counted instead; followers always have to be listed.
	if first && doc.NextURL == "" && (list == ListFollowers || len(doc.Items) > 0) {
		doc.Total = len(doc.Items)
	}
	doc.Total = max(doc.Total, len(doc.Items))
	return &doc, nil
}

type FollowCounts struct {
	Following     int  `json:"following" jsonschema:"how many people they follow, according to themselves"`
	Followers     int  `json:"followers"`
	ShowFollowing bool `json:"show_following" jsonschema:"whom they follow can be listed, not only counted"`
	Groups        int  `json:"groups" jsonschema:"how many groups they are in, 0 if they do not show it. Of private ones, only those the owner is in too are counted."`
}

// FollowCounts tells how many people someone follows and is followed by, and
// how many groups they are in, as far as everyone can know.
func (a *App) FollowCounts(ctx context.Context, domain string) (*FollowCounts, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	docs := [2]*wire.Follows{}
	errs := [2]error{}
	lists := []string{ListFollowing, ListFollowers}
	var groups []string
	a.parallel(append(lists, "groups"), func(list string) {
		if list == "groups" {
			// The other numbers are of use without this one.
			groups, _ = a.groupsShownBy(ctx, domain)
			return
		}
		i := slices.Index(lists, list)
		docs[i], errs[i] = a.followsOf(ctx, domain, list, "")
	})
	if err := errors.Join(errs[:]...); err != nil {
		return nil, errs[slices.IndexFunc(errs[:], func(e error) bool { return e != nil })]
	}
	return &FollowCounts{Following: docs[0].Total, Followers: docs[1].Total, ShowFollowing: len(docs[0].Items) > 0, Groups: len(groups)}, nil
}

type ListedPerson struct {
	Person
	// The person's instance lists them, but their own does not agree.
	Unconfirmed  bool `json:"unconfirmed,omitempty" jsonschema:"verification failed: this person's own instance does not say that they follow, so they stopped or never did"`
	Unverifiable bool `json:"unverifiable,omitempty" jsonschema:"this person's own instance could not be reached to verify that they follow"`
}

type FollowList struct {
	Total  int            `json:"total"`
	People []ListedPerson `json:"people"`
	Next   string         `json:"next,omitempty" jsonschema:"pass as 'before' to get the next page; absent on the last page"`
}

// PersonFollows lists who follows someone, or whom they follow, as far as
// everyone can know. That someone follows is confirmed with their own
// instance; whom a person follows is for that person to say.
func (a *App) PersonFollows(ctx context.Context, domain, list, before string) (*FollowList, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	if a.isSelf(domain) {
		return a.PublicFollows(ctx, list, before)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	doc, err := a.followsOf(ctx, domain, list, before)
	if err != nil {
		return nil, err
	}
	found := map[string]checked{}
	if list == ListFollowers {
		urls := make([]string, len(doc.Items))
		for i, f := range doc.Items {
			urls[i] = f.URL
		}
		found = a.checkListed(ctx, wire.RelFollow, a.homeOf(domain), urls)
		for _, f := range doc.Items {
			if a.isSelf(f.Domain) {
				_, err := a.OwnPost(ctx, f.URL)
				found[f.URL] = checked{confirmed: !errors.Is(err, ErrNotFound)}
			}
		}
	}
	return a.followList(ctx, doc, found, true)
}

// PublicFollows is the same about the owner.
func (a *App) PublicFollows(ctx context.Context, list, before string) (*FollowList, error) {
	doc, err := a.followsOf(ctx, a.cfg.Domain, list, before)
	if err != nil {
		return nil, err
	}
	return a.followList(ctx, doc, nil, false)
}

func (a *App) followList(ctx context.Context, doc *wire.Follows, found map[string]checked, fetchNames bool) (*FollowList, error) {
	domains := make([]string, len(doc.Items))
	for i, f := range doc.Items {
		domains[i] = f.Domain
	}
	if fetchNames {
		a.parallel(domains[:min(len(domains), followsPageSize)], func(d string) { a.peer(ctx, d, peerDocMaxAge) })
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return nil, err
	}
	out := &FollowList{Total: doc.Total, People: []ListedPerson{}, Next: doc.NextURL}
	for _, f := range doc.Items {
		c, asked := found[f.URL]
		out.People = append(out.People, ListedPerson{Person: people[f.Domain], Unconfirmed: asked && !c.confirmed && !c.unanswered, Unverifiable: c.unanswered})
	}
	return out, nil
}
