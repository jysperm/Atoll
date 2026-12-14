// SPDX-License-Identifier: Apache-2.0

package rembed

import (
	"fmt"
	"math"
	"sync"

	"github.com/jysperm/Atoll/internal/rembed/tensor"
)

// The architecture of multilingual-e5-small: a BERT encoder.
const (
	vocabulary = 250037
	positions  = 512
	hidden     = 384
	layers     = 12
	heads      = 12
	headSize   = hidden / heads
	inner      = 1536
	normEps    = 1e-12
)

// dense is one linear layer. Where a SIMD kernel is available the weights are
// packed into the layout the kernel streams, and only that is kept. Otherwise
// raw is [out, in], as in the file.
type dense struct {
	packed *tensor.PackedB
	raw    []float32
	bias   []float32
	in     int
	out    int
}

func newDense(raw, bias []float32, in, out int) dense {
	if p, err := tensor.PackB(raw, in, out); err == nil {
		return dense{packed: p, bias: bias, in: in, out: out}
	}
	return dense{raw: raw, bias: bias, in: in, out: out}
}

// layer has the projections of Q, K and V fused into one [3*hidden, hidden]
// matrix: one multiplication in place of three.
type layer struct {
	qkv, attnOut, ffn1, ffn2 dense
	attnNormG, attnNormB     []float32
	outNormG, outNormB       []float32
}

type model struct {
	file *weights
	// words is the table of token embeddings, four fifths of the model. A text
	// needs a row of it per token, so it stays in the file.
	words        storedTensor
	positions    []float32
	segment      []float32
	normG, normB []float32
	layers       [layers]layer

	scratch sync.Pool
}

func loadModel(path string) (*model, error) {
	file, err := openWeights(path)
	if err != nil {
		return nil, err
	}
	m := &model{file: file}
	m.scratch.New = func() any { return new(scratch) }
	if err := m.load(); err != nil {
		file.unmap()
		return nil, err
	}
	readRandomly(file.file)
	return m, nil
}

func (m *model) load() (err error) {
	get := func(name string, shape ...int) []float32 {
		t, e := m.file.tensor(name, shape...)
		if e != nil {
			if err == nil {
				err = e
			}
			return nil
		}
		return t.all()
	}
	if m.words, err = m.file.tensor("embeddings.word_embeddings.weight", vocabulary, hidden); err != nil {
		return err
	}
	m.positions = get("embeddings.position_embeddings.weight", positions, hidden)
	m.segment = get("embeddings.token_type_embeddings.weight", 2, hidden)
	m.normG = get("embeddings.LayerNorm.weight", hidden)
	m.normB = get("embeddings.LayerNorm.bias", hidden)
	for i := range m.layers {
		p := fmt.Sprintf("encoder.layer.%d.", i)
		attn := p + "attention.self."
		var w, b []float32
		for _, part := range []string{"query", "key", "value"} {
			w = append(w, get(attn+part+".weight", hidden, hidden)...)
			b = append(b, get(attn+part+".bias", hidden)...)
		}
		pair := func(name string, in, out int) ([]float32, []float32, int, int) {
			return get(p+name+".weight", out, in), get(p+name+".bias", out), in, out
		}
		if err != nil {
			return err
		}
		m.layers[i] = layer{
			qkv:       newDense(w, b, hidden, 3*hidden),
			attnOut:   newDense(pair("attention.output.dense", hidden, hidden)),
			ffn1:      newDense(pair("intermediate.dense", hidden, inner)),
			ffn2:      newDense(pair("output.dense", inner, hidden)),
			attnNormG: get(p+"attention.output.LayerNorm.weight", hidden),
			attnNormB: get(p+"attention.output.LayerNorm.bias", hidden),
			outNormG:  get(p+"output.LayerNorm.weight", hidden),
			outNormB:  get(p+"output.LayerNorm.bias", hidden),
		}
	}
	return err
}

// scratch holds the intermediate buffers of one pass. They keep their capacity
// between uses: about 25 MB after a text of the maximal length.
//
// What a multiplication writes (qkv, attnOut, ffnHidden, ffnOut) and aPack have
// tensor.PackAPad(seq) rows: the packed kernel writes whole 4-row tiles.
type scratch struct {
	workers    int
	pool       *tensor.Pool
	x          []float32 // [seq, hidden]
	qkv        []float32 // [pad, 3*hidden]
	ctxOut     []float32 // [seq, hidden]
	attnOut    []float32 // [pad, hidden]
	ffnOut     []float32 // [pad, hidden]
	ffnHidden  []float32 // [pad, inner]
	aPack      []float32 // [pad, inner]
	scores     []float32 // [heads, seq, seq]
	qh, kh, ch []float32 // [heads, seq, headSize]
	vhT        []float32 // [heads, headSize, seq]
}

func (s *scratch) resize(seq int) {
	pad := tensor.PackAPad(seq)
	for _, b := range []struct {
		buf *[]float32
		n   int
	}{
		{&s.x, seq * hidden}, {&s.qkv, pad * 3 * hidden}, {&s.ctxOut, seq * hidden},
		{&s.attnOut, pad * hidden}, {&s.ffnOut, pad * hidden}, {&s.ffnHidden, pad * inner},
		{&s.aPack, pad * inner}, {&s.scores, heads * seq * seq},
		{&s.qh, seq * hidden}, {&s.kh, seq * hidden}, {&s.ch, seq * hidden}, {&s.vhT, hidden * seq},
	} {
		if cap(*b.buf) < b.n {
			*b.buf = make([]float32, b.n)
		}
		*b.buf = (*b.buf)[:b.n]
	}
}

// apply computes dst = x*W + bias for seq rows.
func (d *dense) apply(dst, x []float32, seq int, s *scratch) {
	if d.packed != nil {
		tensor.MatMulPacked(dst, x, d.packed, seq, s.aPack[:tensor.PackAPad(seq)*d.in], s.pool)
	} else {
		tensor.MatMulWorkers(dst, x, d.raw, seq, d.in, d.out, s.workers)
	}
	tensor.AddBias(dst, d.bias, seq, d.out)
}

// embed runs the encoder over the tokens of one text, and returns the
// normalized mean of the last layer.
func (m *model) embed(ids []int64, workers int) ([]float32, error) {
	seq := len(ids)
	if seq == 0 || seq > positions {
		return nil, fmt.Errorf("a text of %d tokens", seq)
	}
	s := m.scratch.Get().(*scratch)
	defer m.scratch.Put(s)
	s.resize(seq)
	// The workers spin between the 36 or so fan-outs of a pass: waking
	// goroutines took half the time of a short text.
	s.workers = workers
	s.pool = tensor.NewPool(workers - 1)
	defer s.pool.Stop()

	x := s.x
	for i, id := range ids {
		if id < 0 || id >= vocabulary {
			return nil, fmt.Errorf("there is no token %d", id)
		}
		row := x[i*hidden : (i+1)*hidden]
		m.words.read(row, int(id)*hidden)
		for j, p := range m.positions[i*hidden : (i+1)*hidden] {
			// One segment only, the first.
			row[j] += p + m.segment[j]
		}
	}
	tensor.LayerNorm(x, m.normG, m.normB, seq, hidden, normEps)
	for i := range m.layers {
		l := &m.layers[i]
		l.qkv.apply(s.qkv, x, seq, s)
		m.attend(s, seq)
		l.attnOut.apply(s.attnOut, s.ctxOut, seq, s)
		tensor.Add(x, s.attnOut[:seq*hidden])
		tensor.LayerNorm(x, l.attnNormG, l.attnNormB, seq, hidden, normEps)

		l.ffn1.apply(s.ffnHidden, x, seq, s)
		s.pool.Run(seq, func(i int) { tensor.GELU(s.ffnHidden[i*inner : (i+1)*inner]) })
		l.ffn2.apply(s.ffnOut, s.ffnHidden[:seq*inner], seq, s)
		tensor.Add(x, s.ffnOut[:seq*hidden])
		tensor.LayerNorm(x, l.outNormG, l.outNormB, seq, hidden, normEps)
	}

	mean := make([]float32, hidden)
	for i := range seq {
		for j, v := range x[i*hidden : (i+1)*hidden] {
			mean[j] += v
		}
	}
	tensor.L2Normalize(mean)
	return mean, nil
}

// attend is scaled dot-product attention. Each head does all of its work in one
// worker, which keeps its panels in the cache, and writes only its own parts of
// the buffers.
func (m *model) attend(s *scratch, seq int) {
	scale := float32(1 / math.Sqrt(headSize))
	s.pool.Run(heads, func(h int) {
		off, size := h*headSize, seq*headSize
		q, k, c := s.qh[h*size:(h+1)*size], s.kh[h*size:(h+1)*size], s.ch[h*size:(h+1)*size]
		vT := s.vhT[h*size : (h+1)*size]
		scores := s.scores[h*seq*seq : (h+1)*seq*seq]
		for i := range seq {
			row := s.qkv[i*3*hidden:]
			copy(q[i*headSize:(i+1)*headSize], row[off:])
			copy(k[i*headSize:(i+1)*headSize], row[hidden+off:])
			for d, v := range row[2*hidden+off : 2*hidden+off+headSize] {
				vT[d*seq+i] = v
			}
		}
		// The heads are what runs in parallel, so these are serial.
		tensor.MatMulSerial(scores, q, k, seq, headSize, seq)
		for i := range scores {
			scores[i] *= scale
		}
		tensor.Softmax(scores, seq, seq)
		tensor.MatMulSerial(c, scores, vT, seq, seq, headSize)
		for i := range seq {
			copy(s.ctxOut[i*hidden+off:i*hidden+off+headSize], c[i*headSize:])
		}
	})
}
