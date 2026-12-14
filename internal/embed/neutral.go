package embed

import (
	_ "embed"
	"encoding/binary"
	"math"
)

// The model puts texts of one language close together, whatever they are about.
// A search then finds little in other languages, and a language fills a few
// cells of the index. So the directions in which languages differ are taken out
// of every vector. They span the mean vectors of texts in 22 languages, and are
// orthogonal unit vectors of little-endian floats, one after another.
//
// Other directions make other vectors: they need another model name.
//
//go:embed e5.languages
var e5Languages []byte

var languageDirections = func() (out [][]float32) {
	const dims = 384
	for raw := e5Languages; len(raw) > 0; raw = raw[4*dims:] {
		d := make([]float32, dims)
		for i := range d {
			d[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
		}
		out = append(out, d)
	}
	return out
}()

// Neutral returns a vector of the model without the language directions, as a
// unit vector.
func Neutral(v []float32) []float32 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	for _, d := range languageDirections {
		var along float64
		for i, x := range d {
			along += out[i] * float64(x)
		}
		for i, x := range d {
			out[i] -= along * float64(x)
		}
	}
	var length float64
	for _, x := range out {
		length += x * x
	}
	length = math.Sqrt(length)
	neutral := make([]float32, len(v))
	if length == 0 {
		return neutral
	}
	for i, x := range out {
		neutral[i] = float32(x / length)
	}
	return neutral
}
