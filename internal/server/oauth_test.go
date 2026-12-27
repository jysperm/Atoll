package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// ownerBrowser gives a test the headers of the owner's signed-in browser.
func (in *instance) ownerBrowser(t *testing.T) http.Header {
	t.Helper()
	cookie := randomToken(32)
	_, err := in.app.DB().Exec(`INSERT INTO sessions (hash, created_at, expires_at) VALUES (?, 0, ?)`,
		hashToken(cookie), in.app.Now().Add(sessionLifetime).UnixMilli())
	check(t, err)
	return http.Header{"Cookie": {in.srv.cookieName() + "=" + cookie}, "Content-Type": {"application/json"}}
}

// decide plays the owner on the consent page for an authorization URL, and
// returns where the browser is sent back to.
func decide(t *testing.T, in *instance, browser http.Header, authURL string, approve bool) *url.URL {
	t.Helper()
	u, err := url.Parse(authURL)
	check(t, err)
	if u.Host != in.domain || u.Path != "/oauth/authorize" {
		t.Fatalf("authorization URL %s", authURL)
	}
	res, body := in.call(t, "GET", "/api/oauth/request?"+u.RawQuery, browser, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the consent page could not show the request: %d %s", res.StatusCode, body)
	}
	in2, _ := json.Marshal(map[string]any{"query": u.RawQuery, "approve": approve})
	res, body = in.call(t, "POST", "/api/oauth/authorize", browser, string(in2))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("authorize answered %d: %s", res.StatusCode, body)
	}
	var out struct{ Redirect string }
	check(t, json.Unmarshal([]byte(body), &out))
	back, err := url.Parse(out.Redirect)
	check(t, err)
	return back
}

// connectWithOAuth connects to an instance as an MCP client that is given
// only its URL, with the owner approving in their browser.
func connectWithOAuth(t *testing.T, w *world, in *instance, config *auth.AuthorizationCodeHandlerConfig) *mcp.ClientSession {
	t.Helper()
	browser := in.ownerBrowser(t)
	config.Client = &http.Client{Transport: w}
	config.AuthorizationCodeFetcher = func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		back := decide(t, in, browser, args.URL, true)
		q := back.Query()
		return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	}
	handler, err := auth.NewAuthorizationCodeHandler(config)
	check(t, err)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:     "https://" + in.domain + "/mcp",
		HTTPClient:   &http.Client{Transport: w},
		OAuthHandler: handler,
	}, nil)
	check(t, err)
	t.Cleanup(func() { session.Close() })
	return session
}

func agentsOf(t *testing.T, in *instance) []agentInfo {
	t.Helper()
	res, body := in.call(t, "GET", "/api/auth/credentials", in.ownerBrowser(t), "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("credentials answered %d", res.StatusCode)
	}
	var out struct{ Agents []agentInfo }
	check(t, json.Unmarshal([]byte(body), &out))
	return out.Agents
}

func TestOAuthWithDynamicRegistration(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	session := connectWithOAuth(t, w, alice, &auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName:              "Grok",
			RedirectURIs:            []string{"https://client.test/callback"},
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
		}},
	})
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_create", Arguments: map[string]any{"content": "posted through OAuth"}})
	check(t, err)
	if result.IsError {
		t.Fatalf("post_create failed: %+v", result.Content)
	}
	agents := agentsOf(t, alice)
	if len(agents) != 1 || agents[0].Name != "Grok" || agents[0].Via != "oauth" || agents[0].LastUsed == "" {
		t.Errorf("agents after connecting: %+v", agents)
	}
}

func TestOAuthWithMetadataDocument(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	const clientID = "https://client.test/oauth/client.json"
	w.hosts["client.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, http.StatusOK, map[string]any{
			"client_id":                  clientID,
			"client_name":                "Claude",
			"redirect_uris":              []string{"https://client.test/api/mcp/auth_callback"},
			"token_endpoint_auth_method": "none",
		})
	})
	session := connectWithOAuth(t, w, alice, &auth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &auth.ClientIDMetadataDocumentConfig{URL: clientID},
		RedirectURL:                    "https://client.test/api/mcp/auth_callback",
	})
	_, err := session.ListTools(ctx, nil)
	check(t, err)
	agents := agentsOf(t, alice)
	if len(agents) != 1 || agents[0].Name != "Claude" || agents[0].Via != "oauth" {
		t.Errorf("agents after connecting: %+v", agents)
	}

	// The consent page says where the description came from.
	res, body := alice.call(t, "GET", "/api/oauth/request?"+url.Values{
		"client_id": {clientID}, "redirect_uri": {"https://client.test/api/mcp/auth_callback"}, "response_type": {"code"},
		"code_challenge": {"x"}, "code_challenge_method": {"S256"},
	}.Encode(), alice.ownerBrowser(t), "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"described_at":"client.test"`) {
		t.Errorf("request answered %d: %s", res.StatusCode, body)
	}
}

// oauthClientFlow is a client written by hand, to try what the SDK's would not do.
type oauthClientFlow struct {
	t        *testing.T
	w        *world
	in       *instance
	browser  http.Header
	clientID string
	secret   string
	verifier string
}

const testRedirect = "https://client.test/callback"

func newOAuthClient(t *testing.T, w *world, in *instance, authMethod string) *oauthClientFlow {
	t.Helper()
	res := w.fetch("POST", "https://"+in.domain+"/oauth/register", "application/json",
		`{"client_name":"Test","redirect_uris":["`+testRedirect+`"],"token_endpoint_auth_method":"`+authMethod+`"}`)
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthMethod   string `json:"token_endpoint_auth_method"`
	}
	check(t, json.NewDecoder(res.Body).Decode(&out))
	if res.StatusCode != http.StatusCreated || out.ClientID == "" {
		t.Fatalf("register answered %d", res.StatusCode)
	}
	return &oauthClientFlow{t: t, w: w, in: in, browser: in.ownerBrowser(t), clientID: out.ClientID, secret: out.ClientSecret,
		verifier: strings.Repeat("v", 43)}
}

func (c *oauthClientFlow) authURL(extra url.Values) string {
	sum := sha256.Sum256([]byte(c.verifier))
	q := url.Values{
		"client_id": {c.clientID}, "redirect_uri": {testRedirect}, "response_type": {"code"}, "state": {"st"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		"resource": {"https://" + c.in.domain + "/mcp"},
	}
	for k, v := range extra {
		q[k] = v
	}
	return "https://" + c.in.domain + "/oauth/authorize?" + q.Encode()
}

func (c *oauthClientFlow) code() string {
	back := decide(c.t, c.in, c.browser, c.authURL(nil), true)
	if back.Host != "client.test" || back.Query().Get("state") != "st" || back.Query().Get("iss") != "https://"+c.in.domain {
		c.t.Fatalf("sent back to %s", back)
	}
	return back.Query().Get("code")
}

// token posts to the token endpoint and returns the status and the answer.
func (c *oauthClientFlow) token(form url.Values) (int, map[string]any) {
	c.t.Helper()
	if form.Get("client_id") == "" && c.secret == "" {
		form.Set("client_id", c.clientID)
	}
	req, err := http.NewRequest("POST", "https://"+c.in.domain+"/oauth/token", strings.NewReader(form.Encode()))
	check(c.t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c.secret != "" {
		req.SetBasicAuth(url.QueryEscape(c.clientID), url.QueryEscape(c.secret))
	}
	res, err := c.w.RoundTrip(req)
	check(c.t, err)
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (c *oauthClientFlow) exchange(code string) (int, map[string]any) {
	return c.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testRedirect},
		"code_verifier": {c.verifier}, "resource": {"https://" + c.in.domain + "/mcp"}})
}

func (c *oauthClientFlow) refresh(token string) (int, map[string]any) {
	return c.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
}

func mcpStatus(t *testing.T, in *instance, token string) *http.Response {
	t.Helper()
	res, _ := in.call(t, "POST", "/mcp", http.Header{"Authorization": {"Bearer " + token}, "Content-Type": {"application/json"},
		"Accept": {"application/json, text/event-stream"}},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	return res
}

func TestOAuthTokens(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")

	// Clients find their way from the MCP endpoint to the authorization server.
	res, _ := alice.call(t, "POST", "/mcp", http.Header{"Content-Type": {"application/json"}}, `{}`)
	if res.StatusCode != http.StatusUnauthorized ||
		!strings.Contains(res.Header.Get("WWW-Authenticate"), `resource_metadata="https://alice.test/.well-known/oauth-protected-resource/mcp"`) {
		t.Errorf("unauthenticated MCP answered %d with %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}
	res, body := alice.call(t, "GET", "/.well-known/oauth-protected-resource/mcp", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"resource":"https://alice.test/mcp"`) {
		t.Errorf("resource metadata answered %d: %s", res.StatusCode, body)
	}
	res, body = alice.call(t, "GET", "/.well-known/oauth-authorization-server", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"client_id_metadata_document_supported":true`) {
		t.Errorf("authorization server metadata answered %d: %s", res.StatusCode, body)
	}
	res, body = alice.call(t, "GET", "/oauth/authorize?client_id=x", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `<div id="root">`) {
		t.Errorf("the consent page answered %d: %s", res.StatusCode, body)
	}

	c := newOAuthClient(t, w, alice, "none")

	// A code works once, and only with its verifier.
	code := c.code()
	c.verifier = strings.Repeat("w", 43)
	if status, _ := c.exchange(code); status != http.StatusBadRequest {
		t.Errorf("a wrong verifier answered %d", status)
	}
	c.verifier = strings.Repeat("v", 43)
	if status, _ := c.exchange(code); status != http.StatusBadRequest {
		t.Errorf("a code used again answered %d", status)
	}

	status, tokens := c.exchange(c.code())
	if status != http.StatusOK {
		t.Fatalf("exchange answered %d: %v", status, tokens)
	}
	access, refresh := tokens["access_token"].(string), tokens["refresh_token"].(string)
	if res := mcpStatus(t, alice, access); res.StatusCode != http.StatusOK {
		t.Fatalf("MCP with an OAuth token answered %d", res.StatusCode)
	}

	// Refresh tokens rotate: the old pair stops working.
	status, tokens = c.refresh(refresh)
	if status != http.StatusOK {
		t.Fatalf("refresh answered %d: %v", status, tokens)
	}
	if status, _ := c.refresh(refresh); status != http.StatusBadRequest {
		t.Errorf("a used refresh token answered %d", status)
	}
	if res := mcpStatus(t, alice, access); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a replaced access token answered %d", res.StatusCode)
	}
	access, refresh = tokens["access_token"].(string), tokens["refresh_token"].(string)

	// Access tokens expire; refresh tokens last longer.
	w.advance(accessTokenLifetime + time.Minute)
	if res := mcpStatus(t, alice, access); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an expired access token answered %d", res.StatusCode)
	}
	status, tokens = c.refresh(refresh)
	if status != http.StatusOK {
		t.Fatalf("refresh after expiry answered %d: %v", status, tokens)
	}
	refresh = tokens["refresh_token"].(string)

	// Disconnecting the agent in Settings ends it.
	agents := agentsOf(t, alice)
	if len(agents) != 1 {
		t.Fatalf("agents: %+v", agents)
	}
	res, _ = alice.call(t, "DELETE", "/api/auth/agents/"+agents[0].ID, alice.ownerBrowser(t), "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("disconnect answered %d", res.StatusCode)
	}
	if status, _ := c.refresh(refresh); status != http.StatusBadRequest {
		t.Errorf("refresh after disconnecting answered %d", status)
	}
}

func TestOAuthRefusals(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	c := newOAuthClient(t, w, alice, "none")

	refused := func(what string, extra url.Values) {
		t.Helper()
		u, _ := url.Parse(c.authURL(extra))
		res, body := alice.call(t, "GET", "/api/oauth/request?"+u.RawQuery, c.browser, "")
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s answered %d: %s", what, res.StatusCode, body)
		}
	}
	refused("an unregistered redirect", url.Values{"redirect_uri": {"https://evil.test/callback"}})
	refused("no PKCE", url.Values{"code_challenge": {""}})
	refused("PKCE with plain", url.Values{"code_challenge_method": {"plain"}})
	refused("another resource", url.Values{"resource": {"https://bob.test/mcp"}})
	refused("an unknown client", url.Values{"client_id": {"client_nobody"}})
	refused("an unreachable metadata document", url.Values{"client_id": {"https://nowhere.test/client.json"}})

	// Only the owner sees the consent page's data.
	u, _ := url.Parse(c.authURL(nil))
	if res, _ := alice.call(t, "GET", "/api/oauth/request?"+u.RawQuery, nil, ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a visitor reading the request got %d", res.StatusCode)
	}

	// Denying sends the client an error.
	back := decide(t, alice, c.browser, c.authURL(nil), false)
	if back.Query().Get("error") != "access_denied" || back.Query().Get("code") != "" {
		t.Errorf("denied: sent back to %s", back)
	}

	// A token for another resource is not issued.
	status, out := c.token(url.Values{"grant_type": {"authorization_code"}, "code": {c.code()}, "redirect_uri": {testRedirect},
		"code_verifier": {c.verifier}, "resource": {"https://bob.test/mcp"}})
	if status != http.StatusBadRequest || out["error"] != "invalid_target" {
		t.Errorf("another resource at the token endpoint: %d %v", status, out)
	}

	// A client with a secret has to give it.
	secret := newOAuthClient(t, w, alice, "client_secret_basic")
	if secret.secret == "" {
		t.Fatal("no secret was issued")
	}
	code := secret.code()
	right := secret.secret
	secret.secret = "wrong"
	if status, _ := secret.exchange(code); status != http.StatusUnauthorized {
		t.Errorf("a wrong secret answered %d", status)
	}
	secret.secret = right
	if status, out := secret.exchange(secret.code()); status != http.StatusOK {
		t.Errorf("the right secret answered %d: %v", status, out)
	}

	// A refresh token belongs to its client.
	status, tokens := c.exchange(c.code())
	if status != http.StatusOK {
		t.Fatalf("exchange answered %d", status)
	}
	if status, _ := secret.refresh(tokens["refresh_token"].(string)); status != http.StatusBadRequest {
		t.Errorf("another client's refresh token answered %d", status)
	}
}

// With nobody signed in, the consent page shows a code, and atoll mcp approve
// on the server lets the app in.
func TestOAuthApprovedFromCommandLine(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	page := http.Header{"Content-Type": {"application/json"}}
	config := &auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName:              "ChatGPT",
			RedirectURIs:            []string{"https://client.test/callback"},
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
		}},
		Client: &http.Client{Transport: w},
	}
	config.AuthorizationCodeFetcher = func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		u, err := url.Parse(args.URL)
		check(t, err)
		body, _ := json.Marshal(map[string]string{"query": u.RawQuery})
		res, out := alice.call(t, "POST", "/api/oauth/pending", page, string(body))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("pending answered %d: %s", res.StatusCode, out)
		}
		var pending struct{ Name, Code, Poll string }
		check(t, json.Unmarshal([]byte(out), &pending))
		if pending.Name != "ChatGPT" || len(pending.Code) != 9 {
			t.Fatalf("pending: %s", out)
		}
		poll := func(secret string) (int, string) {
			body, _ := json.Marshal(map[string]string{"code": pending.Code, "poll": secret})
			res, out := alice.call(t, "POST", "/api/oauth/pending/check", page, string(body))
			return res.StatusCode, out
		}
		if status, out := poll(pending.Poll); status != http.StatusOK || !strings.Contains(out, `"waiting":true`) {
			t.Fatalf("before approval: %d %s", status, out)
		}
		if status, _ := poll("guessed"); status != http.StatusNotFound {
			t.Errorf("another page collected the answer: %d", status)
		}

		if _, _, err := alice.srv.ApproveRequest(ctx, "ABCD-EFGH"); err == nil {
			t.Error("a code nobody was shown was approved")
		}
		// Typed in lower case, without the dash.
		name, redirect, err := alice.srv.ApproveRequest(ctx, strings.ToLower(strings.ReplaceAll(pending.Code, "-", "")))
		check(t, err)
		if name != "ChatGPT" || redirect != "client.test" {
			t.Errorf("approved %q returning to %q", name, redirect)
		}
		if _, _, err := alice.srv.ApproveRequest(ctx, pending.Code); err == nil {
			t.Error("a request was approved twice")
		}

		status, out := poll(pending.Poll)
		var answer struct{ Redirect string }
		check(t, json.Unmarshal([]byte(out), &answer))
		back, err := url.Parse(answer.Redirect)
		if status != http.StatusOK || err != nil || back.Host != "client.test" {
			t.Fatalf("after approval: %d %s", status, out)
		}
		if status, _ := poll(pending.Poll); status != http.StatusNotFound {
			t.Errorf("the answer was given twice: %d", status)
		}
		q := back.Query()
		return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
	}
	handler, err := auth.NewAuthorizationCodeHandler(config)
	check(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:     "https://" + alice.domain + "/mcp",
		HTTPClient:   &http.Client{Transport: w},
		OAuthHandler: handler,
	}, nil)
	check(t, err)
	defer session.Close()
	_, err = session.ListTools(ctx, nil)
	check(t, err)
	if agents := agentsOf(t, alice); len(agents) != 1 || agents[0].Name != "ChatGPT" || agents[0].Via != "oauth" {
		t.Errorf("agents after connecting: %+v", agents)
	}
}
