package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

const (
	// Since it was last used.
	sessionLifetime  = 90 * 24 * time.Hour
	setupLifetime    = 7 * 24 * time.Hour
	ceremonyLifetime = 5 * time.Minute
)

func randomToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// --- Sessions ---

// cookieName differs per port on localhost, where several instances share
// the host name localhost and would otherwise overwrite each other's cookie.
func (s *Server) cookieName() string {
	if _, port, err := net.SplitHostPort(s.cfg.Domain); err == nil {
		return "atoll_session_" + port
	}
	return "atoll_session"
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) error {
	token := randomToken(32)
	now := s.app.Now()
	_, err := s.app.DB().ExecContext(r.Context(),
		`INSERT INTO sessions (hash, created_at, expires_at) VALUES (?, ?, ?)`,
		hashToken(token), now.UnixMilli(), now.Add(sessionLifetime).UnixMilli())
	if err != nil {
		return err
	}
	s.setSessionCookie(w, token, now)
	return nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, now time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    token,
		Path:     "/",
		Expires:  now.Add(sessionLifetime),
		HttpOnly: true,
		Secure:   !s.cfg.DebugLocalhost,
		SameSite: http.SameSiteLaxMode,
	})
}

// renewSession makes the session of a request last from now on. Clients ask
// for /api/session often, so once a day is enough.
func (s *Server) renewSession(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return
	}
	now := s.app.Now()
	res, err := s.app.DB().ExecContext(r.Context(), `UPDATE sessions SET expires_at = ? WHERE hash = ? AND expires_at BETWEEN ? AND ?`,
		now.Add(sessionLifetime).UnixMilli(), hashToken(c.Value), now.UnixMilli(), now.Add(sessionLifetime-24*time.Hour).UnixMilli())
	if err != nil {
		s.log.Warn("renewing a session", "error", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.setSessionCookie(w, c.Value, now)
	}
}

// credential is what a request from the owner carries: the hash of the
// session of a browser, or the id of the agent that a token belongs to.
type credential struct{ session, agent string }

func (s *Server) credential(r *http.Request) (credential, bool) {
	if c, err := r.Cookie(s.cookieName()); err == nil && c.Value != "" {
		hash := hashToken(c.Value)
		var expires int64
		err := s.app.DB().QueryRowContext(r.Context(), `SELECT expires_at FROM sessions WHERE hash = ?`, hash).Scan(&expires)
		if err == nil && expires > s.app.Now().UnixMilli() {
			return credential{session: hash}, true
		}
	}
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if agent := s.agentOf(r.Context(), token); agent != "" {
			return credential{agent: agent}, true
		}
	}
	return credential{}, false
}

func (s *Server) isOwner(r *http.Request) bool {
	_, ok := s.credential(r)
	return ok
}

func (s *Server) owner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isOwner(r) {
			writeError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cookieName()); err == nil {
		s.app.DB().ExecContext(r.Context(), `DELETE FROM sessions WHERE hash = ?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: !s.cfg.DebugLocalhost, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	profile := s.app.Profile(ctx)
	profile.SummaryHTML = s.app.RenderSummary(ctx, profile.Summary)
	out := map[string]any{
		"owner":        s.isOwner(r),
		"setup":        s.passkeyCount(ctx) == 0,
		"no_auth":      s.cfg.DebugNoAuth,
		"domain":       s.cfg.Domain,
		"base_url":     s.cfg.BaseURL(),
		"profile_path": s.cfg.ProfilePath,
		"profile":      profile,
	}
	if out["owner"].(bool) {
		s.renewSession(w, r)
		out["unread"] = s.app.UnreadNotifications(ctx)
		out["version"] = s.app.Version()
		out["agents"] = map[string]bool{"connected": s.agentCount(ctx) > 0, "proactive": s.app.AgentSettings(ctx).Proactive}
		if update := s.app.Update(); update != "" {
			out["update"] = update
		}
		if s.cfg.ManagedBy != "" {
			out["managed_by"] = s.cfg.ManagedBy
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleDebugLogin signs in without a passkey, for tests, which have no
// authenticator, and for trying Atoll out.
func (s *Server) handleDebugLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.DebugNoAuth {
		writeError(w, http.StatusNotFound, "no such endpoint")
		return
	}
	if err := s.startSession(w, r); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Setup ---

// SetupURL returns a one-time link for registering the first passkey, or ""
// when the instance already has one. The link is shown in the server's log,
// so only someone who operates the instance can claim it.
func (s *Server) SetupURL(ctx context.Context) (string, error) {
	if s.passkeyCount(ctx) > 0 {
		return "", nil
	}
	return s.NewSetupURL(ctx)
}

// NewSetupURL issues a fresh setup link, replacing any earlier one. It also
// serves as recovery when every passkey is lost.
func (s *Server) NewSetupURL(ctx context.Context) (string, error) {
	token := randomToken(24)
	if err := s.app.SetSetting(ctx, "setup_token", hashToken(token)); err != nil {
		return "", err
	}
	expires := s.app.Now().Add(setupLifetime).UTC().Format(time.RFC3339)
	if err := s.app.SetSetting(ctx, "setup_token_expires", expires); err != nil {
		return "", err
	}
	return s.cfg.BaseURL() + "/setup?token=" + token, nil
}

func (s *Server) validSetupToken(ctx context.Context, token string) bool {
	stored := s.app.Setting(ctx, "setup_token")
	if token == "" || stored == "" {
		return false
	}
	expires, err := time.Parse(time.RFC3339, s.app.Setting(ctx, "setup_token_expires"))
	if err != nil || s.app.Now().After(expires) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(stored)) == 1
}

// --- Passkeys ---

func (s *Server) passkeyCount(ctx context.Context) int {
	var n int
	s.app.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys`).Scan(&n)
	return n
}

func (s *Server) agentCount(ctx context.Context) int {
	var n int
	s.app.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM agents`).Scan(&n)
	return n
}

// waUser is the instance's single user, as the WebAuthn library sees it.
type waUser struct {
	id          []byte
	name        string
	displayName string
	credentials []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return u.id }
func (u *waUser) WebAuthnName() string                       { return u.name }
func (u *waUser) WebAuthnDisplayName() string                { return u.displayName }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *Server) waUser(ctx context.Context) (*waUser, error) {
	id := s.app.Setting(ctx, "webauthn_user")
	if id == "" {
		id = randomToken(32)
		if err := s.app.SetSetting(ctx, "webauthn_user", id); err != nil {
			return nil, err
		}
	}
	u := &waUser{id: []byte(id), name: s.cfg.Domain, displayName: s.app.Profile(ctx).Name}
	rows, err := s.app.DB().QueryContext(ctx, `SELECT credential FROM passkeys`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var c webauthn.Credential
		if json.Unmarshal([]byte(raw), &c) == nil {
			u.credentials = append(u.credentials, c)
		}
	}
	return u, rows.Err()
}

type ceremony struct {
	data    webauthn.SessionData
	expires time.Time
}

func (s *Server) saveCeremony(data *webauthn.SessionData) string {
	now := time.Now()
	s.ceremonies.Range(func(k, v any) bool {
		if now.After(v.(*ceremony).expires) {
			s.ceremonies.Delete(k)
		}
		return true
	})
	id := randomToken(18)
	s.ceremonies.Store(id, &ceremony{data: *data, expires: now.Add(ceremonyLifetime)})
	return id
}

func (s *Server) takeCeremony(id string) (webauthn.SessionData, bool) {
	v, ok := s.ceremonies.LoadAndDelete(id)
	if !ok || time.Now().After(v.(*ceremony).expires) {
		return webauthn.SessionData{}, false
	}
	return v.(*ceremony).data, true
}

// mayRegister allows adding a passkey to the owner, or to whoever holds the
// setup link.
func (s *Server) mayRegister(r *http.Request) bool {
	return s.isOwner(r) || s.validSetupToken(r.Context(), r.URL.Query().Get("token"))
}

func (s *Server) handleRegisterBegin(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "auth", 30) {
		return
	}
	if !s.mayRegister(r) {
		writeError(w, http.StatusForbidden, "this setup link is not valid; run `atoll setup-link` on the server for a new one")
		return
	}
	user, err := s.waUser(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	exclusions := make([]protocol.CredentialDescriptor, len(user.credentials))
	for i, c := range user.credentials {
		exclusions[i] = c.Descriptor()
	}
	options, data, err := s.wa.BeginRegistration(user,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclusions))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": options, "ceremony": s.saveCeremony(data)})
}

func (s *Server) handleRegisterFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.limit(w, r, "auth", 30) {
		return
	}
	viaSetup := !s.isOwner(r)
	if !s.mayRegister(r) {
		writeError(w, http.StatusForbidden, "this setup link is not valid")
		return
	}
	data, ok := s.takeCeremony(r.URL.Query().Get("ceremony"))
	if !ok {
		writeError(w, http.StatusBadRequest, "the registration took too long; try again")
		return
	}
	user, err := s.waUser(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	credential, err := s.wa.FinishRegistration(user, data, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the passkey could not be verified")
		return
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	label := strings.TrimSpace(r.URL.Query().Get("label"))
	if label == "" {
		label = "Passkey"
	}
	_, err = s.app.DB().ExecContext(ctx, `INSERT INTO passkeys (id, name, credential, created_at) VALUES (?, ?, ?, ?)`,
		base64.RawURLEncoding.EncodeToString(credential.ID), clipString(label, 100), string(encoded), s.app.Now().UnixMilli())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if viaSetup {
		// The link is spent, and with it every earlier session: whoever uses
		// a setup link is taking the instance over.
		s.app.SetSetting(ctx, "setup_token", "")
		s.app.DB().ExecContext(ctx, `DELETE FROM sessions`)
		if name := strings.TrimSpace(r.URL.Query().Get("name")); name != "" {
			if _, err := s.app.UpdateProfile(ctx, app.ProfileUpdate{Name: &name}); err != nil {
				s.log.Warn("setting the name during setup", "error", err)
			}
		}
		if tag := r.URL.Query().Get("language"); tag != "" {
			if err := s.app.SetLanguage(ctx, tag); err != nil {
				s.log.Warn("setting the language during setup", "error", err)
			}
		}
		if err := s.startSession(w, r); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLoginBegin(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "auth", 30) {
		return
	}
	options, data, err := s.wa.BeginDiscoverableLogin()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": options, "ceremony": s.saveCeremony(data)})
}

func (s *Server) handleLoginFinish(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.limit(w, r, "auth", 30) {
		return
	}
	data, ok := s.takeCeremony(r.URL.Query().Get("ceremony"))
	if !ok {
		writeError(w, http.StatusBadRequest, "signing in took too long; try again")
		return
	}
	user, err := s.waUser(ctx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	credential, err := s.wa.FinishDiscoverableLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		if subtle.ConstantTimeCompare(userHandle, user.id) != 1 {
			return nil, errors.New("unknown user")
		}
		return user, nil
	}, data, r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "this passkey does not belong to this instance")
		return
	}
	// Keep the stored credential current: its signature counter is how a
	// cloned authenticator is detected.
	if encoded, err := json.Marshal(credential); err == nil {
		s.app.DB().ExecContext(ctx, `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?`,
			string(encoded), s.app.Now().UnixMilli(), base64.RawURLEncoding.EncodeToString(credential.ID))
	}
	if err := s.startSession(w, r); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Credentials the owner manages ---

type credentialInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	LastUsed  string `json:"last_used,omitempty"`
}

func (s *Server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	passkeys := []credentialInfo{}
	rows, err := s.app.DB().QueryContext(ctx, `SELECT id, name, created_at, last_used_at FROM passkeys ORDER BY created_at`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for rows.Next() {
		var c credentialInfo
		var created, used int64
		rows.Scan(&c.ID, &c.Name, &created, &used)
		c.CreatedAt, c.LastUsed = wire.FormatTime(created), wire.FormatTime(used)
		passkeys = append(passkeys, c)
	}
	rows.Close()

	agents := []agentInfo{}
	rows, err = s.app.DB().QueryContext(ctx, `SELECT id, name, client_id, created_at, last_used_at FROM agents ORDER BY created_at DESC`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for rows.Next() {
		var a agentInfo
		var client string
		var created, used int64
		rows.Scan(&a.ID, &a.Name, &client, &created, &used)
		a.CreatedAt, a.LastUsed = wire.FormatTime(created), wire.FormatTime(used)
		a.Via = "token"
		if client != "" {
			a.Via = "oauth"
		}
		agents = append(agents, a)
	}
	rows.Close()
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": passkeys, "agents": agents})
}

type agentInfo struct {
	credentialInfo
	// How it connected: "token", copied by the owner, or "oauth".
	Via string `json:"via"`
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request) {
	if s.passkeyCount(r.Context()) <= 1 {
		writeError(w, http.StatusBadRequest, "this is your only passkey; add another before removing it")
		return
	}
	s.app.DB().ExecContext(r.Context(), `DELETE FROM passkeys WHERE id = ?`, r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTokenCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in)
	out, err := s.NewAgentToken(r.Context(), in.Name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The token is shown once and never stored. It goes to the agent inside a
	// short text the owner copies, which says where and how to use it.
	writeJSON(w, http.StatusOK, out)
}

// addAgent records a newly connected agent. One the owner connects by hand,
// with no OAuth client, gets an access token that does not expire; the others
// get theirs from answerTokens.
func (s *Server) addAgent(ctx context.Context, name, clientID string) (id, token string, err error) {
	id = app.NewID(12)
	tx, err := s.app.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO agents (id, name, client_id, created_at) VALUES (?, ?, ?, ?)`,
		id, name, clientID, s.app.Now().UnixMilli()); err != nil {
		return "", "", err
	}
	if clientID == "" {
		token = "atoll_" + randomToken(30)
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_tokens (hash, agent_id, kind) VALUES (?, ?, 'access')`, hashToken(token), id); err != nil {
			return "", "", err
		}
	}
	return id, token, tx.Commit()
}

func (s *Server) handleAgentDelete(w http.ResponseWriter, r *http.Request) {
	// Its tokens go with it.
	res, err := s.app.DB().ExecContext(r.Context(), `DELETE FROM agents WHERE id = ?`, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// agentOf returns the id of the agent that a current access token belongs to,
// or "" for any other token.
func (s *Server) agentOf(ctx context.Context, token string) string {
	if token == "" {
		return ""
	}
	var agent string
	var expires int64
	err := s.app.DB().QueryRowContext(ctx, `SELECT agent_id, expires_at FROM agent_tokens WHERE hash = ? AND kind = 'access'`,
		hashToken(token)).Scan(&agent, &expires)
	now := s.app.Now()
	if err != nil || expires != 0 && expires <= now.UnixMilli() {
		return ""
	}
	s.app.DB().ExecContext(ctx, `UPDATE agents SET last_used_at = ? WHERE id = ? AND last_used_at < ?`,
		now.UnixMilli(), agent, now.Add(-time.Minute).UnixMilli())
	return agent
}

func clipString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
