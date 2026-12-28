package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func setAvatar(t *testing.T, in *instance, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range 64 {
		img.Set(i%8, i/8, c)
	}
	var b bytes.Buffer
	check(t, png.Encode(&b, img))
	avatar := must[*app.Media](t)(in.app.SaveMedia(ctx, &b, ""))
	must[app.Profile](t)(in.app.UpdateProfile(ctx, app.ProfileUpdate{Avatar: &avatar.ID}))
	return avatar.ID
}

// iconColour is that in the middle, and whether the corners are cut off.
func iconColour(t *testing.T, w *world, address string) (middle color.Color, cut bool) {
	t.Helper()
	res := w.fetch("GET", address, "", "")
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("%s answered %d, %s", address, res.StatusCode, res.Header.Get("Content-Type"))
	}
	icon := must[image.Image](t)(png.Decode(res.Body))
	if icon.Bounds().Dx() != 192 || icon.Bounds().Dy() != 192 {
		t.Errorf("the icon is %v", icon.Bounds())
	}
	_, _, _, alpha := icon.At(0, 0).RGBA()
	return color.RGBAModel.Convert(icon.At(96, 96)), alpha == 0
}

// Visitors are on the owner's site, the owner is in Atoll.
func TestSiteIcon(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	icons := func(header http.Header) (tab, home string) {
		t.Helper()
		_, page := alice.call(t, "GET", "/", header, "")
		if !strings.Contains(page, `"og:site_name" content="alice.test"`) {
			t.Error("the site is not called by its domain")
		}
		_, rest, _ := strings.Cut(page, `<link rel="icon" href="`)
		tab, rest, _ = strings.Cut(rest, `"`)
		_, rest, _ = strings.Cut(rest, `<link rel="apple-touch-icon" href="`)
		home, _, _ = strings.Cut(rest, `"`)
		return tab, home
	}
	look := func(want color.Color) string {
		t.Helper()
		tab, home := icons(nil)
		round, cutRound := iconColour(t, w, tab)
		square, cutSquare := iconColour(t, w, home)
		if !cutRound || cutSquare || round != square || want != nil && round != want {
			t.Errorf("the tab has %v, cut %v; the home screen %v, cut %v", round, cutRound, square, cutSquare)
		}
		return tab
	}
	generated := look(nil)
	red := color.RGBA{255, 0, 0, 255}
	setAvatar(t, alice, red)
	if look(red) == generated {
		t.Error("the icon is the same after setting an avatar")
	}
	if tab, home := icons(alice.ownerBrowser(t)); tab != "/icon-64.png" || home != "/icon-192.png" {
		t.Errorf("the owner gets %s and %s", tab, home)
	}
	for title, header := range map[string]http.Header{"alice.test": nil, "Atoll": alice.ownerBrowser(t)} {
		if _, page := alice.call(t, "GET", "/login", header, ""); !strings.Contains(page, "<title>"+title+"</title>") {
			t.Errorf("a page without a title of its own is not called %s", title)
		}
	}
	for _, name := range []string{"..%2Fatoll.db", "x.png", strings.Repeat("0", 32) + ".png"} {
		if res, _ := alice.call(t, "GET", "/media/icons/"+name, nil, ""); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s answered %d", name, res.StatusCode)
		}
	}
}

// A notification shows who caused it, with a picture that the device gets from
// its own instance.
func TestPushIcon(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	phone := newDevice(t, w, "push.test")
	phone.subscribe(alice, bearer(alice.token(t)))
	green := color.RGBA{0, 255, 0, 255}
	id := setAvatar(t, bob, green)
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	reply := func() string {
		t.Helper()
		must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "hi", Refs: []wire.Ref{{Rel: wire.RelReply, URL: post.URL}}}))
		w.settle()
		got := phone.take(alice)
		if len(got) != 1 || !strings.HasPrefix(got[0].Icon, "https://alice.test/media/icons/") {
			t.Fatalf("pushed %+v", got)
		}
		return got[0].Icon
	}
	first := reply()
	if c, cut := iconColour(t, w, first); c != green || !cut {
		t.Errorf("the icon is %v, cut %v", c, cut)
	}
	asked := func() (n int) {
		for _, r := range w.requests {
			if strings.HasPrefix(r, "GET bob.test/media/"+id) {
				n++
			}
		}
		return n
	}
	if again := reply(); again != first || asked() != 1 {
		t.Errorf("the icon is %s, then %s, fetched %d times", first, again, asked())
	}

	// Without its picture, the one generated for the domain.
	setAvatar(t, bob, color.Black)
	w.advance(2 * time.Hour) // others keep a profile for an hour
	inner := w.hosts["bob.test"]
	w.hosts["bob.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			io.WriteString(rw, "not an image")
			return
		}
		inner.ServeHTTP(rw, r)
	})
	broken := reply()
	if c, _ := iconColour(t, w, broken); broken == first || c == (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("the icon is %s without the picture, %s with it", broken, first)
	}
}
