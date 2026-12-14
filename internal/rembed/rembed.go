// SPDX-License-Identifier: Apache-2.0

// Package rembed runs multilingual-e5-small on the processor, in pure Go. It
// comes from github.com/rostamlabs/rembed; see README.md.
package rembed

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/jysperm/Atoll/internal/rembed/sentencepiece"
	"github.com/jysperm/Atoll/internal/rembed/tensor"
)

// Embedder turns texts into unit vectors. It can be used concurrently.
type Embedder struct {
	tokenizer *sentencepiece.Tokenizer
	model     *model
	workers   int
}

// Load reads sentencepiece.bpe.model and model.safetensors, in full or half
// precision, from a directory. They must stay as they are until Close. workers
// is how many cores an Embed uses.
func Load(dir string, workers int) (*Embedder, error) {
	t, err := sentencepiece.New(filepath.Join(dir, "sentencepiece.bpe.model"))
	if err != nil {
		return nil, err
	}
	if t.VocabSize() > vocabulary {
		return nil, fmt.Errorf("the tokenizer has %d tokens, the model %d", t.VocabSize(), vocabulary)
	}
	m, err := loadModel(filepath.Join(dir, "model.safetensors"))
	if err != nil {
		return nil, err
	}
	return &Embedder{tokenizer: t, model: m, workers: max(1, workers)}, nil
}

// Close must not be called during an Embed.
func (e *Embedder) Close() error { return e.model.file.unmap() }

// Embed returns a vector for each text. Several texts are spread over the
// workers, each computed on its own, so the result does not depend on the batch.
func (e *Embedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([][]float32, len(texts))
	errs := make([]error, len(texts))
	across := min(e.workers, len(texts))
	within := e.workers / across
	tensor.ParallelForCap(across, len(texts), func(i int) {
		if errs[i] = ctx.Err(); errs[i] != nil {
			return
		}
		ids, _ := e.tokenizer.Encode(texts[i], positions)
		out[i], errs[i] = e.model.embed(ids, within)
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("text %d: %w", i, err)
		}
	}
	return out, nil
}
