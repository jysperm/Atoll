package app

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/jysperm/Atoll/internal/wire"
)

type Profile struct {
	Domain      string `json:"domain"`
	Name        string `json:"name"`
	Summary     string `json:"summary"`
	SummaryHTML string `json:"summary_html,omitempty" jsonschema:"for the owner's site only"`
	Avatar      string `json:"avatar,omitempty"`

	MovedTo   string   `json:"moved_to,omitempty" jsonschema:"the domain the owner moved to"`
	MovedFrom []string `json:"moved_from,omitempty" jsonschema:"earlier domains of the owner"`

	ShowFollowing bool `json:"show_following,omitempty" jsonschema:"everyone can see whom the owner follows, not only how many"`
	ShowGroups    bool `json:"show_groups,omitempty" jsonschema:"everyone can see which public groups the owner is in, and members of the same private group see that one too"`
}

func (a *App) Profile(ctx context.Context) Profile {
	p := Profile{
		Domain:  a.cfg.Domain,
		Name:    a.setting(ctx, "profile_name"),
		Summary: a.setting(ctx, "profile_summary"),
		MovedTo: a.setting(ctx, "moved_to"),

		ShowFollowing: a.setting(ctx, "show_following") == "1",
		ShowGroups:    a.setting(ctx, "show_groups") == "1",
	}
	if raw := a.setting(ctx, "moved_from"); raw != "" {
		json.Unmarshal([]byte(raw), &p.MovedFrom)
	}
	if p.Name == "" {
		p.Name = a.cfg.Domain
	}
	if id := a.setting(ctx, "profile_avatar"); id != "" {
		p.Avatar, _ = a.avatarURL(ctx, id)
	}
	return p
}

type ProfileUpdate struct {
	Name    *string `json:"name,omitempty" jsonschema:"display name"`
	Summary *string `json:"summary,omitempty" jsonschema:"a short bio, in Markdown, of which links, mentions, emphasis, inline code and lists are shown"`
	Avatar  *string `json:"avatar,omitempty" jsonschema:"id of an uploaded image, or an empty string to remove the avatar"`

	MovedTo   *string   `json:"moved_to,omitempty" jsonschema:"the domain the owner moved to, or an empty string to take that back. Followers are told once that domain lists this one as moved_from, and can then follow it themselves; nothing is moved for them, and this domain keeps working."`
	MovedFrom *[]string `json:"moved_from,omitempty" jsonschema:"the full list of earlier domains of the owner. It confirms a move: followers of an earlier domain that names this one as moved_to are told only when it is listed here."`

	ShowFollowing *bool `json:"show_following,omitempty" jsonschema:"let everyone see whom the owner follows, not only how many. People followed silently are never shown or counted."`
	ShowGroups    *bool `json:"show_groups,omitempty" jsonschema:"let everyone see which public groups the owner runs or is in. Private groups are only shown to their members."`
}

func (a *App) UpdateProfile(ctx context.Context, in ProfileUpdate) (Profile, error) {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 100 {
			return Profile{}, invalid("the name must be between 1 and 100 characters")
		}
		if err := a.setSetting(ctx, "profile_name", name); err != nil {
			return Profile{}, err
		}
	}
	if in.Summary != nil {
		if len(*in.Summary) > 1000 {
			return Profile{}, invalid("the summary must be at most 1000 characters")
		}
		if err := a.setSetting(ctx, "profile_summary", strings.TrimSpace(*in.Summary)); err != nil {
			return Profile{}, err
		}
	}
	if in.Avatar != nil {
		if *in.Avatar != "" {
			if err := a.publishMedia(ctx, *in.Avatar); err != nil {
				return Profile{}, err
			}
		}
		if err := a.setSetting(ctx, "profile_avatar", *in.Avatar); err != nil {
			return Profile{}, err
		}
	}
	if in.MovedTo != nil {
		domain := strings.TrimSpace(*in.MovedTo)
		if domain != "" {
			var err error
			if domain, err = a.NormalizeDomain(domain); err != nil {
				return Profile{}, err
			}
			peer, err := a.requirePeer(ctx, domain)
			if err != nil {
				return Profile{}, err
			}
			if domain = peer.Domain; a.isSelf(domain) {
				return Profile{}, invalid("that is this domain")
			}
		}
		if err := a.setSetting(ctx, "moved_to", domain); err != nil {
			return Profile{}, err
		}
	}
	for key, show := range map[string]*bool{"show_following": in.ShowFollowing, "show_groups": in.ShowGroups} {
		if show == nil {
			continue
		}
		value := ""
		if *show {
			value = "1"
		}
		if err := a.setSetting(ctx, key, value); err != nil {
			return Profile{}, err
		}
	}
	if in.MovedFrom != nil {
		domains := []string{}
		for _, d := range *in.MovedFrom {
			domain, err := a.NormalizeDomain(d)
			if err != nil {
				return Profile{}, err
			}
			if a.isSelf(domain) {
				return Profile{}, invalid("%s is this domain", domain)
			}
			domains = append(domains, domain)
		}
		encoded, _ := json.Marshal(domains)
		if err := a.setSetting(ctx, "moved_from", string(encoded)); err != nil {
			return Profile{}, err
		}
	}
	return a.Profile(ctx), nil
}

// avatarURL is the address of an image as an avatar or group icon.
func (a *App) avatarURL(ctx context.Context, id string) (string, error) {
	m := Media{ID: id}
	var ext string
	err := a.db.QueryRowContext(ctx, `SELECT ext, mime, width, height FROM media WHERE id = ?`, id).Scan(&ext, &m.Mime, &m.Width, &m.Height)
	if err != nil {
		return "", err
	}
	return cmp.Or(a.thumbnailURL(&m, ext, avatarSize), a.mediaURL(id, ext)), nil
}

// publishMedia marks an image as public, for avatars and group icons, which
// are shown to everyone whatever items they also appear in.
func (a *App) publishMedia(ctx context.Context, id string) error {
	var mime string
	err := a.db.QueryRowContext(ctx, `SELECT mime FROM media WHERE id = ?`, id).Scan(&mime)
	if err == sql.ErrNoRows || (err == nil && !strings.HasPrefix(mime, "image/")) {
		return invalid("%q is not an uploaded image", id)
	}
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `UPDATE media SET public = 1 WHERE id = ?`, id)
	return err
}

func (a *App) InstanceDocument(ctx context.Context) wire.Instance {
	p := a.Profile(ctx)
	doc := wire.Instance{Atoll: wire.Version, PoweredBy: userAgent, Domain: p.Domain, Name: p.Name, Summary: p.Summary, Avatar: p.Avatar,
		MovedTo: p.MovedTo, MovedFrom: p.MovedFrom}
	if a.cfg.ProfilePath != "/" {
		doc.Profile = a.cfg.ProfileURL()
	}
	return doc
}
