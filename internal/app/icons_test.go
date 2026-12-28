package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// The colours are those that defaultAvatar in web/src/lib/format.ts gives.
func TestDefaultAvatarMatchesInterface(t *testing.T) {
	for domain, want := range map[string][2][3]int{
		"alice.example":       {{152, 196, 69}, {156, 228, 232}},
		"ziting.wang":         {{66, 132, 42}, {81, 194, 214}},
		"xn--fiq228c.example": {{84, 49, 155}, {220, 106, 188}},
		"muchroom.spdso.app":  {{196, 69, 80}, {204, 232, 156}},
	} {
		img := defaultAvatar(domain, 192)
		for i, at := range []image.Point{{0, 0}, {191, 191}} {
			c := img.RGBAAt(at.X, at.Y)
			for j, got := range []uint8{c.R, c.G, c.B} {
				if d := int(got) - want[i][j]; d < -2 || d > 2 {
					t.Errorf("%s has %v at %v, want %v", domain, c, at, want[i])
					break
				}
			}
		}
	}
}

func TestIconFrom(t *testing.T) {
	encode := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	// Blue at both ends, which are cut off, and transparent in the middle.
	wide := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := range 100 {
		for x := range 300 {
			if x < 90 || x >= 210 {
				wide.Set(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	icon, err := iconFrom(encode(wide))
	if err != nil {
		t.Fatal(err)
	}
	if icon.Bounds() != image.Rect(0, 0, iconSize, iconSize) {
		t.Errorf("the icon is %v", icon.Bounds())
	}
	for _, at := range []image.Point{{0, 0}, {191, 191}, {96, 96}} {
		if c := icon.At(at.X, at.Y); c != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%v at %v, want white", c, at)
		}
	}
	if _, err := iconFrom(encode(image.NewGray(image.Rect(0, 0, 5000, 4000)))); err == nil {
		t.Error("an image with too many pixels is decoded")
	}
}
