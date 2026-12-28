package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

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
	// Further pages belong to the same visit. What members of a group pull
	// says little: each gets only what the owner posted there.
	if q.Get("before") == "" && len(q["group"]) == 0 {
		s.app.RecordFeedVisit(r.Context(), requester, q.Get("since") != "")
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

func (s *Server) handleFollows(list string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.limit(w, r, "feed", 600) {
			return
		}
		doc, err := s.app.FollowsDocument(r.Context(), list, r.URL.Query().Get("before"))
		s.forEveryone(w, r, doc, err)
	}
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "feed", 600) {
		return
	}
	doc, err := s.app.GroupsDocument(r.Context())
	s.forEveryone(w, r, doc, err)
}

// forEveryone sends a document that does not depend on who asks.
func (s *Server) forEveryone(w http.ResponseWriter, r *http.Request, doc any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "feed", 600) {
		return
	}
	requester, ok := s.requester(w, r, nil)
	if !ok {
		return
	}
	h := w.Header()
	if requester == "" {
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "public, max-age=60")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	h.Set("Vary", "Signature-Agent")
	writeJSON(w, http.StatusOK, s.app.ProfileDocument(r.Context(), requester))
}

func (s *Server) handleCollections(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "feed", 600) {
		return
	}
	requester, ok := s.requester(w, r, nil)
	if !ok {
		return
	}
	doc, err := s.app.CollectionsDocument(r.Context(), requester)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	if requester == "" {
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "public, max-age=60")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	h.Set("Vary", "Signature-Agent")
	writeJSON(w, http.StatusOK, doc)
}

// pageOrData serves the page of an item, group or collection at its URL, and
// its data at the same URL followed by ".json".
func (s *Server) pageOrData(data func(r *http.Request, id, requester string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutSuffix(r.PathValue("id"), ".json")
		if !ok {
			s.handlePage(w, r)
			return
		}
		if !s.limit(w, r, "feed", 600) {
			return
		}
		requester, ok := s.requester(w, r, nil)
		if !ok {
			return
		}
		doc, err := data(r, id, requester)
		if errors.Is(err, app.ErrNotFound) {
			writeError(w, http.StatusNotFound, wire.NotFound(r.URL.Path))
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if requester == "" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Vary", "Signature-Agent")
		if _, ok := doc.(*wire.Feed); ok {
			w.Header().Set("Content-Type", wire.FeedContentType+"; charset=utf-8")
			json.NewEncoder(w).Encode(doc)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	}
}

func (s *Server) handleItem(r *http.Request, id, requester string) (any, error) {
	ctx := r.Context()
	item, err := s.app.Item(ctx, id, requester)
	if err != nil {
		return nil, err
	}
	s.app.RecordPostVisit(ctx, id, requester)
	return item, nil
}

func (s *Server) handleGroup(r *http.Request, id, requester string) (any, error) {
	return s.app.GroupDocument(r.Context(), s.cfg.BaseURL()+"/groups/"+id, requester)
}

func (s *Server) handleCollection(r *http.Request, id, requester string) (any, error) {
	return s.app.CollectionFeed(r.Context(), id, requester, r.URL.Query().Get("after"))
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

// handleDiscovery serves this instance's part of the index for discovery.
func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "discovery", 600) {
		return
	}
	if !s.app.ServeDiscovery(w, r) {
		writeError(w, http.StatusNotFound, "this instance does not take part in discovery")
	}
}

func (s *Server) handleMedia(w http.ResponseWriter, r *http.Request) {
	file, err := s.app.OpenMedia(r.Context(), r.PathValue("name"), s.isOwner(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", file.Mime)
	if file.Private {
		h.Set("Cache-Control", "private, no-store")
	} else {
		// What is at an address never changes. Shared caches keep it for a day
		// only, so that a deleted file does not stay reachable for long.
		h.Set("Cache-Control", "public, max-age=2592000, s-maxage=86400, immutable")
	}
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	http.ServeFile(w, r, file.Path)
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	file, err := s.app.OpenIcon(r.PathValue("name"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000, s-maxage=86400, immutable")
	http.ServeFile(w, r, file)
}
