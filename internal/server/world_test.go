package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/config"
)

// world is a small internet for tests: several instances, and any other
// sites a test adds, that reach each other in memory by host name.
type world struct {
	t     *testing.T
	mu    sync.Mutex
	now   time.Time
	hosts map[string]http.Handler
	inst  map[string]*instance
	// requests records every request made between hosts, as "METHOD host/path".
	requests []string
}

type instance struct {
	domain  string
	app     *app.App
	srv     *Server
	handler http.Handler
}

var testIndex = fstest.MapFS{"index.html": {Data: []byte(
	`<!doctype html><html lang="en"><head><link rel="icon" href="/icon-64.png"><link rel="apple-touch-icon" href="/icon-192.png"><!--atoll:head--></head><body><div id="root"><!--atoll:root--></div></body></html>`)}, "assets/sw.js": {Data: []byte(`// worker`)}}

func newWorld(t *testing.T, names ...string) *world {
	t.Helper()
	w := &world{t: t, now: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC), hosts: map[string]http.Handler{}, inst: map[string]*instance{}}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, name := range names {
		cfg := &config.Config{Domain: name + ".test", DataDir: t.TempDir()}
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		a, err := app.Open(cfg, app.Options{Transport: w, Logger: quiet, Now: w.clock})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Close() })
		srv, err := New(a, testIndex, quiet)
		if err != nil {
			t.Fatal(err)
		}
		in := &instance{domain: cfg.Domain, app: a, srv: srv, handler: srv.Handler()}
		w.inst[name] = in
		w.hosts[cfg.Domain] = in.handler
	}
	return w
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	w.now = w.now.Add(d)
	w.mu.Unlock()
}

func (w *world) RoundTrip(req *http.Request) (*http.Response, error) {
	w.mu.Lock()
	handler := w.hosts[req.URL.Host]
	w.requests = append(w.requests, req.Method+" "+req.URL.Host+req.URL.Path)
	w.mu.Unlock()
	if handler == nil {
		return nil, errors.New("no such host: " + req.URL.Host)
	}
	var body io.Reader
	if req.Body != nil {
		body = req.Body
	}
	inbound := httptest.NewRequest(req.Method, req.URL.RequestURI(), body).WithContext(req.Context())
	inbound.Host = req.URL.Host
	inbound.Header = req.Header.Clone()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, inbound)
	res := rec.Result()
	res.Request = req
	return res, nil
}

// settle lets every instance pull, send and verify until things have had
// time to propagate. Time moves forward between rounds so that schedules and
// retry delays elapse.
func (w *world) settle() {
	w.t.Helper()
	ctx := context.Background()
	for range 4 {
		w.advance(16 * time.Minute)
		for _, in := range w.inst {
			if err := in.app.Refresh(ctx); err != nil {
				w.t.Fatal(err)
			}
		}
	}
}

func (w *world) get(name string) *instance {
	in := w.inst[name]
	if in == nil {
		w.t.Fatalf("no instance %q", name)
	}
	return in
}

// fetch makes a request to a host from outside, unsigned.
func (w *world) fetch(method, url, contentType, body string) *http.Response {
	w.t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := w.RoundTrip(req)
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

// eventually waits for something that a request leaves running.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("did not happen: %s", what)
}

// byID is the address that serves the item with a URL on its own.
func byID(itemURL string) string {
	return itemURL + ".json"
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func timelineTexts(t *testing.T, in *instance, q app.TimelineQuery) []string {
	t.Helper()
	q.View = "chronological"
	tl, err := in.app.Timeline(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, e := range tl.Entries {
		texts = append(texts, e.Post.Content)
	}
	return texts
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func wantTexts(t *testing.T, got []string, present []string, absent []string) {
	t.Helper()
	for _, s := range present {
		if !contains(got, s) {
			t.Errorf("missing %q; have %q", s, got)
		}
	}
	for _, s := range absent {
		if contains(got, s) {
			t.Errorf("should not have %q; have %q", s, got)
		}
	}
}
