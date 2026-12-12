package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

func (s *Server) handleInstance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, s.app.InstanceDocument(r.Context()))
}

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.app.KeyDirectory(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", wire.KeysContentType)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
	json.NewEncoder(w).Encode(keys)
}

// requester identifies who signed a protocol request. It writes the error
// response itself when the signature is present but does not hold.
func (s *Server) requester(w http.ResponseWriter, r *http.Request, body []byte) (string, bool) {
	domain, err := s.app.Authenticate(r, body)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "signature rejected: "+err.Error())
		return "", false
	}
	return domain, true
}

func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "feed", 600) {
		return
	}
	requester, ok := s.requester(w, r, nil)
	if !ok {
		return
	}
	q := r.URL.Query()
	feed, err := s.app.Feed(r.Context(), app.FeedQuery{
		Requester: requester,
		Groups:    q["group"],
		Since:     q.Get("since"),
		Before:    q.Get("before"),
		ID:        q.Get("id"),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	body, err := json.Marshal(feed)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", wire.FeedContentType+"; charset=utf-8")
	if requester == "" {
		// What an anonymous reader gets is public, so other sites and caches may use it.
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "public, max-age=60")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	// What is served depends on who signed the request.
	h.Set("Vary", "Signature-Agent")
	sum := sha256.Sum256(body)
	etag := `"` + base64.RawURLEncoding.EncodeToString(sum[:12]) + `"`
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(body)
}

func (s *Server) handleGroup(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "feed", 600) {
		return
	}
	requester, ok := s.requester(w, r, nil)
	if !ok {
		return
	}
	doc, err := s.app.GroupDocument(r.Context(), r.URL.Query().Get("id"), requester)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Vary", "Signature-Agent")
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleWebmention(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "webmention", 120) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, "malformed form")
		return
	}
	signer, ok := s.requester(w, r, body)
	if !ok {
		return
	}
	if signer == "" && !s.limit(w, r, "webmention-outside", 20) {
		return
	}
	if err := s.app.ReceiveWebmention(r.Context(), signer, form.Get("source"), form.Get("target")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	requester, ok := s.requester(w, r, nil)
	if !ok {
		return
	}
	file, err := s.app.OpenMedia(r.Context(), r.PathValue("name"), requester, s.isOwner(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", file.Mime)
	// Whether a file may be seen can depend on who asks, so shared caches must not keep it.
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	http.ServeFile(w, r, file.Path)
}
