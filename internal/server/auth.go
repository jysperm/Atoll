package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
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

// cookieName differs per port in dev mode, where several instances share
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
		`INSERT INTO sessions (hash, label, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hashToken(token), clipString(r.UserAgent(), 200), now.UnixMilli(), now.Add(sessionLifetime).UnixMilli())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    token,
		Path:     "/",
		Expires:  now.Add(sessionLifetime),
		HttpOnly: true,
		Secure:   !s.cfg.Dev,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// isOwner reports whether a request comes from the owner: a browser holding
// a session, or a client holding a token.
func (s *Server) isOwner(r *http.Request) bool {
	if c, err := r.Cookie(s.cookieName()); err == nil && c.Value != "" {
		var expires int64
		err := s.app.DB().QueryRowContext(r.Context(), `SELECT expires_at FROM sessions WHERE hash = ?`, hashToken(c.Value)).Scan(&expires)
		if err == nil && expires > s.app.Now().UnixMilli() {
			return true
		}
	}
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		_, err := s.verifyToken(r.Context(), token)
		return err == nil
	}
	return false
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
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: !s.cfg.Dev, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{
		"owner":    s.isOwner(r),
		"setup":    s.passkeyCount(ctx) == 0,
		"dev":      s.cfg.Dev,
		"domain":   s.cfg.Domain,
		"base_url": s.cfg.BaseURL(),
		"profile":  s.app.Profile(ctx),
	}
	if out["owner"].(bool) {
		out["unread"] = s.app.UnreadNotifications(ctx)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// handleDevLogin signs in without a passkey. It exists only in dev mode,
// where automated tests have no authenticator.
func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Dev {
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
	Kind      string `json:"kind,omitempty"`
	CreatedAt string `json:"created_at"`
	LastUsed  string `json:"last_used,omitempty"`
}

func (s *Server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	passkeys, tokens := []credentialInfo{}, []credentialInfo{}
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

	// An OAuth client holds an access and a refresh token; show it once.
	rows, err = s.app.DB().QueryContext(ctx, `
		SELECT t.id, t.kind, CASE WHEN t.kind = 'personal' THEN t.name ELSE COALESCE(c.name, t.client_id) END,
			t.created_at, t.last_used_at
		FROM tokens t LEFT JOIN oauth_clients c ON c.id = t.client_id
		WHERE t.kind IN ('personal', 'refresh') ORDER BY t.created_at DESC`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for rows.Next() {
		var c credentialInfo
		var created, used int64
		rows.Scan(&c.ID, &c.Kind, &c.Name, &created, &used)
		c.CreatedAt, c.LastUsed = wire.FormatTime(created), wire.FormatTime(used)
		tokens = append(tokens, c)
	}
	rows.Close()
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": passkeys, "tokens": tokens, "mcp_url": s.cfg.BaseURL() + "/mcp"})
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
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Access token"
	}
	token := "atoll_" + randomToken(30)
	_, err := s.app.DB().ExecContext(r.Context(),
		`INSERT INTO tokens (id, hash, kind, name, created_at) VALUES (?, ?, 'personal', ?, ?)`,
		app.NewID(12), hashToken(token), clipString(name, 100), s.app.Now().UnixMilli())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// The token is shown once and never stored.
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "name": name})
}

func (s *Server) handleTokenDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var grant string
	err := s.app.DB().QueryRowContext(ctx, `SELECT grant_id FROM tokens WHERE id = ?`, r.PathValue("id")).Scan(&grant)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if grant != "" {
		s.app.DB().ExecContext(ctx, `DELETE FROM tokens WHERE grant_id = ?`, grant)
	}
	s.app.DB().ExecContext(ctx, `DELETE FROM tokens WHERE id = ?`, r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type tokenInfo struct {
	id      string
	kind    string
	expires time.Time
}

func (s *Server) verifyToken(ctx context.Context, token string) (*tokenInfo, error) {
	if token == "" {
		return nil, errors.New("no token")
	}
	info := &tokenInfo{}
	var expires int64
	err := s.app.DB().QueryRowContext(ctx,
		`SELECT id, kind, expires_at FROM tokens WHERE hash = ? AND kind IN ('personal', 'access')`, hashToken(token)).
		Scan(&info.id, &info.kind, &expires)
	if err != nil {
		return nil, errors.New("unknown token")
	}
	now := s.app.Now()
	if expires > 0 {
		info.expires = time.UnixMilli(expires)
		if now.After(info.expires) {
			return nil, errors.New("token expired")
		}
	}
	s.app.DB().ExecContext(ctx, `UPDATE tokens SET last_used_at = ? WHERE id = ? AND last_used_at < ?`,
		now.UnixMilli(), info.id, now.Add(-time.Minute).UnixMilli())
	return info, nil
}

func clipString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
