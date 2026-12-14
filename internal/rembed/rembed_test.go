// SPDX-License-Identifier: Apache-2.0

package rembed

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func loadForTest(t *testing.T) *Embedder {
	t.Helper()
	dir := os.Getenv("ATOLL_MODEL_DIR")
	if dir == "" {
		t.Skip("ATOLL_MODEL_DIR is not set")
	}
	e, err := Load(filepath.Join(dir, "multilingual-e5-small"), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

// The reference is the output of ONNX Runtime.
func TestAgainstReference(t *testing.T) {
	e := loadForTest(t)
	raw, err := os.ReadFile("testdata/golden-multilingual-e5-small.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Cases []struct {
			Text      string    `json:"text"`
			Embedding []float32 `json:"embedding"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, c := range golden.Cases {
		texts = append(texts, c.Text)
	}
	batch, err := e.Embed(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range golden.Cases {
		alone, err := e.Embed(context.Background(), []string{c.Text})
		if err != nil {
			t.Fatal(err)
		}
		for name, v := range map[string][]float32{"in a batch": batch[i], "alone": alone[0]} {
			var worst float64
			for j, want := range c.Embedding {
				worst = max(worst, math.Abs(float64(v[j]-want)))
			}
			if worst > 2e-4 {
				t.Errorf("%.40q %s is off by %g", c.Text, name, worst)
			}
		}
	}
	t.Logf("%d texts", len(texts))
}

func TestEmbedStopsWhenCancelled(t *testing.T) {
	e := loadForTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Embed(ctx, []string{"a", "b"}); err != context.Canceled {
		t.Errorf("got %v", err)
	}
}

func TestWiden(t *testing.T) {
	for h, want := range map[uint16]float32{0x3c00: 1, 0xc000: -2, 0x3555: 0.33325195, 0x0001: 1.0 / (1 << 24), 0x03ff: 1023.0 / (1 << 24), 0x0400: 1.0 / (1 << 14), 0x7bff: 65504, 0x8000: 0} {
		if got := widen(h); got != want {
			t.Errorf("%#04x: %g, want %g", h, got, want)
		}
	}
}

func TestDamagedWeights(t *testing.T) {
	for name, content := range map[string]string{
		"short":     "abc",
		"header":    "\xff\x00\x00\x00\x00\x00\x00\x00{}",
		"offsets":   "\x3b\x00\x00\x00\x00\x00\x00\x00" + `{"a":{"dtype":"F32","shape":[2],"data_offsets":[0,800]}}   `,
		"not there": "\x02\x00\x00\x00\x00\x00\x00\x00{}",
	} {
		path := filepath.Join(t.TempDir(), "model.safetensors")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadModel(path); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
