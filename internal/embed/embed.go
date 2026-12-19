// Package embed turns text into vectors with an open model, on the processor
// alone. The model is not part of the binary: it is downloaded when first needed,
// and is in memory only while in use.
package embed

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jysperm/Atoll/internal/rembed"
)

type file struct {
	name   string
	size   int64
	sha256 string
}

// Everyone in a network has to compute the same vectors, so the files are
// pinned by their hashes. They are those of
// huggingface.co/intfloat/multilingual-e5-small with the weights rounded to half
// precision, which is half the download and gives the same vectors. They are
// served from a place of our own because Hugging Face cannot be reached from
// everywhere.
const (
	e5Name = "multilingual-e5-small"
	e5URL  = "https://releases.atoll.land/models/multilingual-e5-small-half/"
)

var e5Files = []file{
	{"sentencepiece.bpe.model", 5069051, "cfc8146abe2a0488e9e2a0c56de7952f7c11ab059eca145a0a727afce0db2865"},
	{"model.safetensors", 235329896, "8cba5b9db04123ffe08bac3a77fdc684ef0ae0f31d3b78d8c53ed8494b4b9aef"},
}

// idleTime is how long the model stays in memory after its last use. It takes
// about 120 MB there, and a fraction of a second to load.
const idleTime = 2 * time.Minute

// E5 is multilingual-e5-small without its language directions; see Neutral.
type E5 struct {
	dir     string
	url     string
	files   []file
	client  *http.Client
	workers int

	downloading sync.Mutex
	received    atomic.Int64

	// mu also keeps embeddings from running at the same time: each uses all the
	// workers it was given, and together they would only slow down the server.
	mu     sync.Mutex
	loaded *rembed.Embedder
	unload *time.Timer
}

// NewE5 keeps the model's files in dir. workers is how many processor cores it may use.
func NewE5(dir string, client *http.Client, workers int) *E5 {
	return &E5{dir: filepath.Join(dir, e5Name), url: e5URL, files: e5Files, client: client, workers: max(1, workers)}
}

func (e *E5) Model() string { return e5Name + "-neutral" }

// Ready reports whether the files are there.
func (e *E5) Ready() bool {
	for _, f := range e.files {
		if info, err := os.Stat(filepath.Join(e.dir, f.name)); err != nil || info.Size() != f.size {
			return false
		}
	}
	return true
}

// Progress is how much of the model is there, from 0 to 1.
func (e *E5) Progress() float64 {
	var total int64
	for _, f := range e.files {
		total += f.size
	}
	return min(1, float64(e.received.Load())/float64(total))
}

func (e *E5) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	out, err := e.EmbedRaw(ctx, texts, query)
	for i, v := range out {
		out[i] = Neutral(v)
	}
	return out, err
}

// EmbedRaw returns the vectors as the model gives them, which is what the
// language directions are learnt from.
func (e *E5) EmbedRaw(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	// The model was trained with these prefixes.
	prefix := "passage: "
	if query {
		prefix = "query: "
	}
	prefixed := make([]string, len(texts))
	for i, t := range texts {
		prefixed[i] = prefix + t
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.load(ctx); err != nil {
		return nil, err
	}
	defer e.unload.Reset(idleTime)
	return e.loaded.Embed(ctx, prefixed)
}

func (e *E5) load(ctx context.Context) error {
	if e.loaded != nil {
		return nil
	}
	if err := e.Download(ctx); err != nil {
		return fmt.Errorf("download the model: %w", err)
	}
	m, err := rembed.Load(e.dir, e.workers)
	if err != nil {
		return err
	}
	e.loaded = m
	e.unload = time.AfterFunc(idleTime, e.release)
	// Loading leaves as much garbage as the model itself takes.
	debug.FreeOSMemory()
	return nil
}

func (e *E5) release() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.loaded != nil {
		e.loaded.Close()
		e.loaded = nil
		debug.FreeOSMemory()
	}
}

func (e *E5) Close() error {
	e.release()
	return nil
}

// Download gets what is missing of the model. After a failure, calling it again
// goes on from there.
func (e *E5) Download(ctx context.Context) error {
	e.downloading.Lock()
	defer e.downloading.Unlock()
	var before int64
	for _, f := range e.files {
		e.received.Store(before)
		path := filepath.Join(e.dir, f.name)
		// The hash was checked before the file got this name.
		if info, err := os.Stat(path); err != nil || info.Size() != f.size {
			if err := os.MkdirAll(e.dir, 0o700); err != nil {
				return err
			}
			if err := e.fetch(ctx, f, path); err != nil {
				return fmt.Errorf("%s: %w", f.name, err)
			}
		}
		before += f.size
	}
	e.received.Store(before)
	return nil
}

// stalledAfter is how long a download may bring nothing. There is no limit for
// the whole of it.
const stalledAfter = time.Minute

func (e *E5) fetch(ctx context.Context, f file, path string) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(stalledAfter, func() { cancel(errors.New("the download stalled")) })
	defer stalled.Stop()

	part, err := os.OpenFile(path+".part", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer part.Close()
	hash := sha256.New()
	have, err := io.Copy(hash, part)
	if err != nil {
		return err
	}
	if have < f.size {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.url+f.name, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Atoll (jysperm/Atoll)")
		if have > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		res, err := e.client.Do(req)
		if err != nil {
			return cmp.Or(context.Cause(ctx), err)
		}
		defer res.Body.Close()
		switch {
		case res.StatusCode == http.StatusPartialContent && have > 0:
		case res.StatusCode == http.StatusOK:
			have = 0
			hash.Reset()
			if err := part.Truncate(0); err != nil {
				return err
			}
			if _, err := part.Seek(0, io.SeekStart); err != nil {
				return err
			}
		default:
			return fmt.Errorf("the server answered %d", res.StatusCode)
		}
		e.received.Add(have)
		progress := writerFunc(func(b []byte) (int, error) {
			stalled.Reset(stalledAfter)
			e.received.Add(int64(len(b)))
			return len(b), nil
		})
		n, err := io.Copy(io.MultiWriter(part, hash, progress), io.LimitReader(res.Body, f.size-have+1))
		if err != nil {
			return cmp.Or(context.Cause(ctx), err)
		}
		if have += n; have < f.size {
			return io.ErrUnexpectedEOF
		}
	}
	// Windows neither renames nor removes a file that is open.
	if err := part.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != f.sha256 {
		os.Remove(path + ".part")
		return fmt.Errorf("the file is not the expected one (%s)", got)
	}
	return os.Rename(path+".part", path)
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(b []byte) (int, error) { return w(b) }
