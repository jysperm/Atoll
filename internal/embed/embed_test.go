package embed

import (
	"context"
	"net/http"
	"os"
	"testing"
)

// Needs the model, about 240 MB: ATOLL_MODEL_DIR=… go test ./internal/embed
func TestE5FindsMeaning(t *testing.T) {
	dir := os.Getenv("ATOLL_MODEL_DIR")
	if dir == "" {
		t.Skip("ATOLL_MODEL_DIR is not set")
	}
	e := NewE5(dir, http.DefaultClient, 4)
	defer e.Close()
	ctx := context.Background()
	query, err := e.Embed(ctx, []string{"户外登山"}, true)
	if err != nil {
		t.Fatal(err)
	}
	posts, err := e.Embed(ctx, []string{"周末去阳朔攀岩,岩壁很棒", "How to bake sourdough bread at home", "央行宣布下调利率"}, false)
	if err != nil {
		t.Fatal(err)
	}
	dot := func(a, b []float32) (sum float32) {
		for i := range a {
			sum += a[i] * b[i]
		}
		return sum
	}
	t.Log(dot(query[0], posts[0]), dot(query[0], posts[1]), dot(query[0], posts[2]))
	if dot(query[0], posts[0]) <= max(dot(query[0], posts[1]), dot(query[0], posts[2])) {
		t.Error("the climbing post is not the closest to a search for mountaineering")
	}
	// A post on the topic is close in another language too.
	query, err = e.Embed(ctx, []string{"baking bread at home"}, true)
	if err != nil {
		t.Fatal(err)
	}
	posts, err = e.Embed(ctx, []string{"今天在家烤了酸面包,面团发酵了一夜", "The central bank cut interest rates"}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(dot(query[0], posts[0]), dot(query[0], posts[1]))
	if dot(query[0], posts[0]) <= dot(query[0], posts[1]) {
		t.Error("a Chinese post about baking is further from an English search for it than an English post about money")
	}
	e.release()
	if _, err := e.Embed(ctx, []string{"again"}, false); err != nil {
		t.Errorf("after being released: %v", err)
	}
}
