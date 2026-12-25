package app

import (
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
