package embed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestDownloadGoesOnWhereItStopped(t *testing.T) {
	content := make([]byte, 1<<20)
	for i := range content {
		content[i] = byte(rand.Uint32())
	}
	sum := sha256.Sum256(content)
	var ranges []string
	broken := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "Atoll (jysperm/Atoll)" {
			t.Errorf("download sent User-Agent %q, want %q", got, "Atoll (jysperm/Atoll)")
		}
		ranges = append(ranges, r.Header.Get("Range"))
		if broken {
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			w.Write(content[:len(content)/2])
			return
		}
		from := 0
		if h := r.Header.Get("Range"); h != "" {
			from, _ = strconv.Atoi(h[len("bytes=") : len(h)-1])
			w.WriteHeader(http.StatusPartialContent)
		}
		w.Write(content[from:])
	}))
	defer server.Close()
	e := NewE5(t.TempDir(), server.Client(), 1)
	e.url = server.URL + "/"
	e.files = []file{{"model", int64(len(content)), hex.EncodeToString(sum[:])}}

	if err := e.Download(context.Background()); err == nil || e.Ready() {
		t.Fatalf("half a file was taken: %v", err)
	}
	if p := e.Progress(); p != 0.5 {
		t.Errorf("progress %v after half of it", p)
	}
	broken = false
	if err := e.Download(context.Background()); err != nil || !e.Ready() || e.Progress() != 1 {
		t.Fatalf("second attempt: %v, progress %v", err, e.Progress())
	}
	if len(ranges) != 2 || ranges[1] != "bytes=524288-" {
		t.Errorf("asked for %q", ranges)
	}

	e = NewE5(t.TempDir(), server.Client(), 1)
	e.url = server.URL + "/"
	e.files = []file{{"model", int64(len(content)), hex.EncodeToString(make([]byte, 32))}}
	for range 2 {
		if err := e.Download(context.Background()); err == nil || e.Ready() {
			t.Fatal("a file with another hash was taken")
		}
	}
	if last := ranges[len(ranges)-1]; last != "" {
		t.Errorf("went on from a wrong file: %q", last)
	}
}
