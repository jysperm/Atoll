package app

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/jysperm/Atoll/internal/wire"
)

func TestPickThumbnail(t *testing.T) {
	for want, sizes := range map[string][]int{"": nil, "400": {200, 400}, "1200": {800, 1600, 1200}, "1600": {2000, 800, 1600}} {
		var list []wire.Thumbnail
		names := map[int]string{200: "200", 400: "400", 800: "800", 1200: "1200", 1600: "1600", 2000: "2000"}
		for _, size := range sizes {
			list = append(list, wire.Thumbnail{URL: names[size], Size: size})
		}
		if got := pickThumbnail(list); got != want {
			t.Errorf("of %v it picked %q", sizes, got)
		}
	}
}

// Lines as thin as in a screenshot stay equally visible, wherever they fall
// between the pixels of the smaller copy.
func TestThinLinesStayEven(t *testing.T) {
	const width, every = 2200, 20
	img := image.NewGray(image.Rect(0, 0, width, 40))
	for i := range img.Pix {
		if i%width%every != every/2 {
			img.Pix[i] = 255
		}
	}
	var in bytes.Buffer
	if err := png.Encode(&in, img); err != nil {
		t.Fatal(err)
	}
	out, _, err := thumbnail(in.Bytes(), thumbnailSize)
	if err != nil {
		t.Fatal(err)
	}
	small, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	ratio := float64(width) / thumbnailSize
	faintest, darkest := 1e9, 0.0
	for line := 1; line < width/every-1; line++ {
		var ink float64
		for x := int(float64(line*every) / ratio); x < int(float64((line+1)*every)/ratio); x++ {
			grey, _, _, _ := small.At(x, small.Bounds().Dy()/2).RGBA()
			ink += 255 - float64(grey>>8)
		}
		faintest, darkest = min(faintest, ink), max(darkest, ink)
	}
	if faintest < 0.8*darkest {
		t.Errorf("equal lines come out between %.0f and %.0f dark", faintest, darkest)
	}
}

func TestPNGColours(t *testing.T) {
	chunk := func(kind, content string) string {
		body := kind + content
		return string(binary.BigEndian.AppendUint32(nil, uint32(len(content)))) + body +
			string(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE([]byte(body))))
	}
	profile, cicp, gamma := chunk("iCCP", "P3\x00\x00..."), chunk("cICP", "\x0c\x0d\x00\x01"), chunk("gAMA", "\x00\x00\xb1\x8f")
	bounds := image.Rect(0, 0, 1300, 10)
	for name, c := range map[string]struct {
		img  image.Image
		want string
	}{
		"colour":  {image.NewNRGBA(bounds), profile + cicp + gamma},
		"palette": {image.NewPaletted(bounds, color.Palette{color.Black, color.White}), profile + cicp + gamma},
		"grey":    {image.NewGray(bounds), cicp + gamma},
	} {
		var b bytes.Buffer
		if err := png.Encode(&b, c.img); err != nil {
			t.Fatal(err)
		}
		plain := b.String()
		in := plain[:33] + profile + cicp + chunk("tEXt", "Title\x00x") + gamma + plain[33:]
		out, _, err := thumbnail([]byte(in), thumbnailSize)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(pngColours(out)); got != c.want {
			t.Errorf("%s: kept %q, want %q", name, got, c.want)
		}
		if bytes.Contains(out, []byte("tEXt")) {
			t.Errorf("%s: kept a text", name)
		}
		if img, err := png.Decode(bytes.NewReader(out)); err != nil || img.Bounds().Dx() != thumbnailSize {
			t.Errorf("%s: the thumbnail does not decode: %v", name, err)
		}
		if out, _, _ := thumbnail([]byte(plain), thumbnailSize); len(pngColours(out)) != 0 {
			t.Errorf("%s: has colours that the original did not", name)
		}
	}
}
