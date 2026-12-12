package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/app"
)

// A minimal OAuth 2.1 authorization server, so MCP clients that cannot be
// handed a token (Claude's connectors, for one) can get one by sending the
// owner through a consent page. There is one user and one permission: acting
// as the owner.

const (
	accessTokenLifetime  = 24 * time.Hour
	refreshTokenLifetime = 180 * 24 * time.Hour
	authCodeLifetime     = 5 * time.Minute
)

func (s *Server) handleCORSPreflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
	h.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResourceMetadata(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 s.cfg.BaseURL() + "/mcp",
		"authorization_servers":    []string{s.cfg.BaseURL()},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Atoll (" + s.cfg.Domain + ")",
	})
}

func (s *Server) handleAuthServerMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.cfg.BaseURL()
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"client_id_metadata_document_supported": true,
	})
}

type oauthClient struct {
	ID           string   `json:"client_id"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// validRedirect checks a redirect URI at registration: https anywhere, plain
// http only to the local machine, and app-specific schemes.
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u.Hostname())
	case "javascript", "data", "file", "vbscript":
		return false
	}
	return true
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// redirectAllowed matches a requested redirect URI against the registered
// ones. Native clients listen on a port chosen at run time, so for loopback
// addresses the port is ignored, as RFC 8252 says.
func redirectAllowed(registered []string, requested string) bool {
	req, err := url.Parse(requested)
	if err != nil {
		return false
	}
	for _, r := range registered {
		if r == requested {
			return true
		}
		reg, err := url.Parse(r)
		if err != nil {
			continue
		}
		if reg.Scheme == "http" && req.Scheme == "http" && isLoopback(reg.Hostname()) && isLoopback(req.Hostname()) &&
			reg.Path == req.Path {
			return true
		}
	}
	return false
}

func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if !s.limit(w, r, "oauth-register", 20) {
		return
	}
	var in oauthClient
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_redirect_uri"})
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirect(u) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_redirect_uri"})
			return
		}
	}
	in.ID = "client_" + app.NewID(20)
	in.Name = clipString(strings.TrimSpace(in.Name), 100)
	uris, _ := json.Marshal(in.RedirectURIs)
	_, err := s.app.DB().ExecContext(r.Context(),
		`INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)`,
		in.ID, in.Name, string(uris), s.app.Now().UnixMilli())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  in.ID,
		"client_name":                in.Name,
		"redirect_uris":              in.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// client looks up a registered client. A client id that is an https URL is
// a client metadata document: the client describes itself at that address.
func (s *Server) client(ctx context.Context, id string) (*oauthClient, error) {
	c := &oauthClient{ID: id}
	var uris string
	err := s.app.DB().QueryRowContext(ctx, `SELECT name, redirect_uris FROM oauth_clients WHERE id = ?`, id).Scan(&c.Name, &uris)
	if err == nil {
		json.Unmarshal([]byte(uris), &c.RedirectURIs)
		return c, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	u, perr := url.Parse(id)
	if perr != nil || u.Scheme != "https" || u.Path == "" || u.Path == "/" {
		return nil, errors.New("unknown client")
	}
	doc, err := s.app.FetchDocument(ctx, id)
	if err != nil {
		return nil, errors.New("could not read the client's metadata document")
	}
	var meta oauthClient
	if json.Unmarshal(doc, &meta) != nil || meta.ID != id || len(meta.RedirectURIs) == 0 {
		return nil, errors.New("the client's metadata document is not valid")
	}
	for _, r := range meta.RedirectURIs {
		if !validRedirect(r) {
			return nil, errors.New("the client's metadata document is not valid")
		}
	}
	meta.Name = clipString(strings.TrimSpace(meta.Name), 100)
	encoded, _ := json.Marshal(meta.RedirectURIs)
	_, err = s.app.DB().ExecContext(ctx, `
		INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, redirect_uris = excluded.redirect_uris`,
		id, meta.Name, string(encoded), s.app.Now().UnixMilli())
	return &meta, err
}

func (s *Server) handleOAuthClient(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	c, err := s.client(r.Context(), q.Get("client_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !redirectAllowed(c.RedirectURIs, q.Get("redirect_uri")) {
		writeError(w, http.StatusBadRequest, "this application is not registered to return to that address")
		return
	}
	name := c.Name
	if name == "" {
		name = "An application"
	}
	host := ""
	if u, err := url.Parse(q.Get("redirect_uri")); err == nil {
		host = u.Host
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "redirect_host": host})
}

// handleOAuthAuthorize is called by the consent page once the owner decides.
// It returns the address to send the browser back to.
func (s *Server) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID            string `json:"client_id"`
		RedirectURI         string `json:"redirect_uri"`
		State               string `json:"state"`
		CodeChallenge       string `json:"code_challenge"`
		CodeChallengeMethod string `json:"code_challenge_method"`
		ResponseType        string `json:"response_type"`
		Approve             bool   `json:"approve"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request")
		return
	}
	c, err := s.client(r.Context(), in.ClientID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Until the redirect address is known to be the client's, errors must not
	// be sent to it.
	if !redirectAllowed(c.RedirectURIs, in.RedirectURI) {
		writeError(w, http.StatusBadRequest, "this application is not registered to return to that address")
		return
	}
	back, _ := url.Parse(in.RedirectURI)
	answer := func(params url.Values) {
		if in.State != "" {
			params.Set("state", in.State)
		}
		q := back.Query()
		for k, v := range params {
			q[k] = v
		}
		back.RawQuery = q.Encode()
		writeJSON(w, http.StatusOK, map[string]string{"redirect": back.String()})
	}
	switch {
	case !in.Approve:
		answer(url.Values{"error": {"access_denied"}})
		return
	case in.ResponseType != "code":
		answer(url.Values{"error": {"unsupported_response_type"}})
		return
	case in.CodeChallenge == "" || in.CodeChallengeMethod != "S256":
		answer(url.Values{"error": {"invalid_request"}, "error_description": {"PKCE with S256 is required"}})
		return
	}
	code := randomToken(32)
	_, err = s.app.DB().ExecContext(r.Context(),
		`INSERT INTO oauth_codes (hash, client_id, redirect_uri, challenge, expires_at) VALUES (?, ?, ?, ?, ?)`,
		hashToken(code), c.ID, in.RedirectURI, in.CodeChallenge, s.app.Now().Add(authCodeLifetime).UnixMilli())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	answer(url.Values{"code": {code}, "iss": {s.cfg.BaseURL()}})
}

func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	if !s.limit(w, r, "oauth-token", 60) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		oauthError(w, "invalid_request", "request too large")
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		oauthError(w, "invalid_request", "malformed form")
		return
	}
	ctx := r.Context()
	db := s.app.DB()
	now := s.app.Now()

	switch form.Get("grant_type") {
	case "authorization_code":
		var clientID, redirectURI, challenge string
		var expires int64
		hash := hashToken(form.Get("code"))
		// A code works once: it is removed as it is read.
		err := db.QueryRowContext(ctx, `DELETE FROM oauth_codes WHERE hash = ? RETURNING client_id, redirect_uri, challenge, expires_at`, hash).
			Scan(&clientID, &redirectURI, &challenge, &expires)
		if err != nil || now.UnixMilli() > expires {
			oauthError(w, "invalid_grant", "the code is not valid")
			return
		}
		verifier := sha256.Sum256([]byte(form.Get("code_verifier")))
		if form.Get("client_id") != clientID || form.Get("redirect_uri") != redirectURI ||
			subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(verifier[:])), []byte(challenge)) != 1 {
			oauthError(w, "invalid_grant", "the code is not valid")
			return
		}
		s.issueTokens(w, r, clientID)

	case "refresh_token":
		var clientID, grant string
		var expires int64
		err := db.QueryRowContext(ctx, `SELECT client_id, grant_id, expires_at FROM tokens WHERE hash = ? AND kind = 'refresh'`,
			hashToken(form.Get("refresh_token"))).Scan(&clientID, &grant, &expires)
		if err != nil || now.UnixMilli() > expires || (form.Get("client_id") != "" && form.Get("client_id") != clientID) {
			oauthError(w, "invalid_grant", "the refresh token is not valid")
			return
		}
		// Refresh tokens rotate: the old pair is gone once a new one is issued.
		if _, err := db.ExecContext(ctx, `DELETE FROM tokens WHERE grant_id = ?`, grant); err != nil {
			s.fail(w, r, err)
			return
		}
		s.issueTokens(w, r, clientID)

	default:
		oauthError(w, "unsupported_grant_type", "")
	}
}

func (s *Server) issueTokens(w http.ResponseWriter, r *http.Request, clientID string) {
	access, refresh, grant := "atoll_"+randomToken(30), "atoll_r_"+randomToken(30), app.NewID(16)
	now := s.app.Now()
	for _, t := range []struct {
		kind, token string
		life        time.Duration
	}{{"access", access, accessTokenLifetime}, {"refresh", refresh, refreshTokenLifetime}} {
		_, err := s.app.DB().ExecContext(r.Context(), `
			INSERT INTO tokens (id, hash, kind, client_id, grant_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			app.NewID(12), hashToken(t.token), t.kind, clientID, grant, now.UnixMilli(), now.Add(t.life).UnixMilli())
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTokenLifetime.Seconds()),
		"refresh_token": refresh,
	})
}

func oauthError(w http.ResponseWriter, code, description string) {
	body := map[string]string{"error": code}
	if description != "" {
		body["error_description"] = description
	}
	writeJSON(w, http.StatusBadRequest, body)
}
