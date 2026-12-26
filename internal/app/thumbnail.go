package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/jysperm/Atoll/internal/wire"
	"golang.org/x/image/draw"
)

// Smaller copies of large images stand for them everywhere but where an image
// is opened by itself. They are made when first asked for and kept beside the
// original.
const (
	// The longer side. Enough for an image as wide as a post on a sharp
	// screen. It is in the file's name, so that another size has another address.
	thumbnailSize = 1200
	// Avatars and group icons are shown small, but also serve as the picture of shared links.
	avatarSize       = 512
	thumbnailQuality = 82
	maxThumbnails    = 10 // kept of someone else's image
	// Decoding takes up to 4 bytes per pixel.
	maxThumbnailPixels = 80_000_000
)

// thumbnailSizes are the sizes there are, as written in the address.
var thumbnailSizes = map[string]int{strconv.Itoa(thumbnailSize): thumbnailSize, strconv.Itoa(avatarSize): avatarSize}

// thumbnailURL is empty for images that are small already, and for formats
// that are left alone: GIF and WebP may be animated, and Go cannot write WebP.
// A thumbnail has the format of its original.
func (a *App) thumbnailURL(m *Media, ext string, size int) string {
	switch m.Mime {
	case "image/jpeg", "image/png":
	default:
		return ""
	}
	if max(m.Width, m.Height) <= size || m.Width*m.Height > maxThumbnailPixels {
		return ""
	}
	return a.mediaURL(m.ID, strconv.Itoa(size)+"."+ext)
}

// pickThumbnail chooses among those another instance offers: the smallest that
// is as large as our own, or else the largest.
func pickThumbnail(list []wire.Thumbnail) string {
	var best wire.Thumbnail
	for _, t := range list {
		if best.URL == "" || (best.Size < thumbnailSize && t.Size > best.Size) || (t.Size >= thumbnailSize && t.Size < best.Size) {
			best = t
		}
	}
	return best.URL
}

// makeThumbnail returns the path of an image's thumbnail, making it if need be.
func (a *App) makeThumbnail(ctx context.Context, id, ext string, original *MediaFile, size int) (string, error) {
	path := filepath.Join(a.cfg.DataDir, "media", id+"."+strconv.Itoa(size)+"."+ext)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	a.thumbnailMu.Lock()
	defer a.thumbnailMu.Unlock()
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err // whoever asked has left while waiting
	}
	data, err := os.ReadFile(original.Path)
	if err != nil {
		return "", err
	}
	small, shown, err := thumbnail(data, size)
	if err != nil {
		return "", err
	}
	// Uploads from before thumbnails were stored with the size they had
	// before being turned.
	if _, err := a.db.ExecContext(ctx, `UPDATE media SET width = ?, height = ? WHERE id = ?`, shown.X, shown.Y, id); err != nil {
		return "", err
	}
	part := path + ".part"
	if err := os.WriteFile(part, small, 0o600); err != nil {
		return "", err
	}
	return path, os.Rename(part, path)
}

// thumbnail scales a JPEG or PNG down, and also returns the size at which the
// original is shown.
func thumbnail(data []byte, size int) ([]byte, image.Point, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, image.Point{}, err
	}
	if cfg.Width*cfg.Height > maxThumbnailPixels {
		return nil, image.Point{}, errors.New("the image is too large")
	}
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, image.Point{}, err
	}
	_, keepProfile := src.(*image.YCbCr)

	// Halving averages every pixel, which scaling down at once with a cheap
	// filter does not, and takes less memory than doing so with a good one. The
	// rest takes a good one, or thin lines come out uneven and some vanish.
	for max(src.Bounds().Dx(), src.Bounds().Dy()) > 2*size {
		src = scaled(src, src.Bounds().Dx()/2, src.Bounds().Dy()/2, draw.ApproxBiLinear)
	}
	if w, h := src.Bounds().Dx(), src.Bounds().Dy(); max(w, h) > size {
		scale := float64(size) / float64(max(w, h))
		src = scaled(src, max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5)), draw.CatmullRom)
	}
	orientation, profile := jpegMeta(data)
	src = oriented(src, orientation)
	w, h := turnedSize(orientation, cfg.Width, cfg.Height)

	var out bytes.Buffer
	if format == "png" {
		if err := png.Encode(&out, src); err != nil {
			return nil, image.Point{}, err
		}
		// After the signature and the header, which comes first.
		return slices.Insert(out.Bytes(), 8+12+13, pngColours(data)...), image.Pt(w, h), nil
	}
	if err := jpeg.Encode(&out, src, &jpeg.Options{Quality: thumbnailQuality}); err != nil {
		return nil, image.Point{}, err
	}
	small := out.Bytes()
	if keepProfile && len(profile) > 0 {
		// Phones take photos in wider colours than sRGB, which look dull
		// without the profile that says so.
		small = append(append(append([]byte{}, small[:2]...), profile...), small[2:]...)
	}
	return small, image.Pt(w, h), nil
}

// scaled draws an image at another size.
func scaled(src image.Image, w, h int, filter draw.Scaler) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	filter.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

// oriented applies the orientation of EXIF, from 1 to 8.
func oriented(src image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := turnedSize(orientation, w, h)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func turnedSize(orientation, w, h int) (int, int) {
	if orientation >= 5 && orientation <= 8 {
		return h, w
	}
	return w, h
}

// shownSize is the size of an image once turned the way it says it should be.
func shownSize(data []byte, w, h int) (int, int) {
	orientation, _ := jpegMeta(data)
	return turnedSize(orientation, w, h)
}

// jpegMeta reads what the standard library leaves out of a JPEG: its EXIF
// orientation, 1 when it has none, and the segments of its colour profile.
func jpegMeta(data []byte) (orientation int, profile []byte) {
	orientation = 1
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return orientation, nil
	}
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker := data[i+1]
		if marker == 0xFF { // padding
			i++
			continue
		}
		if marker == 0xDA { // the image itself
			break
		}
		end := i + 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		if end > len(data) || end < i+4 {
			break
		}
		body := data[i+4 : end]
		if marker == 0xE1 {
			if tiff, ok := bytes.CutPrefix(body, []byte("Exif\x00\x00")); ok {
				orientation = exifOrientation(tiff)
			}
		}
		if marker == 0xE2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")) {
			profile = append(profile, data[i:end]...)
		}
		i = end
	}
	return orientation, profile
}

// pngColours returns the chunks of a PNG that say how its colours are meant.
// The standard library ignores them, and so leaves the values as they are.
func pngColours(data []byte) []byte {
	var chunks []byte
	for i := 8; i+12 <= len(data); {
		end := i + 12 + int(binary.BigEndian.Uint32(data[i:]))
		if end > len(data) || end < i {
			break
		}
		switch string(data[i+4 : i+8]) {
		case "iCCP":
			// The profile of a grey image does not fit its thumbnail, which is RGB.
			if colourType := data[8+8+9]; colourType&2 != 0 {
				chunks = append(chunks, data[i:end]...)
			}
		case "cICP", "sRGB", "gAMA", "cHRM":
			chunks = append(chunks, data[i:end]...)
		case "IDAT":
			return chunks
		}
		i = end
	}
	return chunks
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if tiff[0] == 'M' {
		order = binary.BigEndian
	}
	at := int64(order.Uint32(tiff[4:]))
	if at+2 > int64(len(tiff)) {
		return 1
	}
	n := int64(order.Uint16(tiff[at:]))
	for i := range n {
		entry := at + 2 + 12*i
		if entry+12 > int64(len(tiff)) {
			break
		}
		if order.Uint16(tiff[entry:]) == 0x0112 {
			if v := int(order.Uint16(tiff[entry+8:])); v >= 1 && v <= 8 {
				return v
			}
			break
		}
	}
	return 1
}
