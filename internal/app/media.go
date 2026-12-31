package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"
)

const MaxMediaSize = 64 << 20

// mediaTypes are the uploads an instance accepts, by sniffed content type.
// SVG is deliberately absent: it can carry scripts.
var mediaTypes = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/gif":  "gif",
	"image/webp": "webp",
	"video/mp4":  "mp4",
	"video/webm": "webm",
	"audio/mpeg": "mp3",
	"audio/wave": "wav",
	"audio/ogg":  "ogg",
}

type Media struct {
	ID     string `json:"id,omitempty"`
	URL    string `json:"url"`
	Mime   string `json:"mime"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Alt    string `json:"alt,omitempty"`

	Thumbnail string `json:"thumbnail,omitempty" jsonschema:"a smaller copy, when the image is large"`
}

func cleanAlt(alt string) string { return clip(strings.TrimSpace(alt), 1000) }

// SaveMedia stores an upload and returns its id. The type is taken from the
// content itself, never from what the uploader claims.
func (a *App) SaveMedia(ctx context.Context, r io.Reader, alt string) (*Media, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxMediaSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, invalid("the file is empty")
	}
	if len(data) > MaxMediaSize {
		return nil, invalid("the file is larger than %d MB", MaxMediaSize>>20)
	}
	mime := http.DetectContentType(data)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	ext, ok := mediaTypes[mime]
	if !ok {
		return nil, invalid("unsupported file type %s; images (JPEG, PNG, GIF, WebP), MP4 and WebM video, and MP3, WAV and Ogg audio are accepted", mime)
	}
	m := &Media{ID: NewID(16), Mime: mime, Alt: cleanAlt(alt)}
	if strings.HasPrefix(mime, "image/") {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			m.Width, m.Height = shownSize(data, cfg.Width, cfg.Height)
		}
	}
	path := filepath.Join(a.cfg.DataDir, "media", m.ID+"."+ext)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	_, err = a.db.ExecContext(ctx,
		`INSERT INTO media (id, ext, mime, size, width, height, alt, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, ext, mime, len(data), m.Width, m.Height, m.Alt, a.nowMs())
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	m.URL = a.mediaURL(m.ID, ext)
	m.Thumbnail = a.thumbnailURL(m, ext, thumbnailSize)
	return m, nil
}

// ImportMedia fetches a file from the web and stores it, so an agent can
// bring over the images of content it imports.
func (a *App) ImportMedia(ctx context.Context, rawURL, alt string) (*Media, error) {
	res, err := a.do(withRedirects(ctx), request{url: rawURL})
	if err != nil {
		return nil, invalid("could not fetch %s: %v", rawURL, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, invalid("could not fetch %s: status %d", rawURL, res.StatusCode)
	}
	return a.SaveMedia(ctx, res.Body, alt)
}

type MediaFile struct {
	Path string
	Mime string
	// Private files are served to the owner only, so nothing in between may keep them.
	Private bool
}

// OpenMedia resolves "/media/{name}". Files in use are served to whoever has
// the address, which cannot be guessed, whatever the audience of the item they
// belong to. Uploads not posted yet, and those of deleted items and of items for
// the owner alone, are served to nobody else.
func (a *App) OpenMedia(ctx context.Context, name string, owner bool) (*MediaFile, error) {
	id, ext, ok := strings.Cut(name, ".")
	if !ok || strings.ContainsAny(name, "/\\") {
		return nil, ErrNotFound
	}
	var size int // of a thumbnail
	if before, after, ok := strings.Cut(ext, "."); ok {
		if size, ext = thumbnailSizes[before], after; size == 0 {
			return nil, ErrNotFound
		}
	}
	var mime, storedExt string
	var width, height int
	var inUse bool
	err := a.db.QueryRowContext(ctx, `
		SELECT mime, ext, width, height, public OR EXISTS (
			SELECT 1 FROM item_media im JOIN items i ON i.id = im.item_id
			WHERE im.media_id = media.id AND i.deleted_at IS NULL AND i.audience <> 'self')
		FROM media WHERE id = ?`, id).Scan(&mime, &storedExt, &width, &height, &inUse)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (storedExt != ext || (!inUse && !owner))) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	file := &MediaFile{Path: filepath.Join(a.cfg.DataDir, "media", id+"."+storedExt), Mime: mime, Private: !inUse}
	if size != 0 {
		if a.thumbnailURL(&Media{ID: id, Mime: mime, Width: width, Height: height}, ext, size) == "" {
			return nil, ErrNotFound
		}
		path, err := a.makeThumbnail(ctx, id, ext, file, size)
		if err != nil {
			// The original serves as well, only slower.
			a.log.Warn("making a thumbnail", "media", id, "error", err)
			return file, nil
		}
		file.Path = path
	}
	return file, nil
}

// visibleTo returns a SQL condition, on the items table aliased i, that holds
// for the items a requester may see. requester is "" for an anonymous one.
func visibleTo(requester string) (string, []any) {
	if requester == "" {
		return `i.audience = 'public'`, nil
	}
	return `(i.audience = 'public'
		OR (i.audience = 'following' AND EXISTS (SELECT 1 FROM follows f WHERE f.domain = ?))
		OR (i.audience = 'direct' AND EXISTS (SELECT 1 FROM item_audience ia WHERE ia.item_id = i.id AND ia.domain = ?))
		OR (i.audience = 'group' AND EXISTS (
			SELECT 1 FROM group_members gm JOIN groups g ON g.url = gm.group_url
			WHERE gm.group_url = i.audience_group AND gm.domain = ? AND gm.status = 'active' AND g.status = 'active')))`,
		[]any{requester, requester, requester}
}

// newSince returns a SQL condition, to be used together with visibleTo, that
// holds for the items that changed at or after a time, whose reply list did,
// or that the requester gained access to since: the owner followed them, or
// they became a member of the group. All are times on this instance's clock,
// so the instance need not remember what any requester has already fetched.
func newSince(requester string, since int64) (string, []any) {
	return `(i.changed_at >= ?
		OR (i.deleted_at IS NULL AND i.replies_changed_at >= ?)
		OR (i.deleted_at IS NULL AND i.audience = 'following' AND EXISTS (
			SELECT 1 FROM follows f WHERE f.domain = ? AND f.created_at >= ?))
		OR (i.deleted_at IS NULL AND i.audience = 'group' AND EXISTS (
			SELECT 1 FROM group_members gm
			WHERE gm.group_url = i.audience_group AND gm.domain = ? AND gm.active_since >= ?)))`,
		[]any{since, since, requester, since, requester, since}
}
