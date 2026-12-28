package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"time"

	"golang.org/x/image/draw"
)

// Icons are PNGs of people and groups, for where a picture appears
// outside the interface: browser tabs, home screens and notifications. Those
// of others are fetched before a notification is pushed and served from here.
// If the device loaded them itself, anyone could learn its address and when it
// is on by sending a reply.

const (
	iconSize      = 192
	iconKeep      = 30 * 24 * time.Hour
	iconTimeout   = 5 * time.Second
	maxIconSource = 8 << 20
	maxIconPixels = 16_000_000
	iconPath      = "/media/icons/"
)

// corner is the radius of an icon's corners, as a part of its size. As in the
// interface, only people are round.
type corner float64

const (
	round   corner = 0.5
	rounded corner = 0.28 // as in web/src/components/GroupIcon.tsx
	square  corner = 0    // for home screens, which cut the icon themselves and show what is transparent as black
)

var iconName = regexp.MustCompile(`^[0-9a-f]{32}\.png$`)

func (a *App) iconDir() string { return filepath.Join(a.cfg.DataDir, "icons") }

// OwnerIcons are the addresses of the owner's avatar as an icon, for browser
// tabs and for home screens.
func (a *App) OwnerIcons(ctx context.Context) (tab, home string, err error) {
	if tab, err = a.ownerIcon(ctx, round); err == nil {
		home, err = a.ownerIcon(ctx, square)
	}
	return tab, home, err
}

func (a *App) ownerIcon(ctx context.Context, corners corner) (string, error) {
	p := a.Profile(ctx)
	if p.Avatar == "" {
		return a.defaultIcon(p.Domain, corners)
	}
	address, err := a.icon(p.Avatar, corners, func() (*image.RGBA, error) {
		file, err := a.OpenMedia(ctx, path.Base(p.Avatar), true)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(file.Path)
		if err != nil {
			return nil, err
		}
		return iconFrom(data)
	})
	if err != nil {
		// Browsers read some images that Go does not, such as animated WebP.
		return p.Avatar, nil
	}
	return address, nil
}

func (a *App) personIcon(ctx context.Context, p Person) (string, error) {
	if p.Avatar != "" {
		if address, err := a.remoteIcon(ctx, p.Avatar, round); err == nil {
			return address, nil
		}
	}
	return a.defaultIcon(p.Domain, round)
}

func (a *App) remoteIcon(ctx context.Context, source string, corners corner) (string, error) {
	return a.icon(source, corners, func() (*image.RGBA, error) {
		ctx, cancel := context.WithTimeout(withRedirects(ctx), iconTimeout)
		defer cancel()
		res, err := a.do(ctx, request{url: source})
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s answered %d", source, res.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxIconSource+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxIconSource {
			return nil, errors.New("the image is too large")
		}
		return iconFrom(data)
	})
}

func (a *App) defaultIcon(domain string, corners corner) (string, error) {
	return a.icon(domain, corners, func() (*image.RGBA, error) { return defaultAvatar(domain, iconSize), nil })
}

// icon returns the address of the icon made from source, making it unless it
// is there already. The address cannot be guessed, as it would tell who the
// owner hears from.
func (a *App) icon(source string, corners corner, draw func() (*image.RGBA, error)) (string, error) {
	mac := hmac.New(sha256.New, a.signingKey().Private.Seed())
	fmt.Fprintf(mac, "icon %g %s", corners, source)
	name := hex.EncodeToString(mac.Sum(nil)[:16]) + ".png"
	address := a.cfg.BaseURL() + iconPath + name
	file := filepath.Join(a.iconDir(), name)
	// The time of last use, for removeOldIcons.
	if now := time.Now(); os.Chtimes(file, now, now) == nil {
		return address, nil
	}
	img, err := draw()
	if err != nil {
		return "", err
	}
	cutCorners(img, corners)
	if err := os.MkdirAll(a.iconDir(), 0o700); err != nil {
		return "", err
	}
	part, err := os.CreateTemp(a.iconDir(), "*.part")
	if err != nil {
		return "", err
	}
	err = errors.Join(png.Encode(part, img), part.Close())
	if err == nil {
		err = os.Rename(part.Name(), file)
	}
	if err != nil {
		os.Remove(part.Name())
		return "", err
	}
	return address, nil
}

// OpenIcon returns the path of the file behind "/media/icons/{name}".
func (a *App) OpenIcon(name string) (string, error) {
	if !iconName.MatchString(name) {
		return "", ErrNotFound
	}
	file := filepath.Join(a.iconDir(), name)
	if _, err := os.Stat(file); err != nil {
		return "", ErrNotFound
	}
	return file, nil
}

func (a *App) removeOldIcons() {
	entries, _ := os.ReadDir(a.iconDir())
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > iconKeep {
			os.Remove(filepath.Join(a.iconDir(), entry.Name()))
		}
	}
}

// iconFrom cuts the middle out of an image, as the interface does with avatars.
func iconFrom(data []byte) (*image.RGBA, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxIconPixels/cfg.Height {
		return nil, errors.New("the image is too large")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	orientation, _ := jpegMeta(data)
	src = oriented(src, orientation)
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	corner := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	icon := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	draw.Draw(icon, icon.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(icon, icon.Bounds(), src, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}, draw.Over, nil)
	return icon, nil
}

func cutCorners(img *image.RGBA, corners corner) {
	if corners == 0 {
		return
	}
	half := float64(img.Bounds().Dx()) / 2
	radius := 2 * half * float64(corners)
	beyond := func(i int) float64 { return max(0, math.Abs(float64(i)+0.5-half)-(half-radius)) }
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			covered := min(1, max(0, radius+0.5-math.Hypot(beyond(x), beyond(y))))
			at := img.PixOffset(x, y)
			for i := range 4 {
				img.Pix[at+i] = uint8(math.Round(float64(img.Pix[at+i]) * covered))
			}
		}
	}
}

// defaultAvatar draws what defaultAvatar in web/src/lib/format.ts describes in
// CSS. Both have to give a domain the same picture.
func defaultAvatar(domain string, size int) *image.RGBA {
	h := uint32(2166136261)
	for _, c := range []byte(domain) {
		h = (h ^ uint32(c)) * 16777619
	}
	h ^= h >> 15
	h *= 2246822507
	h ^= h >> 13
	hue := h % 360
	turn := 30 + (h>>9)%81
	if h>>17&1 == 0 {
		turn = 360 - turn
	}
	light := float64(34+6*((h>>19)%4)) / 100
	from, to := hsl(float64(hue), 0.52, light), hsl(float64((hue+turn)%360), 0.62, light+0.24)

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			u, v := (float64(x)+0.5)/float64(size), (float64(y)+0.5)/float64(size)
			spot := 0.35 * min(1, max(0, (1-math.Hypot(u-0.68, v-0.3)/0.16)/0.04))
			var c [3]uint8
			for i := range c {
				base := from[i] + (to[i]-from[i])*(u+v)/2
				c[i] = uint8(math.Round(255 * (base + (1-base)*spot)))
			}
			img.SetRGBA(x, y, color.RGBA{c[0], c[1], c[2], 255})
		}
	}
	return img
}

func hsl(hue, saturation, light float64) (rgb [3]float64) {
	reach := saturation * min(light, 1-light)
	for i, n := range []float64{0, 8, 4} {
		k := math.Mod(n+hue/30, 12)
		rgb[i] = light - reach*max(-1, min(k-3, 9-k, 1))
	}
	return rgb
}
