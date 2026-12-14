package discovery

import (
	"embed"
	"fmt"
	"io/fs"
)

// Each file in networks holds the cells of one network: the centres of a k-means
// clustering of texts by their vectors, one after another, a byte for each
// dimension. Starting from the cells of the previous network keeps most posts
// where they are.
//
//go:embed networks
var networkFiles embed.FS

// Networks returns the networks this release takes part in, the newest first.
// To replace one, add its successor and keep it for a few releases: instances
// find each other's posts only through a network they have in common.
func Networks() ([]*Network, error) {
	var out []*Network
	for _, n := range []struct {
		model        string
		dims, copies int
		trained      string // also the name of the file
	}{
		{model: "multilingual-e5-small-neutral", dims: 384, copies: 3, trained: "2026-12"},
	} {
		raw, err := fs.ReadFile(networkFiles, "networks/"+n.trained+".cells")
		if err != nil {
			return nil, err
		}
		if len(raw) == 0 || len(raw)%n.dims != 0 {
			return nil, fmt.Errorf("the cells of %s are damaged", n.trained)
		}
		network := NewNetwork(n.model, n.copies, DecodeCells(raw, n.dims))
		network.Trained = n.trained
		out = append(out, network)
	}
	return out, nil
}

func DecodeCells(raw []byte, dims int) [][]float32 {
	var out [][]float32
	for i := 0; i+dims <= len(raw); i += dims {
		c := make([]float32, dims)
		for j, b := range raw[i : i+dims] {
			c[j] = float32(int8(b)) / 127
		}
		out = append(out, c)
	}
	return out
}
