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

// An OAuth 2.1 authorization server, following the MCP authorization spec,
// for MCP clients that take only a URL: the apps of Claude, ChatGPT, Gemini
// and Grok. The instance is both the resource and its own authorization
// server. There is one user and one permission, acting as the owner, so there
// are no scopes. Clients identify themselves with a client ID metadata
// document (the spec's preference) or register dynamically (deprecated in the
// spec, but what some clients still do).

const (
	// Tokens are looked up on every request, so disconnecting an agent ends
	// them at once; a short life would guard only against an access token
	// leaking without its refresh token, which is kept in the same place.
	accessTokenLifetime  = 30 * 24 * time.Hour
	refreshTokenLifetime = 180 * 24 * time.Hour
	authCodeLifetime     = 5 * time.Minute
	// A client metadata document is read again after this long.
	clientMetadataMaxAge = time.Hour
	// Dynamically registered clients that never connect are forgotten.
	unusedClientLifetime = 24 * time.Hour
)

func (s *Server) mcpURL() string { return s.cfg.BaseURL() + "/mcp" }

func (s *Server) resourceMetadataURL() string {
	return s.cfg.BaseURL() + "/.well-known/oauth-protected-resource/mcp"
}

func (s *Server) handleResourceMetadata(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		// Claude requires this to be the MCP endpoint exactly.
		"resource":                 s.mcpURL(),
		"authorization_servers":    []string{s.cfg.BaseURL()},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "Atoll (" + s.cfg.Domain + ")",
	})
}

func (s *Server) handleAuthServerMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.cfg.BaseURL()
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                           base,
		"authorization_endpoint":           base + "/oauth/authorize",
		"token_endpoint":                   base + "/oauth/token",
		"registration_endpoint":            base + "/oauth/register",
		"response_types_supported":         []string{"code"},
		"grant_types_supported":            []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"},
		// Claude uses a metadata document only when "none" is listed here.
		"token_endpoint_auth_methods_supported":         []string{"none", "client_secret_post", "client_secret_basic"},
		"client_id_metadata_document_supported":         true,
		"authorization_response_iss_parameter_supported": true,
	})
}

type oauthClient struct {
	ID           string   `json:"client_id"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// metadataDocument reports whether a client id is the URL of a client
// metadata document.
func metadataDocument(id string) bool {
	u, err := url.Parse(id)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.Path != "" && u.Path != "/" && u.User == nil && !strings.Contains(id, "#")
}

// validRedirect checks a redirect URI a client gives: https anywhere, plain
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
	case "javascript", "data", "file", "vbscript", "blob":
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
			reg.Path == req.Path && reg.RawQuery == req.RawQuery {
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
	var in struct {
		oauthClient
		AuthMethod string `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		registrationError(w, "invalid_client_metadata", "the body is not valid JSON")
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		registrationError(w, "invalid_redirect_uri", "give between 1 and 10 redirect URIs")
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirect(u) {
			registrationError(w, "invalid_redirect_uri", "redirect URIs must be https, or http to this machine")
			return
		}
	}
	ctx := r.Context()
	now := s.app.Now()
	db := s.app.DB()
	db.ExecContext(ctx, `DELETE FROM oauth_clients WHERE created_at < ? AND id NOT IN (SELECT client_id FROM agents)`,
		now.Add(-unusedClientLifetime).UnixMilli())

	out := map[string]any{
		"client_id":           "client_" + app.NewID(20),
		"client_id_issued_at": now.Unix(),
		"redirect_uris":       in.RedirectURIs,
		"grant_types":         []string{"authorization_code", "refresh_token"},
		"response_types":      []string{"code"},
	}
	// A client is public unless it asks for a secret. RFC 7591 makes
	// client_secret_basic the default when none is named, but a client is to
	// follow what the answer says, and the clients Atoll is for are public.
	secretHash := ""
	switch in.AuthMethod {
	case "client_secret_post", "client_secret_basic":
		secret := "atoll_s_" + randomToken(30)
		secretHash = hashToken(secret)
		out["client_secret"] = secret
		out["client_secret_expires_at"] = 0
		out["token_endpoint_auth_method"] = in.AuthMethod
	default:
		out["token_endpoint_auth_method"] = "none"
	}
	name := clipString(strings.TrimSpace(in.Name), 100)
	if name != "" {
		out["client_name"] = name
	}
	uris, _ := json.Marshal(in.RedirectURIs)
	_, err := db.ExecContext(ctx,
		`INSERT INTO oauth_clients (id, name, redirect_uris, secret_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		out["client_id"], name, string(uris), secretHash, now.UnixMilli())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func registrationError(w http.ResponseWriter, code, description string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}

// client looks up a client: one registered here, or one described by its
// metadata document, which is read again once the copy kept is old.
func (s *Server) client(ctx context.Context, id string) (*oauthClient, error) {
	c := &oauthClient{ID: id}
	var uris string
	var read int64
	err := s.app.DB().QueryRowContext(ctx, `SELECT name, redirect_uris, created_at FROM oauth_clients WHERE id = ?`, id).Scan(&c.Name, &uris, &read)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	isDocument := metadataDocument(id)
	if err == nil && (!isDocument || s.app.Now().Sub(time.UnixMilli(read)) < clientMetadataMaxAge) {
		json.Unmarshal([]byte(uris), &c.RedirectURIs)
		return c, nil
	}
	if !isDocument {
		return nil, errors.New("this app is not known here; start again from the app")
	}

	var meta oauthClient
	if err := s.app.FetchJSON(ctx, id, &meta); err != nil {
		s.log.Info("reading a client metadata document", "url", id, "error", err)
		return nil, errors.New("could not read the app's description at " + id)
	}
	if meta.ID != id || len(meta.RedirectURIs) == 0 || len(meta.RedirectURIs) > 10 {
		return nil, errors.New("the app's description at " + id + " is not valid")
	}
	for _, r := range meta.RedirectURIs {
		if !validRedirect(r) {
			return nil, errors.New("the app's description at " + id + " is not valid")
		}
	}
	meta.Name = clipString(strings.TrimSpace(meta.Name), 100)
	encoded, _ := json.Marshal(meta.RedirectURIs)
	_, err = s.app.DB().ExecContext(ctx, `
		INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, redirect_uris = excluded.redirect_uris, created_at = excluded.created_at`,
		id, meta.Name, string(encoded), s.app.Now().UnixMilli())
	return &meta, err
}

// clientName is what the owner sees an application called: the name it
// gives, or else the host its metadata document is on.
func clientName(c *oauthClient) string {
	if c.Name != "" {
		return c.Name
	}
	if u, err := url.Parse(c.ID); err == nil && metadataDocument(c.ID) {
		return u.Hostname()
	}
	return "An app"
}

// validResource checks the resource an authorization is asked for (RFC 8707).
// Clients must name the MCP endpoint; the instance itself is taken too, since
// all tokens are for this instance. Older clients leave it out.
func (s *Server) validResource(resource string) bool {
	switch strings.TrimSuffix(resource, "/") {
	case "", s.mcpURL(), s.cfg.BaseURL():
		return true
	}
	return false
}

// authRequest is an authorization request as the client sent it to
// /oauth/authorize, checked. The consent page passes on its query unchanged.
type authRequest struct {
	client      *oauthClient
	redirectURI string
	state       string
	challenge   string
}

// parseAuthRequest checks an authorization request. Until the redirect URI
// is known to be the client's, nothing may be sent back to it, so every
// problem is shown to the owner instead.
func (s *Server) parseAuthRequest(ctx context.Context, query string) (*authRequest, error) {
	q, err := url.ParseQuery(strings.TrimPrefix(query, "?"))
	if err != nil {
		return nil, errors.New("the request is malformed")
	}
	c, err := s.client(ctx, q.Get("client_id"))
	if err != nil {
		return nil, err
	}
	req := &authRequest{client: c, redirectURI: q.Get("redirect_uri"), state: q.Get("state"), challenge: q.Get("code_challenge")}
	if len(c.RedirectURIs) == 1 && req.redirectURI == "" {
		req.redirectURI = c.RedirectURIs[0]
	}
	switch {
	case !redirectAllowed(c.RedirectURIs, req.redirectURI):
		return nil, errors.New("this app is not registered to return to " + req.redirectURI)
	case q.Get("response_type") != "code":
		return nil, errors.New("the app asked for something other than an authorization code")
	case req.challenge == "" || q.Get("code_challenge_method") != "S256":
		return nil, errors.New("the app did not use PKCE with S256")
	case !s.validResource(q.Get("resource")):
		return nil, errors.New("the app asked for access to " + q.Get("resource") + ", not to this instance")
	}
	return req, nil
}

// handleOAuthRequest tells the consent page who is asking.
func (s *Server) handleOAuthRequest(w http.ResponseWriter, r *http.Request) {
	req, err := s.parseAuthRequest(r.Context(), r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, describeRequest(req))
}

// describeRequest says who is asking and where the browser goes back to.
func describeRequest(req *authRequest) map[string]any {
	back, _ := url.Parse(req.redirectURI)
	out := map[string]any{"name": clientName(req.client), "redirect": back.Host}
	if back.Scheme != "https" {
		// An application on the owner's own computer, or one with a scheme of its own.
		out["redirect"] = back.Scheme + "://" + back.Host
		out["local"] = true
	}
	if metadataDocument(req.client.ID) {
		u, _ := url.Parse(req.client.ID)
		out["described_at"] = u.Host
	}
	return out
}

// handleOAuthAuthorize is called by the consent page once the owner decides.
// It returns the address to send the browser back to.
func (s *Server) handleOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query   string `json:"query"`
		Approve bool   `json:"approve"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request")
		return
	}
	ctx := r.Context()
	req, err := s.parseAuthRequest(ctx, in.Query)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	redirect, err := s.decide(ctx, req, in.Approve)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"redirect": redirect})
}

// decide answers an authorization request, with a code if it is approved,
// and returns the address to send the browser back to.
func (s *Server) decide(ctx context.Context, req *authRequest, approve bool) (string, error) {
	params := url.Values{"iss": {s.cfg.BaseURL()}}
	if req.state != "" {
		params.Set("state", req.state)
	}
	if approve {
		code := randomToken(32)
		now := s.app.Now()
		s.app.DB().ExecContext(ctx, `DELETE FROM oauth_codes WHERE expires_at < ?`, now.UnixMilli())
		_, err := s.app.DB().ExecContext(ctx,
			`INSERT INTO oauth_codes (hash, client_id, redirect_uri, challenge, expires_at) VALUES (?, ?, ?, ?, ?)`,
			hashToken(code), req.client.ID, req.redirectURI, req.challenge, now.Add(authCodeLifetime).UnixMilli())
		if err != nil {
			return "", err
		}
		params.Set("code", code)
	} else {
		params.Set("error", "access_denied")
	}
	back, _ := url.Parse(req.redirectURI)
	q := back.Query()
	for k, v := range params {
		q[k] = v
	}
	back.RawQuery = q.Encode()
	return back.String(), nil
}

func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	if !s.limit(w, r, "oauth-token", 60) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the request is too large")
		return
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the body is not a form")
		return
	}
	ctx := r.Context()
	clientID, ok := s.authenticateClient(ctx, r, form)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="atoll"`)
		oauthError(w, http.StatusUnauthorized, "invalid_client", "the client could not be authenticated")
		return
	}
	if !s.validResource(form.Get("resource")) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "tokens are issued for "+s.mcpURL()+" only")
		return
	}
	db := s.app.DB()
	now := s.app.Now()

	switch form.Get("grant_type") {
	case "authorization_code":
		var codeClient, redirectURI, challenge string
		var expires int64
		// A code works once: it is removed as it is read.
		err := db.QueryRowContext(ctx, `DELETE FROM oauth_codes WHERE hash = ? RETURNING client_id, redirect_uri, challenge, expires_at`,
			hashToken(form.Get("code"))).Scan(&codeClient, &redirectURI, &challenge, &expires)
		verifier := sha256.Sum256([]byte(form.Get("code_verifier")))
		if err != nil || now.UnixMilli() > expires || clientID != codeClient || form.Get("redirect_uri") != redirectURI ||
			subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(verifier[:])), []byte(challenge)) != 1 {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the code is not valid")
			return
		}
		c, err := s.client(ctx, clientID)
		if err != nil {
			oauthError(w, http.StatusBadRequest, "invalid_client", err.Error())
			return
		}
		agent, _, err := s.addAgent(ctx, clientName(c), clientID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.answerTokens(w, r, agent, "", clientID)

	case "refresh_token":
		s.answerTokens(w, r, "", form.Get("refresh_token"), clientID)

	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "")
	}
}

// authenticateClient finds out which client is calling the token endpoint.
// A public client only names itself; one with a secret has to give it.
func (s *Server) authenticateClient(ctx context.Context, r *http.Request, form url.Values) (string, bool) {
	id, secret, basic := r.BasicAuth()
	if basic {
		// RFC 6749 form-encodes both before joining them.
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = form.Get("client_id"), form.Get("client_secret")
	}
	if id == "" {
		// A refresh token is enough to know the client by.
		return "", form.Get("grant_type") == "refresh_token"
	}
	var secretHash string
	err := s.app.DB().QueryRowContext(ctx, `SELECT secret_hash FROM oauth_clients WHERE id = ?`, id).Scan(&secretHash)
	if err != nil {
		return "", false
	}
	if secretHash != "" && subtle.ConstantTimeCompare([]byte(hashToken(secret)), []byte(secretHash)) != 1 {
		return "", false
	}
	return id, true
}

// answerTokens issues an agent a new access token and refresh token, which
// replace any it had. Given a refresh token instead of an agent, it uses that
// up first: refresh tokens rotate, as OAuth 2.1 requires for public clients.
// clientID is the client that called, if it named itself.
func (s *Server) answerTokens(w http.ResponseWriter, r *http.Request, agent, refreshToken, clientID string) {
	ctx := r.Context()
	now := s.app.Now()
	tx, err := s.app.DB().BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback()
	if refreshToken != "" {
		var expires int64
		var agentClient string
		// Removed as it is read, so two refreshes at once cannot both succeed.
		err := tx.QueryRowContext(ctx, `DELETE FROM agent_tokens WHERE hash = ? AND kind = 'refresh' RETURNING agent_id, expires_at`,
			hashToken(refreshToken)).Scan(&agent, &expires)
		if err == nil {
			err = tx.QueryRowContext(ctx, `SELECT client_id FROM agents WHERE id = ?`, agent).Scan(&agentClient)
		}
		if err != nil || now.UnixMilli() > expires || clientID != "" && clientID != agentClient {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token is not valid")
			return
		}
	}
	access, refresh := "atoll_"+randomToken(30), "atoll_r_"+randomToken(30)
	_, err = tx.ExecContext(ctx, `DELETE FROM agent_tokens WHERE agent_id = ?`, agent)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO agent_tokens (hash, agent_id, kind, expires_at) VALUES (?, ?, 'access', ?), (?, ?, 'refresh', ?)`,
			hashToken(access), agent, now.Add(accessTokenLifetime).UnixMilli(),
			hashToken(refresh), agent, now.Add(refreshTokenLifetime).UnixMilli())
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTokenLifetime.Seconds()),
		"refresh_token": refresh,
	})
}

func oauthError(w http.ResponseWriter, status int, code, description string) {
	body := map[string]string{"error": code}
	if description != "" {
		body["error_description"] = description
	}
	writeJSON(w, status, body)
}
