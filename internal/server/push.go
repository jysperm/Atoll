package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/webpush"
)

// These endpoints are not among the operations: a subscription belongs to a
// browser or an app, not to an agent.

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	key, err := s.app.PushPublicKey(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"public_key": key, "filter": s.app.PushFilter(r.Context())})
}

func (s *Server) handlePushUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filter app.PushFilter `json:"filter"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "send a JSON object with a filter")
		return
	}
	if err := s.app.UpdatePushFilter(r.Context(), in.Filter); err != nil {
		s.fail(w, r, err)
		return
	}
	s.handlePush(w, r)
}

// handlePushSubscribe takes what PushSubscription.toJSON() gives in a browser.
func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	from, ok := s.credential(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "sign in first")
		return
	}
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "send a push subscription as JSON")
		return
	}
	id, err := s.app.SavePushSubscription(r.Context(), app.PushSubscription{
		Endpoint: in.Endpoint,
		Keys:     webpush.Keys{P256dh: decodeKey(in.Keys.P256dh), Auth: decodeKey(in.Keys.Auth)},
		Session:  from.session, Agent: from.agent,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

// decodeKey returns nil for what is not base64url, which is no valid key either.
func decodeKey(s string) []byte {
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		return nil
	}
	return key
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if err := s.app.DeletePushSubscription(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleManifest describes the interface as an app for the home screen,
// without which iPhones do not take notifications from it. Its icon is the mark
// of Atoll, not the owner's avatar: iPhones show it on every notification, where
// the owner's own face would stand beside what someone else did.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	icon := func(src, size string) map[string]string {
		return map[string]string{"src": src, "sizes": size + "x" + size, "type": "image/png"}
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "application/manifest+json")
	json.NewEncoder(w).Encode(map[string]any{
		"id": "/timeline", "start_url": "/timeline", "scope": "/", "display": "standalone",
		"name": "Atoll (" + s.cfg.Domain + ")", "short_name": "Atoll",
		"icons": []any{icon("/icon-192.png", "192"), icon("/assets/icon-512.png", "512")},
	})
}
