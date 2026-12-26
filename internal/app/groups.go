package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jysperm/Atoll/internal/wire"
)

// The owner's relation to a group, and a member's state in a group the owner runs.
const (
	statusInvited   = "invited"
	statusRequested = "requested"
	statusActive    = "active"
	statusLeft      = "left"
	statusRemoved   = "removed"
)

type Group struct {
	URL           string        `json:"url"`
	Owner         Person        `json:"owner"`
	Mine          bool          `json:"mine" jsonschema:"the owner of this instance runs the group"`
	Name          string        `json:"name"`
	Summary       string        `json:"summary,omitempty"`
	SummaryHTML   string        `json:"summary_html,omitempty"`
	Icon          string        `json:"icon,omitempty"`
	Visibility    string        `json:"visibility" jsonschema:"public or private; governs who may read what is posted in the group"`
	JoinMode      string        `json:"join" jsonschema:"invite, or request when people may ask to join"`
	MembersPublic bool          `json:"members_public" jsonschema:"whether non-members can see the member list"`
	Status        string        `json:"status,omitempty" jsonschema:"the owner's relation to the group: invited, requested, active, left or removed; empty for a group the owner has no relation to"`
	Members       []GroupMember `json:"members,omitempty"`
	MemberCount   int           `json:"member_count,omitempty" jsonschema:"in group_list, how many active members the group has"`
}

type GroupMember struct {
	Person
	Status string `json:"status" jsonschema:"active, invited or requested"`
}

func (a *App) group(ctx context.Context, groupURL string) (*Group, error) {
	g := &Group{}
	err := a.db.QueryRowContext(ctx, `
		SELECT url, owner, mine, name, summary, icon, visibility, join_mode, members_public, status
		FROM groups WHERE url = ?`, groupURL).
		Scan(&g.URL, &g.Owner.Domain, &g.Mine, &g.Name, &g.Summary, &g.Icon, &g.Visibility, &g.JoinMode, &g.MembersPublic, &g.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	g.Owner = a.person(ctx, g.Owner.Domain)
	if g.Mine && g.Icon != "" {
		// Stored as the address of the original.
		id, _, _ := strings.Cut(path.Base(g.Icon), ".")
		if small, err := a.avatarURL(ctx, id); err == nil {
			g.Icon = small
		}
	}
	return g, nil
}

// activeGroup returns a group the owner may post in.
func (a *App) activeGroup(ctx context.Context, groupURL string) (*Group, error) {
	if groupURL == "" {
		return nil, invalid("a group URL is required")
	}
	g, err := a.group(ctx, groupURL)
	if errors.Is(err, ErrNotFound) || (err == nil && g.Status != statusActive) {
		return nil, invalid("you are not a member of %s", groupURL)
	}
	return g, err
}

func (a *App) isMember(ctx context.Context, groupURL, domain string) bool {
	var one int
	err := a.db.QueryRowContext(ctx,
		`SELECT 1 FROM group_members WHERE group_url = ? AND domain = ? AND status = 'active'`, groupURL, domain).Scan(&one)
	return err == nil
}

// mayKnowGroup reports whether a requester may learn that one of the owner's
// groups exists. A private one is known to its members and to those invited.
func (a *App) mayKnowGroup(ctx context.Context, g *Group, requester string) (bool, error) {
	if g.Visibility == "public" || a.isSelf(requester) {
		return true, nil
	}
	var known bool
	err := a.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM group_members WHERE group_url = ? AND domain = ? AND status IN ('active', 'invited'))`,
		g.URL, requester).Scan(&known)
	return known, err
}

// servesGroupTo decides whether a feed request for a group gets that group's
// content. The answer for "no" must not differ from an empty group.
func (a *App) servesGroupTo(ctx context.Context, groupURL, requester string) bool {
	g, err := a.group(ctx, groupURL)
	if err != nil || g.Status != statusActive {
		return false
	}
	if g.Visibility == "public" {
		return true
	}
	if requester == "" {
		return false
	}
	if a.isMember(ctx, groupURL, requester) {
		return true
	}
	if g.Mine {
		return false
	}
	// The requester may have joined since the member list was last copied.
	a.refreshGroup(ctx, groupURL, 30*time.Second)
	return a.isMember(ctx, groupURL, requester)
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

type GroupInput struct {
	Slug          string `json:"slug" jsonschema:"the last part of the group's URL, such as reef-divers: lowercase letters, digits and hyphens. It can never be changed, unlike the name, so let the owner choose it."`
	Name          string `json:"name"`
	Summary       string `json:"summary,omitempty" jsonschema:"what the group is about, in Markdown, of which links, mentions, emphasis, inline code and lists are shown"`
	Icon          string `json:"icon,omitempty" jsonschema:"id of an uploaded image"`
	Visibility    string `json:"visibility,omitempty" jsonschema:"private (default): only members and people invited can see that the group exists. public: anyone can read it."`
	JoinMode      string `json:"join,omitempty" jsonschema:"invite (default): the owner adds people. request, for public groups only: people may also ask to join and the owner approves."`
	MembersPublic bool   `json:"members_public,omitempty" jsonschema:"let non-members see the member list; public groups only"`
}

func (a *App) CreateGroup(ctx context.Context, in GroupInput) (*Group, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, invalid("the group name must be between 1 and 100 characters")
	}
	slug := strings.TrimSpace(in.Slug)
	if !slugPattern.MatchString(slug) {
		return nil, invalid("the last part of the group's URL must be 1 to 64 lowercase letters, digits and hyphens, such as reef-divers")
	}
	visibility, joinMode, err := groupSettings(in.Visibility, in.JoinMode, "private", "invite")
	if err != nil {
		return nil, err
	}
	if visibility == "private" && in.MembersPublic {
		return nil, errPrivateMembers
	}
	icon, err := a.groupIcon(ctx, in.Icon)
	if err != nil {
		return nil, err
	}
	groupURL := a.groupURL(slug)
	now := a.nowMs()
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var one int
		if tx.QueryRowContext(ctx, `SELECT 1 FROM groups WHERE url = ?`, groupURL).Scan(&one) == nil {
			return invalid("you already have a group at %s", groupURL)
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO groups (url, owner, mine, name, summary, icon, visibility, join_mode, members_public, status, created_at)
			VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, 'active', ?)`,
			groupURL, a.cfg.Domain, name, clip(strings.TrimSpace(in.Summary), 1000), icon, visibility, joinMode, in.MembersPublic, now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO group_members (group_url, domain, status, event_at, active_since) VALUES (?, ?, 'active', ?, ?)`,
			groupURL, a.cfg.Domain, now, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.GroupDetail(ctx, groupURL)
}

var errPrivateMembers = invalid("only a public group can show its member list to everyone")

func groupSettings(visibility, joinMode, defaultVisibility, defaultJoin string) (string, string, error) {
	if visibility == "" {
		visibility = defaultVisibility
	}
	if joinMode == "" {
		joinMode = defaultJoin
	}
	if visibility != "public" && visibility != "private" {
		return "", "", invalid("visibility must be public or private")
	}
	if joinMode != "invite" && joinMode != "request" {
		return "", "", invalid("join must be invite or request")
	}
	if visibility == "private" && joinMode == "request" {
		return "", "", invalid("only a public group can take requests to join")
	}
	return visibility, joinMode, nil
}

// groupIcon returns what to store as the icon of a group.
func (a *App) groupIcon(ctx context.Context, mediaID string) (string, error) {
	if mediaID == "" {
		return "", nil
	}
	if err := a.publishMedia(ctx, mediaID); err != nil {
		return "", err
	}
	var ext string
	if err := a.db.QueryRowContext(ctx, `SELECT ext FROM media WHERE id = ?`, mediaID).Scan(&ext); err != nil {
		return "", err
	}
	return a.mediaURL(mediaID, ext), nil
}

type GroupUpdate struct {
	URL           string  `json:"url" jsonschema:"URL of a group the owner runs"`
	Name          *string `json:"name,omitempty"`
	Summary       *string `json:"summary,omitempty"`
	Icon          *string `json:"icon,omitempty" jsonschema:"id of an uploaded image, or an empty string to remove the icon"`
	Visibility    *string `json:"visibility,omitempty"`
	JoinMode      *string `json:"join,omitempty"`
	MembersPublic *bool   `json:"members_public,omitempty"`
}

func (a *App) UpdateGroup(ctx context.Context, in GroupUpdate) (*Group, error) {
	g, err := a.ownGroup(ctx, in.URL)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		if g.Name = strings.TrimSpace(*in.Name); g.Name == "" || len(g.Name) > 100 {
			return nil, invalid("the group name must be between 1 and 100 characters")
		}
	}
	if in.Summary != nil {
		g.Summary = clip(strings.TrimSpace(*in.Summary), 1000)
	}
	var icon *string // null leaves it as it is
	if in.Icon != nil {
		stored, err := a.groupIcon(ctx, *in.Icon)
		if err != nil {
			return nil, err
		}
		icon = &stored
	}
	if in.Visibility != nil {
		if g.Visibility = *in.Visibility; g.Visibility == "private" {
			g.JoinMode, g.MembersPublic = "invite", false
		}
	}
	if in.JoinMode != nil {
		g.JoinMode = *in.JoinMode
	}
	if g.Visibility, g.JoinMode, err = groupSettings(g.Visibility, g.JoinMode, "private", "invite"); err != nil {
		return nil, err
	}
	if in.MembersPublic != nil {
		if g.MembersPublic = *in.MembersPublic; g.MembersPublic && g.Visibility == "private" {
			return nil, errPrivateMembers
		}
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE groups SET name = ?, summary = ?, icon = COALESCE(?, icon), visibility = ?, join_mode = ?, members_public = ? WHERE url = ?`,
			g.Name, g.Summary, icon, g.Visibility, g.JoinMode, g.MembersPublic, g.URL)
		if err != nil || g.Visibility == "public" {
			return err
		}
		// Whoever asked to join while the group was public can no longer see it.
		_, err = tx.ExecContext(ctx, `DELETE FROM group_members WHERE group_url = ? AND status = 'requested'`, g.URL)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.GroupDetail(ctx, g.URL)
}

func (a *App) ownGroup(ctx context.Context, groupURL string) (*Group, error) {
	g, err := a.group(ctx, groupURL)
	if err != nil {
		return nil, err
	}
	if !g.Mine {
		return nil, invalid("only the owner of a group can do this")
	}
	return g, nil
}

// DeleteGroup removes a group the owner runs. Its document stops being
// served, which is how members' instances learn it is gone.
func (a *App) DeleteGroup(ctx context.Context, groupURL string) error {
	g, err := a.ownGroup(ctx, groupURL)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		return a.forgetGroup(ctx, tx, g.URL, true)
	})
}

// forgetGroup drops everything pulled for a group, and the group itself when
// remove is set.
func (a *App) forgetGroup(ctx context.Context, tx *sql.Tx, groupURL string, remove bool) error {
	stmts := []string{
		`DELETE FROM sources WHERE group_url = ?`,
		`DELETE FROM remote_items WHERE group_url = ?`,
	}
	if remove {
		stmts = append(stmts, `DELETE FROM groups WHERE url = ?`)
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s, groupURL); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) Groups(ctx context.Context) ([]*Group, error) {
	var urls []string
	err := a.each(ctx, `
		SELECT url FROM groups WHERE status IN ('active', 'invited', 'requested')
		ORDER BY CASE status WHEN 'invited' THEN 0 WHEN 'requested' THEN 1 ELSE 2 END, name COLLATE NOCASE`, nil,
		func(s scanner) error {
			var u string
			if err := s.Scan(&u); err != nil {
				return err
			}
			urls = append(urls, u)
			return nil
		})
	if err != nil {
		return nil, err
	}
	groups := make([]*Group, 0, len(urls))
	for _, u := range urls {
		g, err := a.group(ctx, u)
		if err != nil {
			return nil, err
		}
		members, err := a.activeMembers(ctx, u)
		if err != nil {
			return nil, err
		}
		g.MemberCount = len(members)
		g.SummaryHTML = a.RenderSummary(ctx, g.Summary)
		groups = append(groups, g)
	}
	return groups, nil
}

// GroupDetail returns a group with its members. A group this instance has
// never heard of is looked up at its owner's instance.
func (a *App) GroupDetail(ctx context.Context, groupURL string) (*Group, error) {
	groupURL = strings.TrimSpace(groupURL)
	g, err := a.group(ctx, groupURL)
	// Of a group known only by name, the members are not kept here.
	if errors.Is(err, ErrNotFound) || err == nil && g.Status == "" && !g.Mine {
		doc, err := a.fetchGroupDoc(ctx, groupURL)
		if err != nil {
			return nil, err
		}
		g = &Group{URL: doc.ID, Owner: a.person(ctx, doc.Owner), Name: doc.Name, Summary: doc.Summary, Icon: doc.Icon,
			SummaryHTML: a.RenderSummary(ctx, doc.Summary), Visibility: doc.Visibility, JoinMode: doc.Join, MembersPublic: len(doc.Members) > 0}
		people, _ := a.people(ctx, doc.Members)
		for _, d := range doc.Members {
			g.Members = append(g.Members, GroupMember{Person: people[d], Status: statusActive})
		}
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	g.SummaryHTML = a.RenderSummary(ctx, g.Summary)

	where := `status = 'active'`
	if g.Mine {
		where = `status IN ('active', 'invited', 'requested')`
	}
	var domains, statuses []string
	err = a.each(ctx, `SELECT domain, status FROM group_members WHERE group_url = ? AND `+where+`
		ORDER BY CASE status WHEN 'requested' THEN 0 WHEN 'active' THEN 1 ELSE 2 END, event_at, domain`, []any{groupURL},
		func(s scanner) error {
			var d, st string
			if err := s.Scan(&d, &st); err != nil {
				return err
			}
			domains, statuses = append(domains, d), append(statuses, st)
			return nil
		})
	if err != nil {
		return nil, err
	}
	people, err := a.people(ctx, domains)
	if err != nil {
		return nil, err
	}
	for i, d := range domains {
		g.Members = append(g.Members, GroupMember{Person: people[d], Status: statuses[i]})
	}
	return g, nil
}

// learnGroups copies the documents of public groups that posts from outside
// were found in, for their names. The owner has no relation to such a group,
// so it is kept with an empty status, which nothing takes for membership.
func (a *App) learnGroups(ctx context.Context, urls []string) {
	var wg sync.WaitGroup
	for _, u := range urls {
		var status string
		var fetchedAt int64
		err := a.db.QueryRowContext(ctx, `SELECT status, fetched_at FROM groups WHERE url = ?`, u).Scan(&status, &fetchedAt)
		if err == nil && (status != "" || a.now().Sub(time.UnixMilli(fetchedAt)) < peerDocMaxAge) || err != nil && !errors.Is(err, sql.ErrNoRows) {
			continue
		}
		wg.Go(func() {
			a.copyGroup(ctx, u)
		})
	}
	wg.Wait()
}

// copyGroup gets a group's document and keeps it, unless the owner is or was
// in the group, which refreshGroup takes care of.
func (a *App) copyGroup(ctx context.Context, u string) (*wire.Group, error) {
	doc, err := a.fetchGroupDoc(ctx, u)
	if err != nil {
		return nil, err
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO groups (url, owner, name, summary, icon, visibility, join_mode, members_public, status, fetched_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
		ON CONFLICT (url) DO UPDATE SET name = excluded.name, summary = excluded.summary, icon = excluded.icon,
			visibility = excluded.visibility, join_mode = excluded.join_mode, members_public = excluded.members_public,
			fetched_at = excluded.fetched_at
		WHERE groups.status = ''`,
		u, doc.Owner, doc.Name, doc.Summary, doc.Icon, doc.Visibility, doc.Join, len(doc.Members) > 0, a.nowMs(), a.nowMs())
	return doc, err
}

func (a *App) isGroupURL(s string) bool {
	domain := a.hostOf(s)
	slug, ok := strings.CutPrefix(s, a.origin(domain)+"/groups/")
	return domain != "" && ok && slugPattern.MatchString(slug)
}

func (a *App) fetchGroupDoc(ctx context.Context, groupURL string) (*wire.Group, error) {
	if !a.isGroupURL(groupURL) {
		return nil, invalid("%q is not a group URL", groupURL)
	}
	domain := a.hostOf(groupURL)
	if a.isSelf(domain) {
		return nil, ErrNotFound
	}
	var doc wire.Group
	status, err := a.getJSON(ctx, groupURL+".json", true, &doc)
	if err != nil {
		return nil, &Error{Status: http.StatusBadGateway, Message: "could not reach " + domain}
	}
	if status == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if status != http.StatusOK {
		return nil, &Error{Status: http.StatusBadGateway, Message: domain + " did not return the group"}
	}
	if doc.ID != groupURL || doc.Owner != domain {
		return nil, invalid("%s returned a document for a different group", domain)
	}
	if doc.Visibility != "public" {
		doc.Visibility = "private"
	}
	if doc.Join != "request" || doc.Visibility == "private" {
		doc.Join = "invite"
	}
	doc.Name, doc.Summary = clip(doc.Name, 200), clip(doc.Summary, 2000)
	if a.hostOf(doc.Icon) != domain {
		doc.Icon = ""
	}
	a.peer(ctx, domain, peerDocMaxAge)
	return &doc, nil
}

// refreshGroup copies a group's document and member list from its owner,
// unless that was done less than minAge ago, and brings the owner's relation
// to the group and the feeds pulled for it in line.
func (a *App) refreshGroup(ctx context.Context, groupURL string, minAge time.Duration) error {
	g, err := a.group(ctx, groupURL)
	if err != nil || g.Mine {
		return err
	}
	var fetchedAt int64
	a.db.QueryRowContext(ctx, `SELECT fetched_at FROM groups WHERE url = ?`, groupURL).Scan(&fetchedAt)
	if a.now().Sub(time.UnixMilli(fetchedAt)) < minAge {
		return nil
	}

	doc, err := a.fetchGroupDoc(ctx, groupURL)
	if errors.Is(err, ErrNotFound) {
		// The group no longer exists, or it is private and no longer ours to see.
		return a.tx(ctx, func(tx *sql.Tx) error {
			return a.forgetGroup(ctx, tx, groupURL, true)
		})
	}
	if err != nil {
		return err
	}

	amMember := false
	for _, m := range doc.Members {
		if a.isSelf(m) {
			amMember = true
		}
	}
	status := g.Status
	switch {
	case amMember && g.Status == statusRequested:
		// Only someone who accepted an invitation or asked to join becomes a member.
		status = statusActive
	case !amMember && g.Status == statusActive:
		// Dropped from the list, or the list is no longer shown to us: either
		// way we are not a member any more.
		status = statusRemoved
	}

	err = a.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE groups SET name = ?, summary = ?, icon = ?, visibility = ?, join_mode = ?, members_public = ?,
				status = ?, fetched_at = ? WHERE url = ?`,
			doc.Name, doc.Summary, doc.Icon, doc.Visibility, doc.Join, len(doc.Members) > 0 && !amMember,
			status, a.nowMs(), groupURL)
		if err != nil {
			return err
		}
		var members []string
		for _, m := range doc.Members {
			if domain, err := a.NormalizeDomain(m); err == nil {
				members = append(members, domain)
			}
		}
		// Members already known keep their active_since.
		if _, err := tx.ExecContext(ctx, `DELETE FROM group_members WHERE group_url = ? AND domain NOT IN (`+placeholders(len(members))+`)`,
			append([]any{groupURL}, anys(members)...)...); err != nil {
			return err
		}
		for _, domain := range members {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO group_members (group_url, domain, status, active_since) VALUES (?, ?, 'active', ?)`,
				groupURL, domain, a.nowMs()); err != nil {
				return err
			}
		}
		if status != statusActive {
			if g.Status == statusActive {
				return a.forgetGroup(ctx, tx, groupURL, false)
			}
			return nil
		}
		return a.syncGroupSources(ctx, tx, groupURL)
	})
	if err != nil {
		return err
	}
	if status == statusActive && g.Status != statusActive {
		a.notify(ctx, "group_joined", doc.Owner, "", "", groupURL)
		wake(a.wakeSync)
	}
	return nil
}

// syncGroupSources makes the set of feeds pulled for a group match its
// active members.
func (a *App) syncGroupSources(ctx context.Context, tx *sql.Tx, groupURL string) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM sources WHERE group_url = ? AND domain NOT IN (
			SELECT domain FROM group_members WHERE group_url = ? AND status = 'active')`, groupURL, groupURL)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO sources (domain, group_url)
		SELECT domain, group_url FROM group_members WHERE group_url = ? AND status = 'active' AND domain <> ?`,
		groupURL, a.cfg.Domain)
	if err != nil {
		return err
	}
	// Content from people who are no longer members leaves with them.
	_, err = tx.ExecContext(ctx, `
		DELETE FROM remote_items WHERE group_url = ? AND domain NOT IN (
			SELECT domain FROM group_members WHERE group_url = ? AND status = 'active')`, groupURL, groupURL)
	return err
}

// --- What the owner of a group does ---

// actionItem publishes an item that only carries a follow, invitation or
// membership change, visible to the one party concerned.
func (a *App) actionItem(ctx context.Context, tx *sql.Tx, to string, refs ...wire.Ref) error {
	_, err := a.insertItem(ctx, tx, &itemSpec{typ: typeNote,
		audience: audienceDirect, to: []string{to}, refs: refs, publishedAt: a.nowMs(), listed: false, notify: true})
	return err
}

func (a *App) InviteToGroup(ctx context.Context, groupURL, domain string) error {
	g, err := a.ownGroup(ctx, groupURL)
	if err != nil {
		return err
	}
	if domain, err = a.NormalizeDomain(domain); err != nil {
		return err
	}
	peer, err := a.requirePeer(ctx, domain)
	if err != nil {
		return err
	}
	if domain = peer.Domain; a.isSelf(domain) {
		return invalid("you are already in your own group")
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var status string
		tx.QueryRowContext(ctx, `SELECT status FROM group_members WHERE group_url = ? AND domain = ?`, g.URL, domain).Scan(&status)
		switch status {
		case statusActive:
			return invalid("%s is already a member", domain)
		case statusRequested:
			// They asked first; inviting them is the same as approving.
			if _, err := tx.ExecContext(ctx, `UPDATE group_members SET status = 'active', active_since = ? WHERE group_url = ? AND domain = ?`,
				a.nowMs(), g.URL, domain); err != nil {
				return err
			}
			return a.syncGroupSources(ctx, tx, g.URL)
		}
		// Keep event_at on the member's own timeline: 0 until they act, or
		// their last leave when re-invited, so older joins cannot replay.
		_, err := tx.ExecContext(ctx, `
			INSERT INTO group_members (group_url, domain, status, event_at) VALUES (?, ?, 'invited', 0)
			ON CONFLICT (group_url, domain) DO UPDATE SET status = 'invited'`,
			g.URL, domain)
		if err != nil {
			return err
		}
		return a.actionItem(ctx, tx, domain,
			wire.Ref{Rel: wire.RelInvite, URL: g.URL}, wire.Ref{Rel: wire.RelMention, URL: a.homeOf(domain)})
	})
	if err != nil {
		return err
	}
	wake(a.wakeOutbox)
	wake(a.wakeSync)
	return nil
}

func (a *App) SetMember(ctx context.Context, groupURL, domain, action string) error {
	g, err := a.ownGroup(ctx, groupURL)
	if err != nil {
		return err
	}
	if domain, err = a.NormalizeDomain(domain); err != nil {
		return err
	}
	if a.isSelf(domain) {
		return invalid("the owner cannot leave their own group; delete the group instead")
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM group_members WHERE group_url = ? AND domain = ?`, g.URL, domain).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) || status == statusLeft {
			return invalid("%s is not in this group", domain)
		}
		if err != nil {
			return err
		}
		switch action {
		case "approve":
			if status != statusRequested {
				return invalid("%s has not asked to join", domain)
			}
			_, err = tx.ExecContext(ctx, `UPDATE group_members SET status = 'active', active_since = ? WHERE group_url = ? AND domain = ?`,
				a.nowMs(), g.URL, domain)
		case "reject", "remove":
			_, err = tx.ExecContext(ctx, `DELETE FROM group_members WHERE group_url = ? AND domain = ?`, g.URL, domain)
		default:
			return invalid("action must be approve, reject or remove")
		}
		if err != nil {
			return err
		}
		return a.syncGroupSources(ctx, tx, g.URL)
	})
	if err != nil {
		return err
	}
	wake(a.wakeSync)
	return nil
}

// memberEvent applies a join or leave a member announced for a group the
// owner runs. Events older than the member's last one are ignored, since
// Webmentions can arrive out of order.
func (a *App) memberEvent(ctx context.Context, groupURL, domain, rel string, eventAt int64) error {
	g, err := a.group(ctx, groupURL)
	if err != nil || !g.Mine || a.isSelf(domain) {
		return nil
	}
	var notifyKind string
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var status string
		var last int64
		err := tx.QueryRowContext(ctx, `SELECT status, event_at FROM group_members WHERE group_url = ? AND domain = ?`,
			g.URL, domain).Scan(&status, &last)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if eventAt < last {
			return nil
		}
		next := ""
		switch {
		case rel == wire.RelLeave && (status == statusActive || status == statusRequested || status == statusInvited):
			next = statusLeft
			if status == statusActive {
				notifyKind = "member_left"
			}
		case rel == wire.RelJoin && status == statusInvited:
			next, notifyKind = statusActive, "member_joined"
		case rel == wire.RelJoin && (status == "" || status == statusLeft) && g.JoinMode == "request":
			next, notifyKind = statusRequested, "join_request"
		}
		if next == "" {
			return nil
		}
		var activeSince int64
		if next == statusActive {
			activeSince = a.nowMs()
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO group_members (group_url, domain, status, event_at, active_since) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (group_url, domain) DO UPDATE SET status = excluded.status, event_at = excluded.event_at,
				active_since = excluded.active_since`,
			g.URL, domain, next, eventAt, activeSince)
		if err != nil {
			return err
		}
		return a.syncGroupSources(ctx, tx, g.URL)
	})
	if err != nil {
		return err
	}
	if notifyKind != "" {
		a.notifyAgain(ctx, notifyKind, domain, "", "", g.URL)
		wake(a.wakeSync)
	}
	return nil
}

// --- What a member does ---

func (a *App) invited(ctx context.Context, groupURL, from string) error {
	if a.hostOf(groupURL) != from {
		return nil // only a group's own domain can invite to it
	}
	existing, err := a.group(ctx, groupURL)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if existing != nil && (existing.Status == statusActive || existing.Status == statusInvited) {
		return nil
	}
	doc, err := a.fetchGroupDoc(ctx, groupURL)
	if err != nil {
		return err
	}
	if existing != nil && existing.Status == statusRequested && slices.ContainsFunc(doc.Members, a.isSelf) {
		// Our pending request was already admitted; a late invitation must not roll it back.
		return a.refreshGroup(ctx, groupURL, 0)
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO groups (url, owner, name, summary, icon, visibility, join_mode, status, fetched_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'invited', ?, ?)
		ON CONFLICT (url) DO UPDATE SET status = 'invited', name = excluded.name, summary = excluded.summary,
			icon = excluded.icon, visibility = excluded.visibility, join_mode = excluded.join_mode, fetched_at = excluded.fetched_at`,
		groupURL, from, doc.Name, doc.Summary, doc.Icon, doc.Visibility, doc.Join, a.nowMs(), a.nowMs())
	if err != nil {
		return err
	}
	a.notifyAgain(ctx, "invite", from, "", "", groupURL)
	return nil
}

func (a *App) JoinGroup(ctx context.Context, groupURL string) (*Group, error) {
	groupURL = strings.TrimSpace(groupURL)
	owner := a.hostOf(groupURL)
	if owner == "" {
		return nil, invalid("%q is not a group URL", groupURL)
	}
	if a.isSelf(owner) {
		return nil, invalid("this is your own group")
	}
	doc, err := a.fetchGroupDoc(ctx, groupURL)
	if err != nil {
		return nil, err
	}
	existing, err := a.group(ctx, groupURL)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if existing != nil && existing.Status == statusActive {
		return existing, nil
	}
	invitedHere := existing != nil && existing.Status == statusInvited
	if !invitedHere && doc.Join != "request" {
		return nil, invalid("%s is invite-only; ask its owner %s for an invitation", doc.Name, owner)
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO groups (url, owner, name, summary, icon, visibility, join_mode, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'requested', ?)
			ON CONFLICT (url) DO UPDATE SET status = 'requested', name = excluded.name, summary = excluded.summary,
				icon = excluded.icon, visibility = excluded.visibility, join_mode = excluded.join_mode, fetched_at = 0`,
			groupURL, owner, doc.Name, doc.Summary, doc.Icon, doc.Visibility, doc.Join, a.nowMs())
		if err != nil {
			return err
		}
		return a.actionItem(ctx, tx, owner, wire.Ref{Rel: wire.RelJoin, URL: groupURL})
	})
	if err != nil {
		return nil, err
	}
	wake(a.wakeOutbox)
	if invitedHere {
		a.awaitMembership(ctx, groupURL)
	}
	return a.GroupDetail(ctx, groupURL)
}

// awaitMembership gives the group's owner a few seconds to put someone who
// accepted an invitation on the member list, which happens without anyone
// having to approve it. When it takes longer, refreshGroups notices.
func (a *App) awaitMembership(ctx context.Context, groupURL string) {
	for range 6 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
		if err := a.refreshGroup(ctx, groupURL, 0); err != nil {
			return
		}
		if g, err := a.group(ctx, groupURL); err != nil || g.Status == statusActive {
			return
		}
	}
}

// LeaveGroup leaves a group, declines an invitation or withdraws a request.
func (a *App) LeaveGroup(ctx context.Context, groupURL string) error {
	g, err := a.group(ctx, strings.TrimSpace(groupURL))
	if err != nil {
		return err
	}
	if g.Mine {
		return invalid("the owner cannot leave their own group; delete the group instead")
	}
	if g.Status != statusActive && g.Status != statusInvited && g.Status != statusRequested {
		return invalid("you are not in this group")
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE groups SET status = 'left' WHERE url = ?`, g.URL); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM group_members WHERE group_url = ?`, g.URL); err != nil {
			return err
		}
		if err := a.forgetGroup(ctx, tx, g.URL, false); err != nil {
			return err
		}
		return a.actionItem(ctx, tx, g.Owner.Domain, wire.Ref{Rel: wire.RelLeave, URL: g.URL})
	})
	if err != nil {
		return err
	}
	wake(a.wakeOutbox)
	return nil
}

// refreshGroups brings groups run by other people up to date. A pending
// request is checked often, because being approved is only visible in the
// member list.
// When force is set every group is looked at now; otherwise each is left
// alone until its last look is old enough for its state.
func (a *App) refreshGroups(ctx context.Context, force bool) {
	type due struct {
		url    string
		minAge time.Duration
	}
	var list []due
	a.each(ctx, `SELECT url, status FROM groups WHERE mine = 0 AND status IN ('active', 'requested', 'invited')`, nil, func(s scanner) error {
		var u, status string
		if err := s.Scan(&u, &status); err != nil {
			return err
		}
		d := due{url: u, minAge: 10 * time.Minute}
		switch status {
		case statusRequested:
			d.minAge = time.Minute
		case statusInvited:
			d.minAge = time.Hour
		}
		if force {
			d.minAge = 0
		}
		list = append(list, d)
		return nil
	})
	for _, d := range list {
		if ctx.Err() != nil {
			return
		}
		if err := a.refreshGroup(ctx, d.url, d.minAge); err != nil {
			a.log.Debug("refreshing group", "group", d.url, "error", err)
		}
	}
}

// GroupsDocument lists the public groups the owner runs or is in, if they show them.
func (a *App) GroupsDocument(ctx context.Context) (*wire.Groups, error) {
	if !a.Profile(ctx).ShowGroups {
		return &wire.Groups{}, nil
	}
	out := &wire.Groups{Groups: []wire.GroupLink{}}
	err := a.each(ctx, `SELECT url FROM groups WHERE status = 'active' AND visibility = 'public' ORDER BY name COLLATE NOCASE, url`, nil,
		func(s scanner) error {
			var g wire.GroupLink
			if err := s.Scan(&g.URL); err != nil {
				return err
			}
			out.Groups = append(out.Groups, g)
			return nil
		})
	return out, err
}

// The most groups read from another instance's list.
const maxShownGroups = 200

// groupsShownBy returns the groups that a person shows they are in. When they
// show any, the private ones the owner is in too belong to them: the members of
// a group know each other, so there is no need to ask, and nobody else learns
// that it exists.
func (a *App) groupsShownBy(ctx context.Context, domain string) ([]string, error) {
	var doc *wire.Groups
	if a.isSelf(domain) {
		var err error
		if doc, err = a.GroupsDocument(ctx); err != nil {
			return nil, err
		}
	} else {
		peer, err := a.peer(ctx, domain, peerDocMaxAge)
		if err != nil {
			return nil, &Error{Status: http.StatusBadGateway, Message: "could not reach " + domain}
		}
		// Earlier versions have no such list, and may answer anything at that path.
		if peer.Atoll < 4 {
			return nil, nil
		}
		doc = &wire.Groups{}
		// Unsigned: everyone gets the same, so there is no need to say who asks.
		status, err := a.getJSON(ctx, a.origin(domain)+"/groups.json", false, doc)
		if err == nil && status >= 500 {
			err = errors.New(http.StatusText(status))
		}
		if err != nil {
			return nil, &Error{Status: http.StatusBadGateway, Message: "could not get the groups of " + domain}
		}
	}
	var urls []string
	for _, g := range doc.Groups {
		if a.isGroupURL(g.URL) && !slices.Contains(urls, g.URL) && len(urls) < maxShownGroups {
			urls = append(urls, g.URL)
		}
	}
	if doc.Groups == nil || a.isSelf(domain) {
		return urls, nil
	}
	err := a.each(ctx, `
		SELECT g.url FROM groups g JOIN group_members gm ON gm.group_url = g.url
		WHERE g.status = 'active' AND g.visibility = 'private' AND gm.domain = ? AND gm.status = 'active'
		ORDER BY g.name COLLATE NOCASE, g.url`, []any{domain}, func(s scanner) error {
		var u string
		if err := s.Scan(&u); err != nil {
			return err
		}
		if !slices.Contains(urls, u) {
			urls = append(urls, u)
		}
		return nil
	})
	return urls, err
}

type ListedGroup struct {
	*Group
	// That someone is in a group is their own word, which the group's list of
	// members can bear out.
	Unconfirmed  bool `json:"unconfirmed,omitempty" jsonschema:"verification failed: the group's list of members does not have this person, so they may have left or never were in it"`
	Unverifiable bool `json:"unverifiable,omitempty" jsonschema:"the group's list of members is not public or could not be had, so nothing but this person's word says that they are in it"`
}

// PersonGroups lists the groups that a person shows they are in.
func (a *App) PersonGroups(ctx context.Context, domain string) ([]*ListedGroup, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	urls, err := a.groupsShownBy(ctx, domain)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	known := map[string]bool{} // whether the person is a member, where that can be told
	a.parallel(urls, func(u string) {
		is, err := a.listsMember(ctx, u, domain)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		known[u] = is
	})
	out := []*ListedGroup{}
	for _, u := range urls {
		g, err := a.group(ctx, u)
		if errors.Is(err, ErrNotFound) {
			// Its owner's instance cannot be reached, or no longer has it.
			owner := a.hostOf(u)
			g, err = &Group{URL: u, Owner: a.person(ctx, owner), Visibility: "public", JoinMode: "invite"}, nil
		}
		if err != nil {
			return nil, err
		}
		if g.Visibility != "public" && !known[u] {
			continue
		}
		l := &ListedGroup{Group: g}
		if g.Owner.Domain != domain {
			is, told := known[u]
			l.Unconfirmed, l.Unverifiable = told && !is, !told
		}
		out = append(out, l)
	}
	return out, nil
}

// listsMember reports whether a group's list of members has someone. It fails
// when the list is not for the owner to see.
func (a *App) listsMember(ctx context.Context, groupURL, domain string) (bool, error) {
	if g, err := a.group(ctx, groupURL); err == nil && g.Status == statusActive {
		if !g.Mine && !a.isMember(ctx, groupURL, domain) {
			if err := a.refreshGroup(ctx, groupURL, 30*time.Second); err != nil {
				return false, err
			}
		}
		return a.isMember(ctx, groupURL, domain), nil
	}
	doc, err := a.copyGroup(ctx, groupURL)
	if err != nil {
		return false, err
	}
	if len(doc.Members) == 0 { // a list would have the group's owner at least
		return false, ErrNotFound
	}
	return slices.ContainsFunc(doc.Members, func(m string) bool {
		d, err := a.NormalizeDomain(m)
		return err == nil && d == domain
	}), nil
}

// PublicGroups is the same about the owner, for visitors. As with whom the
// owner follows, nothing is checked on their behalf.
func (a *App) PublicGroups(ctx context.Context) ([]*Group, error) {
	out := []*Group{}
	urls, err := a.groupsShownBy(ctx, a.cfg.Domain)
	if err != nil {
		return nil, err
	}
	for _, u := range urls {
		g, err := a.group(ctx, u)
		if err != nil {
			return nil, err
		}
		g.Status = ""
		out = append(out, g)
	}
	return out, nil
}

type PublicGroup struct {
	Group *Group        `json:"group"`
	Posts []*ListedPost `json:"posts"`
	Next  string        `json:"next,omitempty"`
}

func (a *App) PublicGroup(ctx context.Context, slug, before string) (*PublicGroup, error) {
	ctx = withPublicOnly(ctx)
	g, err := a.GroupDetail(ctx, a.groupURL(slug))
	if err != nil {
		return nil, err
	}
	if !g.Mine || g.Visibility != "public" {
		return nil, ErrNotFound
	}
	g.Status = ""
	members := g.Members
	g.Members = nil
	if g.MembersPublic {
		for _, m := range members {
			if m.Status == statusActive {
				g.Members = append(g.Members, m)
			}
		}
	}
	out := &PublicGroup{Group: g, Posts: []*ListedPost{}}
	list, err := a.GroupPosts(ctx, g.URL, before, 30)
	if err != nil {
		return nil, err
	}
	for _, p := range list.Posts {
		if p.Visibility == wire.VisibilityPublic {
			if err := a.publicListed(ctx, p); err != nil {
				return nil, err
			}
			out.Posts = append(out.Posts, p)
		}
	}
	out.Next = list.Next
	return out, nil
}
