package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // time zones are checked by name, whatever the system has

	xhtml "golang.org/x/net/html"
	"golang.org/x/text/language"

	"github.com/jysperm/Atoll/internal/wire"
)

// The fields of details that the protocol defines.
const (
	fieldBirthday = "birthday"
	fieldTimezone = "timezone"
	fieldLanguage = "language"
	fieldLink     = "link"
)

var definedFields = []string{"alt-name", "gender", fieldBirthday, "location", "hometown", fieldTimezone,
	"job-title", "company", "school", "major", fieldLanguage, fieldLink}

var customField = regexp.MustCompile(`^x-[a-z0-9][a-z0-9-]{0,39}$`)

const (
	maxDetails      = 50
	maxDetailValue  = 300
	maxDetailLabel  = 50
	maxPeerDetails  = 100
	linkCheckedOK   = 24 * time.Hour
	linkCheckedFail = time.Hour
	linkCheckWait   = 8 * time.Second
)

// Detail is one of the owner's profile details, with who may see it.
type Detail struct {
	Field         string   `json:"field" jsonschema:"what the detail is: alt-name (another name), gender, birthday, location (where the owner lives), hometown, timezone, job-title, company, school, major, language or link (to the owner elsewhere). A field of the owner's own starts with x-, followed by lowercase letters, digits and -, such as x-favourite-crag, and needs a label."`
	Label         string   `json:"label,omitempty" jsonschema:"the name shown for a field of the owner's own, such as Favourite crag"`
	Value         string   `json:"value" jsonschema:"one line of text. gender is male, female or any other text; birthday is a year (1990), a month and day (--05-14) or a date (1990-05-14); timezone is an IANA name such as Europe/Lisbon; language is a BCP 47 tag such as en or pt-BR; link is an http, https or mailto URL."`
	Audience      string   `json:"audience,omitempty" jsonschema:"who may see it: public, following (only people the owner follows), direct (only the domains in 'to') or group (only members of 'audience_group'). Public by default, except birthday, which is for people the owner follows."`
	To            []string `json:"to,omitempty" jsonschema:"domains that may see it, when audience is direct"`
	AudienceGroup string   `json:"audience_group,omitempty" jsonschema:"URL of the group whose members may see it, when audience is group"`
}

// PersonDetail is a detail as someone who may see it is shown it.
type PersonDetail struct {
	Field      string `json:"field"`
	Label      string `json:"label,omitempty"`
	Value      string `json:"value"`
	Restricted bool   `json:"restricted,omitempty" jsonschema:"not everyone may see it"`
	Verified   bool   `json:"verified,omitempty" jsonschema:"for a link: the page links back to the person's domain with rel=me"`
}

func (a *App) OwnDetails(ctx context.Context) []Detail {
	details := []Detail{}
	if raw := a.setting(ctx, "profile_details"); raw != "" {
		json.Unmarshal([]byte(raw), &details)
	}
	return details
}

// SetDetails replaces all of the owner's details. Nobody is told.
func (a *App) SetDetails(ctx context.Context, in []Detail) ([]Detail, error) {
	if len(in) > maxDetails {
		return nil, invalid("at most %d details", maxDetails)
	}
	details := []Detail{}
	for _, d := range in {
		clean, err := a.cleanOwnDetail(ctx, d)
		if err != nil {
			return nil, err
		}
		details = append(details, clean)
	}
	encoded, _ := json.Marshal(details)
	if err := a.setSetting(ctx, "profile_details", string(encoded)); err != nil {
		return nil, err
	}
	return details, nil
}

func (a *App) cleanOwnDetail(ctx context.Context, d Detail) (Detail, error) {
	out := Detail{Field: strings.TrimSpace(d.Field)}
	if !slices.Contains(definedFields, out.Field) {
		if !customField.MatchString(out.Field) {
			return Detail{}, invalid("%q is not a field: use one of %s, or one of your own that starts with x-, followed by lowercase letters, digits and -",
				out.Field, strings.Join(definedFields, ", "))
		}
		if out.Label = oneLine(d.Label); out.Label == "" || len(out.Label) > maxDetailLabel {
			return Detail{}, invalid("%s needs a label of at most %d characters", out.Field, maxDetailLabel)
		}
	}
	value, ok := cleanDetailValue(out.Field, d.Value)
	if value == "" {
		return Detail{}, invalid("%s has no value", out.Field)
	}
	if !ok {
		return Detail{}, invalid("%q is not a valid %s: %s", value, out.Field, detailFormats[out.Field])
	}
	if len(value) > maxDetailValue {
		return Detail{}, invalid("%s must be at most %d characters", out.Field, maxDetailValue)
	}
	out.Value = value

	kind := strings.TrimSpace(d.Audience)
	if kind == "" {
		kind = audiencePublic
		if out.Field == fieldBirthday {
			kind = audienceFollowing
		}
	}
	audience, err := a.cleanAudience(ctx, Audience{Kind: kind, To: d.To, Group: d.AudienceGroup})
	if err != nil {
		return Detail{}, err
	}
	out.Audience, out.To, out.AudienceGroup = audience.Kind, audience.To, audience.Group
	return out, nil
}

// cleanAudience checks an audience that is not that of a post.
func (a *App) cleanAudience(ctx context.Context, in Audience) (Audience, error) {
	out := Audience{Kind: in.Kind}
	switch in.Kind {
	case audiencePublic, audienceFollowing:
	case audienceDirect:
		for _, raw := range in.To {
			domain, err := a.NormalizeDomain(raw)
			if err != nil {
				return out, err
			}
			if !a.isSelf(domain) && !slices.Contains(out.To, domain) {
				out.To = append(out.To, domain)
			}
		}
		if len(out.To) == 0 {
			return out, invalid("audience direct needs at least one domain in 'to'")
		}
	case audienceGroup:
		g, err := a.activeGroup(ctx, strings.TrimSpace(in.Group))
		if err != nil {
			return out, err
		}
		out.Group = g.URL
	default:
		return out, invalid("audience must be public, following, direct or group")
	}
	return out, nil
}

var detailFormats = map[string]string{
	fieldBirthday: "use a year (1990), a month and day (--05-14) or a date (1990-05-14)",
	fieldTimezone: "use a name from the IANA time zone database, such as Europe/Lisbon",
	fieldLanguage: "use a BCP 47 tag, such as en or pt-BR",
	fieldLink:     "use an http, https or mailto URL",
}

var (
	yearPattern     = regexp.MustCompile(`^[0-9]{4}$`)
	monthDayPattern = regexp.MustCompile(`^--[0-9]{2}-[0-9]{2}$`)
)

// cleanDetailValue puts a value on one line, and reports whether it is one
// the field allows. Values are compared as given, so it only changes how a
// language tag is written.
func cleanDetailValue(field, raw string) (string, bool) {
	value := oneLine(raw)
	switch field {
	case fieldBirthday:
		if yearPattern.MatchString(value) {
			return value, true
		}
		if monthDayPattern.MatchString(value) {
			// A leap year, so that 29 February is a birthday.
			_, err := time.Parse("2006-01-02", "2000"+value[1:])
			return value, err == nil
		}
		_, err := time.Parse("2006-01-02", value)
		return value, err == nil
	case fieldTimezone:
		if value == "Local" {
			return value, false
		}
		_, err := time.LoadLocation(value)
		return value, err == nil
	case fieldLanguage:
		tag, err := language.Parse(value)
		if err != nil {
			return value, false
		}
		return tag.String(), true
	case fieldLink:
		u, err := url.Parse(value)
		if err != nil {
			return value, false
		}
		switch u.Scheme {
		case "http", "https":
			return value, u.Host != ""
		case "mailto":
			return value, u.Opaque != ""
		}
		return value, false
	}
	return value, true
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// mayRead reports whether a requester may see a detail of the owner's.
func (a *App) mayRead(ctx context.Context, d Detail, requester string) bool {
	return a.isSelf(requester) || a.inAudience(ctx, Audience{Kind: d.Audience, To: d.To, Group: d.AudienceGroup}, requester)
}

func (a *App) inAudience(ctx context.Context, audience Audience, requester string) bool {
	if audience.Kind == audiencePublic {
		return true
	}
	if requester == "" {
		return false
	}
	switch audience.Kind {
	case audienceFollowing:
		return a.follows(ctx, requester)
	case audienceDirect:
		return slices.Contains(audience.To, requester)
	case audienceGroup:
		var one int
		return a.db.QueryRowContext(ctx, `
			SELECT 1 FROM group_members gm JOIN groups g ON g.url = gm.group_url
			WHERE gm.group_url = ? AND gm.domain = ? AND gm.status = 'active' AND g.status = 'active'`,
			audience.Group, requester).Scan(&one) == nil
	}
	return false
}

// ProfileDocument is /profile.json: the details a requester may see, and
// whether an agent answers them.
func (a *App) ProfileDocument(ctx context.Context, requester string) wire.Profile {
	doc := wire.Profile{Details: []wire.Detail{}, AskAgent: a.agentFor(ctx, requester)}
	for _, d := range a.OwnDetails(ctx) {
		if !a.mayRead(ctx, d, requester) {
			continue
		}
		out := wire.Detail{Field: d.Field, Label: d.Label, Value: d.Value}
		if d.Audience != audiencePublic {
			out.Visibility = wire.VisibilityRestricted
		}
		doc.Details = append(doc.Details, out)
	}
	return doc
}

// PublicDetails are the owner's details that everyone may see.
func (a *App) PublicDetails(ctx context.Context) []PersonDetail {
	var out []PersonDetail
	for _, d := range a.ProfileDocument(ctx, "").Details {
		out = append(out, PersonDetail{Field: d.Field, Label: d.Label, Value: d.Value})
	}
	// Visitors do not wait: what they see was found out earlier.
	a.checkLinks(ctx, a.cfg.Domain, out, 0)
	return out
}

type PersonProfile struct {
	Details []PersonDetail `json:"details"`
	// Spelled out, as agents were not sure what an empty object means.
	AgentAnswers bool   `json:"agent_answers" jsonschema:"their agent answers posts by the owner that ask it"`
	AgentNote    string `json:"agent_note,omitempty" jsonschema:"what they say about it"`
}

// PersonProfile returns someone's details as far as the owner may see them.
func (a *App) PersonProfile(ctx context.Context, domain string) (*PersonProfile, error) {
	domain, err := a.NormalizeDomain(domain)
	if err != nil {
		return nil, err
	}
	var doc wire.Profile
	if a.isSelf(domain) {
		doc = a.ProfileDocument(ctx, domain)
	} else {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		peer, err := a.peer(ctx, domain, peerDocMaxAge)
		if err != nil {
			return nil, &Error{Status: http.StatusBadGateway, Message: "could not reach " + domain}
		}
		// Earlier versions have no details, and may answer anything at that path.
		if peer.Atoll < 2 {
			return &PersonProfile{Details: []PersonDetail{}}, nil
		}
		status, err := a.getJSON(ctx, a.origin(domain)+"/profile.json", true, &doc)
		if err == nil && status >= 500 {
			err = errors.New(http.StatusText(status))
		}
		if err != nil {
			return nil, &Error{Status: http.StatusBadGateway, Message: "could not get the profile of " + domain}
		}
	}
	out := []PersonDetail{}
	for _, d := range doc.Details {
		if len(out) == maxPeerDetails {
			break
		}
		if !slices.Contains(definedFields, d.Field) && !customField.MatchString(d.Field) {
			continue // from a later version of the protocol
		}
		value, ok := cleanDetailValue(d.Field, d.Value)
		if !ok || value == "" {
			continue
		}
		p := PersonDetail{Field: d.Field, Value: clip(value, maxDetailValue), Restricted: d.Restricted()}
		if customField.MatchString(d.Field) {
			p.Label = clip(oneLine(d.Label), maxDetailLabel)
		}
		out = append(out, p)
	}
	a.checkLinks(ctx, domain, out, linkCheckWait)
	profile := &PersonProfile{Details: out, AgentAnswers: doc.AskAgent != nil}
	if doc.AskAgent != nil {
		profile.AgentNote = clip(oneLine(doc.AskAgent.Note), 4*maxAgentNote)
	}
	return profile, nil
}

// checkLinks marks the links that lead back to a domain with rel="me", the
// way IndieWeb sites and Mastodon tell that a page belongs to someone. What
// a page says is remembered for a while, so pages are not fetched on every
// look. Pages not looked at lately are fetched in the background, for up to
// wait, so that nobody waits on someone else's site for long.
func (a *App) checkLinks(ctx context.Context, domain string, details []PersonDetail, wait time.Duration) {
	stale := a.knownLinks(ctx, domain, details)
	if len(stale) == 0 || !a.claim("links "+domain, time.Minute) {
		return
	}
	done := a.refreshInBackground(func(ctx context.Context) {
		a.parallel(stale, func(link string) {
			verified, err := a.linksBack(ctx, link, domain)
			if err != nil {
				return // try again next time
			}
			a.db.ExecContext(ctx, `
				INSERT INTO link_checks (url, domain, verified, checked_at) VALUES (?, ?, ?, ?)
				ON CONFLICT (url, domain) DO UPDATE SET verified = excluded.verified, checked_at = excluded.checked_at`,
				link, domain, verified, a.nowMs())
		})
	})
	if wait == 0 {
		return
	}
	select {
	case <-done:
	case <-time.After(wait):
	case <-ctx.Done():
	}
	a.knownLinks(ctx, domain, details)
}

// knownLinks marks the links as last seen, and returns those not looked at lately.
func (a *App) knownLinks(ctx context.Context, domain string, details []PersonDetail) (stale []string) {
	for i, d := range details {
		if d.Field != fieldLink || !strings.HasPrefix(d.Value, "http") {
			continue
		}
		var verified bool
		var checkedAt int64
		a.db.QueryRowContext(ctx, `SELECT verified, checked_at FROM link_checks WHERE url = ? AND domain = ?`, d.Value, domain).
			Scan(&verified, &checkedAt)
		details[i].Verified = verified
		maxAge := linkCheckedFail
		if verified {
			maxAge = linkCheckedOK
		}
		if a.now().Sub(time.UnixMilli(checkedAt)) >= maxAge && !slices.Contains(stale, d.Value) {
			stale = append(stale, d.Value)
		}
	}
	return stale
}

// linksBack reports whether a page has a link marked rel="me" to a domain.
func (a *App) linksBack(ctx context.Context, link, domain string) (bool, error) {
	res, err := a.do(withRedirects(ctx), request{url: link, accept: "text/html"})
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return false, errors.New(http.StatusText(res.StatusCode))
	}
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "html") {
		return false, nil
	}
	doc, err := xhtml.Parse(io.LimitReader(res.Body, maxHTMLSize))
	if err != nil {
		return false, nil
	}
	base := res.Request.URL
	found := false
	walkHTML(doc, func(n *xhtml.Node) bool {
		if n.Type == xhtml.ElementNode && (n.Data == "a" || n.Data == "link") && hasToken(attr(n, "rel"), "me") {
			if u, err := base.Parse(attr(n, "href")); err == nil && strings.EqualFold(u.Host, domain) &&
				(u.Scheme == "https" || u.Scheme == "http") {
				found = true
			}
		}
		return !found
	})
	return found, nil
}
