// SPDX-License-Identifier: Apache-2.0

package rembed

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// weights is a safetensors file: an 8-byte length, a JSON header, and the
// tensors. The file stays mapped, and tensors are widened to float32 when read.
type weights struct {
	path    string
	file    []byte
	unmap   func() error
	tensors map[string]storedTensor
}

type storedTensor struct {
	half  bool // F16, otherwise F32
	shape []int
	raw   []byte
}

func openWeights(path string) (*weights, error) {
	file, unmap, err := mapFile(path)
	if err != nil {
		return nil, err
	}
	w := &weights{path: path, file: file, unmap: unmap, tensors: map[string]storedTensor{}}
	if err := w.parse(); err != nil {
		unmap()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return w, nil
}

func (w *weights) parse() error {
	if len(w.file) < 8 {
		return fmt.Errorf("the file is too short")
	}
	size := binary.LittleEndian.Uint64(w.file)
	if size > uint64(len(w.file)-8) {
		return fmt.Errorf("the header is longer than the file")
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(w.file[8:8+size], &header); err != nil {
		return err
	}
	data := w.file[8+size:]
	for name, raw := range header {
		if name == "__metadata__" {
			continue
		}
		var e struct {
			DType       string    `json:"dtype"`
			Shape       []int     `json:"shape"`
			DataOffsets [2]uint64 `json:"data_offsets"`
		}
		if err := json.Unmarshal(raw, &e); err != nil {
			return err
		}
		width := 4
		switch e.DType {
		case "F32":
		case "F16":
			width = 2
		default:
			continue // position_ids, which are not weights
		}
		count := 1
		for _, d := range e.Shape {
			count *= d
		}
		start, end := e.DataOffsets[0], e.DataOffsets[1]
		if start > end || end > uint64(len(data)) || count < 0 || uint64(count*width) != end-start {
			return fmt.Errorf("the tensor %s does not fit its place", name)
		}
		w.tensors[name] = storedTensor{half: width == 2, shape: e.Shape, raw: data[start:end]}
	}
	return nil
}

// tensor finds a tensor of the shape the model needs.
func (w *weights) tensor(name string, shape ...int) (storedTensor, error) {
	t, ok := w.tensors[name]
	if !ok {
		return t, fmt.Errorf("%s: there is no tensor %s", w.path, name)
	}
	if !slices.Equal(t.shape, shape) {
		return t, fmt.Errorf("%s: the tensor %s has the shape %v, not %v", w.path, name, t.shape, shape)
	}
	return t, nil
}

// read widens the values from the given index on.
func (t storedTensor) read(dst []float32, from int) {
	if t.half {
		raw := t.raw[2*from : 2*(from+len(dst))]
		for i := range dst {
			dst[i] = widen(binary.LittleEndian.Uint16(raw[2*i:]))
		}
		return
	}
	raw := t.raw[4*from : 4*(from+len(dst))]
	for i := range dst {
		dst[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
	}
}

func (t storedTensor) all() []float32 {
	count := 1
	for _, d := range t.shape {
		count *= d
	}
	out := make([]float32, count)
	t.read(out, 0)
	return out
}

// widen turns a half-precision float into a float32.
func widen(h uint16) float32 {
	sign := uint32(h>>15) << 31
	exp := uint32(h>>10) & 0x1f
	man := uint32(h) & 0x3ff
	switch exp {
	case 0:
		if man == 0 {
			return math.Float32frombits(sign)
		}
		// A subnormal half is a normal float32.
		e := uint32(127 - 15 + 1)
		for man&0x400 == 0 {
			man <<= 1
			e--
		}
		return math.Float32frombits(sign | e<<23 | (man&0x3ff)<<13)
	case 0x1f:
		return math.Float32frombits(sign | 0xff<<23 | man<<13)
	default:
		return math.Float32frombits(sign | (exp+127-15)<<23 | man<<13)
	}
}
