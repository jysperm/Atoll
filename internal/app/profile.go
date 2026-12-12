package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jysperm/Atoll/internal/wire"
)

type Profile struct {
	Domain  string `json:"domain"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Avatar  string `json:"avatar,omitempty"`
}

func (a *App) Profile(ctx context.Context) Profile {
	p := Profile{
		Domain:  a.cfg.Domain,
		Name:    a.setting(ctx, "profile_name"),
		Summary: a.setting(ctx, "profile_summary"),
	}
	if p.Name == "" {
		p.Name = a.cfg.Domain
	}
	if id := a.setting(ctx, "profile_avatar"); id != "" {
		var ext string
		if a.db.QueryRowContext(ctx, `SELECT ext FROM media WHERE id = ?`, id).Scan(&ext) == nil {
			p.Avatar = a.mediaURL(id, ext)
		}
	}
	return p
}

type ProfileUpdate struct {
	Name    *string `json:"name,omitempty" jsonschema:"display name"`
	Summary *string `json:"summary,omitempty" jsonschema:"a short bio, plain text"`
	Avatar  *string `json:"avatar,omitempty" jsonschema:"id of an uploaded image, or an empty string to remove the avatar"`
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
	return a.Profile(ctx), nil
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
	return wire.Instance{Atoll: wire.Version, Domain: p.Domain, Name: p.Name, Summary: p.Summary, Avatar: p.Avatar}
}
