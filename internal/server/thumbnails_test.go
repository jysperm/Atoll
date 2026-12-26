package server

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// photo is a JPEG whose left half is red and right half blue as stored, with
// an EXIF orientation.
func photo(t *testing.T, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{200, 0, 0, 255}
			if x >= w/2 {
				c = color.RGBA{0, 0, 200, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	check(t, jpeg.Encode(&b, img, nil))
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00")
	exif = append(exif, byte(orientation), 0, 0, 0, 0, 0, 0)
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(exif)+2))
	return append(append(append([]byte{0xFF, 0xD8}, segment...), exif...), b.Bytes()[2:]...)
}

func TestThumbnails(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	small := must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(photo(t, 400, 300, 1)), ""))
	if small.Thumbnail != "" {
		t.Errorf("a small image has the thumbnail %s", small.Thumbnail)
	}
	if res := w.fetch("GET", strings.TrimSuffix(small.URL, ".jpg")+".1200.jpg", "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("the thumbnail of a small image answered %d", res.StatusCode)
	}

	// Taken with the camera turned: shown upright, what is stored on the left is on top.
	large := must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(photo(t, 3200, 1600, 6)), ""))
	if large.Width != 1600 || large.Height != 3200 || large.Thumbnail == "" {
		t.Fatalf("stored %+v", large)
	}
	if res := w.fetch("GET", large.Thumbnail, "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("the thumbnail of an unused upload answered %d", res.StatusCode)
	}
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Media: []string{large.ID, small.ID}})).URL
	res := w.fetch("GET", large.Thumbnail, "", "")
	img, err := jpeg.Decode(res.Body)
	check(t, err)
	if b := img.Bounds(); b.Dx() != 600 || b.Dy() != 1200 {
		t.Errorf("the thumbnail is %v", b)
	}
	if r, _, b, _ := img.At(300, 100).RGBA(); r < b {
		t.Error("the thumbnail is not turned the right way")
	}

	at := readJSON[wire.Item](t, w.fetch("GET", post+".json", "", "")).Attachments
	if got := at[0].Atoll.Thumbnails; len(got) != 1 || got[0] != (wire.Thumbnail{URL: large.Thumbnail, Size: 1200}) || at[1].Atoll.Thumbnails != nil {
		t.Errorf("the item offers %+v", at)
	}
	for _, page := range []string{post, "https://alice.test/"} {
		static, _ := io.ReadAll(w.fetch("GET", page, "", "").Body)
		if !strings.Contains(string(static), large.Thumbnail) || strings.Contains(string(static), large.URL) {
			t.Errorf("the static page %s has the original image", page)
		}
	}
	read := must[*app.Thread](t)(bob.app.Thread(ctx, post))
	if m := read.Post.Media[0]; m.Thumbnail != large.Thumbnail || m.Width != 1600 || m.Height != 3200 {
		t.Errorf("bob gets %+v", m)
	}
}

func TestAvatarSize(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	drawing := func(size int, background color.Color) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		for i := range size * size {
			img.Set(i%size, i/size, background)
			if i%size > size/2 {
				img.Set(i%size, i/size, color.NRGBA{200, 0, 0, 255})
			}
		}
		var b bytes.Buffer
		check(t, png.Encode(&b, img))
		return b.Bytes()
	}
	for _, c := range []struct {
		name  string
		data  []byte
		small bool
		mime  string
		left  color.NRGBA
	}{
		{"transparent", drawing(1300, color.Transparent), true, "image/png", color.NRGBA{}},
		{"opaque", drawing(1300, color.White), true, "image/png", color.NRGBA{255, 255, 255, 255}},
		{"as large as needed", drawing(512, color.Transparent), false, "image/png", color.NRGBA{}},
	} {
		m := must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(c.data), ""))
		p := must[app.Profile](t)(alice.app.UpdateProfile(ctx, app.ProfileUpdate{Avatar: &m.ID}))
		if res := w.fetch("GET", strings.TrimSuffix(m.URL, ".png")+".512.jpg", "", ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: another format answered %d", c.name, res.StatusCode)
		}
		if (p.Avatar != m.URL) != c.small {
			t.Errorf("%s: the avatar is at %s", c.name, p.Avatar)
		}
		if doc := readJSON[wire.Instance](t, w.fetch("GET", "https://alice.test/.well-known/atoll", "", "")); doc.Avatar != p.Avatar {
			t.Errorf("%s: others are told %s", c.name, doc.Avatar)
		}
		if c.small && !strings.HasSuffix(p.Avatar, ".512.png") {
			t.Errorf("%s: the avatar is at %s", c.name, p.Avatar)
		}
		g := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: strings.ReplaceAll(c.name, " ", "-"), Name: c.name, Visibility: "public", Icon: m.ID}))
		if g.Icon != p.Avatar {
			t.Errorf("%s: the icon is at %s", c.name, g.Icon)
		}
		if doc := readJSON[wire.Group](t, w.fetch("GET", g.URL+".json", "", "")); doc.Icon != p.Avatar {
			t.Errorf("%s: others are told the icon is at %s", c.name, doc.Icon)
		}
		name, none := "Renamed", ""
		if g = must[*app.Group](t)(alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: g.URL, Name: &name})); g.Icon != p.Avatar {
			t.Errorf("%s: after renaming the icon is at %s", c.name, g.Icon)
		}
		if g = must[*app.Group](t)(alice.app.UpdateGroup(ctx, app.GroupUpdate{URL: g.URL, Icon: &none})); g.Icon != "" {
			t.Errorf("%s: the icon was not removed", c.name)
		}
		// Made the first time, read from the disk the second.
		for range 2 {
			res := w.fetch("GET", p.Avatar, "", "")
			if got := res.Header.Get("Content-Type"); got != c.mime {
				t.Errorf("%s: served as %s", c.name, got)
			}
			img, _, err := image.Decode(res.Body)
			check(t, err)
			if img.Bounds().Dx() != 512 || color.NRGBAModel.Convert(img.At(50, 50)) != c.left {
				t.Errorf("%s: got %v, %v", c.name, img.Bounds(), img.At(50, 50))
			}
		}
	}
}
