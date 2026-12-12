package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// call makes a request to an instance as one of its own clients would.
func (in *instance) call(t *testing.T, method, path string, header http.Header, body string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(method, "https://"+in.domain+path, strings.NewReader(body))
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	in.handler.ServeHTTP(rec, req)
	res := rec.Result()
	data, _ := io.ReadAll(res.Body)
	return res, string(data)
}

// token gives a test a personal access token, as the settings page would.
func (in *instance) token(t *testing.T) string {
	t.Helper()
	token := "atoll_" + randomToken(30)
	_, err := in.app.DB().Exec(`INSERT INTO tokens (id, hash, kind, name, created_at) VALUES (?, ?, 'personal', 'test', 0)`,
		app.NewID(12), hashToken(token))
	check(t, err)
	return token
}

func bearer(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}, "Content-Type": {"application/json"}}
}

func TestAPIRequiresTheOwner(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")

	res, _ := alice.call(t, "POST", "/api/post_create", http.Header{"Content-Type": {"application/json"}}, `{"content":"hi"}`)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("an anonymous post_create answered %d, want 401", res.StatusCode)
	}
	res, _ = alice.call(t, "POST", "/api/post_create", bearer("atoll_wrong"), `{"content":"hi"}`)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a wrong token answered %d, want 401", res.StatusCode)
	}

	token := alice.token(t)
	res, body := alice.call(t, "POST", "/api/post_create", bearer(token), `{"content":"hello from the API"}`)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "hello from the API") {
		t.Fatalf("post_create answered %d: %s", res.StatusCode, body)
	}
	// Mistakes are reported to the caller in plain words.
	res, body = alice.call(t, "POST", "/api/post_create", bearer(token), `{"audience":"direct","content":"x"}`)
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "needs at least one domain") {
		t.Errorf("an invalid post answered %d: %s", res.StatusCode, body)
	}

	// Visitors can read the public side without signing in.
	res, body = alice.call(t, "POST", "/api/public_timeline", http.Header{"Content-Type": {"application/json"}}, `{}`)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "hello from the API") {
		t.Errorf("public_timeline answered %d: %s", res.StatusCode, body)
	}
	if strings.Contains(body, `"source"`) || strings.Contains(body, `"audience"`) {
		t.Errorf("the public timeline leaks owner-only fields: %s", body)
	}

	// A request another site makes the owner's browser send is refused,
	// whatever cookie comes with it.
	cross := http.Header{"Content-Type": {"application/json"}, "Origin": {"https://evil.test"}, "Sec-Fetch-Site": {"cross-site"}}
	res, _ = alice.call(t, "POST", "/api/public_timeline", cross, `{}`)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("a cross-site request answered %d, want 403", res.StatusCode)
	}
}

func TestSetupLinkWorksOnce(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")

	link := must[string](t)(alice.srv.SetupURL(ctx))
	u, err := url.Parse(link)
	check(t, err)
	token := u.Query().Get("token")
	if token == "" {
		t.Fatalf("setup link %q has no token", link)
	}
	res, body := alice.call(t, "POST", "/api/auth/register/begin?token="+token, nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "challenge") {
		t.Fatalf("starting registration with the setup link answered %d: %s", res.StatusCode, body)
	}
	res, _ = alice.call(t, "POST", "/api/auth/register/begin?token=guess", nil, "")
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("a guessed setup token answered %d, want 403", res.StatusCode)
	}
	res, _ = alice.call(t, "POST", "/api/auth/dev-login", nil, "")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("dev-login outside dev mode answered %d, want 404", res.StatusCode)
	}
}

// tokenTransport sends MCP requests to an instance with a bearer token.
type tokenTransport struct {
	in    *instance
	token string
}

func (tt tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	inbound := httptest.NewRequest(req.Method, req.URL.String(), req.Body).WithContext(req.Context())
	inbound.Header = req.Header.Clone()
	if tt.token != "" {
		inbound.Header.Set("Authorization", "Bearer "+tt.token)
	}
	rec := httptest.NewRecorder()
	tt.in.handler.ServeHTTP(rec, inbound)
	res := rec.Result()
	res.Request = req
	return res, nil
}

func TestMCP(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "tide is out"}))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "tide is still out"}))

	// Without a token the endpoint points clients at the OAuth metadata.
	res, _ := alice.call(t, "POST", "/mcp", http.Header{"Content-Type": {"application/json"}}, `{}`)
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(res.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("unauthenticated MCP answered %d with %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   "https://alice.test/mcp",
		HTTPClient: &http.Client{Transport: tokenTransport{in: alice, token: alice.token(t)}},
	}, nil)
	check(t, err)
	defer session.Close()

	if !strings.Contains(session.InitializeResult().Instructions, "Do not summarize ordinary posts") {
		t.Error("the server instructions do not carry the curation guidance")
	}
	tools, err := session.ListTools(ctx, nil)
	check(t, err)
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
		if tool.Description == "" {
			t.Errorf("tool %s has no description", tool.Name)
		}
	}
	for _, want := range []string{"post_create", "timeline_get", "follow", "group_create", "curation_annotate", "curation_card_save"} {
		if !names[want] {
			t.Errorf("tool %s is not offered", want)
		}
	}
	if names["public_timeline"] {
		t.Error("operations for visitors should not be offered as tools")
	}

	callTool := func(name string, args any) map[string]any {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		check(t, err)
		if result.IsError {
			t.Fatalf("%s failed: %+v", name, result.Content[0])
		}
		raw, _ := json.Marshal(result.StructuredContent)
		var out map[string]any
		check(t, json.Unmarshal(raw, &out))
		return out
	}

	// An agent does what the owner could do in the interface: follow, read, publish, curate.
	callTool("follow", map[string]any{"domain": "bob.test"})
	callTool("timeline_refresh", map[string]any{})
	timeline := callTool("timeline_get", map[string]any{"view": "chronological"})
	entries := timeline["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("the agent sees %d timeline entries, want 2", len(entries))
	}
	var ids []string
	for _, e := range entries {
		post := e.(map[string]any)["post"].(map[string]any)
		ids = append(ids, post["id"].(string))
		if _, hasHTML := post["html"]; hasHTML {
			t.Error("agents should get text, not HTML")
		}
	}

	created := callTool("post_create", map[string]any{"content": "posted by my agent, hello @bob.test"})
	if created["text"] != "posted by my agent, hello @bob.test" {
		t.Errorf("post_create returned %+v", created)
	}

	callTool("curation_annotate", map[string]any{"items": []any{
		map[string]any{"id": ids[0], "emphasis": "fold", "reason": "repeats the earlier post"}}})
	callTool("curation_card_save", map[string]any{"style": "duplicates", "items": ids})
	curated := must[*app.Timeline](t)(alice.app.Timeline(ctx, app.TimelineQuery{}))
	cards, posts := 0, 0
	for _, e := range curated.Entries {
		if e.Kind == "card" {
			cards++
			if len(e.Card.Posts) != 2 {
				t.Errorf("the card holds %d posts, want 2", len(e.Card.Posts))
			}
		} else {
			posts++
		}
	}
	if cards != 1 || posts != 1 {
		t.Errorf("the curated timeline has %d cards and %d posts, want 1 and 1", cards, posts)
	}
	// The raw view is always there underneath.
	if raw := timelineTexts(t, alice, app.TimelineQuery{}); len(raw) != 3 {
		t.Errorf("the chronological timeline has %d posts, want 3", len(raw))
	}

	// A tool's failure reaches the agent as a readable error, not a crash.
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "follow", Arguments: map[string]any{"domain": "not a domain"}})
	check(t, err)
	if !result.IsError {
		t.Error("following a malformed domain did not fail")
	}

	// The mention reached Bob.
	w.settle()
	kinds := map[string]bool{}
	for _, n := range must[*app.NotificationList](t)(bob.app.Notifications(ctx, 0, 0)).Notifications {
		kinds[n.Kind] = true
	}
	if !kinds["mention"] || !kinds["follow"] {
		t.Errorf("bob was notified of %v, want mention and follow", kinds)
	}
}

func TestOAuthFlow(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	ownerToken := alice.token(t)
	form := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}

	res, body := alice.call(t, "GET", "/.well-known/oauth-authorization-server", nil, "")
	var meta map[string]any
	check(t, json.Unmarshal([]byte(body), &meta))
	if res.StatusCode != 200 || meta["token_endpoint"] != "https://alice.test/oauth/token" {
		t.Fatalf("authorization server metadata = %s", body)
	}

	_, body = alice.call(t, "POST", "/oauth/register", http.Header{"Content-Type": {"application/json"}},
		`{"client_name":"Test Agent","redirect_uris":["http://localhost:7777/callback"]}`)
	var client map[string]any
	check(t, json.Unmarshal([]byte(body), &client))
	clientID, _ := client["client_id"].(string)
	if clientID == "" {
		t.Fatalf("registration returned %s", body)
	}

	verifier := "a-verifier-that-is-long-enough-to-be-plausible-0123456789"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	authorize := func(redirect string, approve bool) (int, string) {
		payload, _ := json.Marshal(map[string]any{
			"client_id": clientID, "redirect_uri": redirect, "state": "xyz", "response_type": "code",
			"code_challenge": challenge, "code_challenge_method": "S256", "approve": approve})
		res, body := alice.call(t, "POST", "/api/oauth/authorize", bearer(ownerToken), string(payload))
		return res.StatusCode, body
	}

	// Consent can only be given by the owner, and only towards the client's own address.
	res, _ = alice.call(t, "POST", "/api/oauth/authorize", http.Header{"Content-Type": {"application/json"}}, `{}`)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous consent answered %d, want 401", res.StatusCode)
	}
	if status, _ := authorize("https://evil.test/steal", true); status != http.StatusBadRequest {
		t.Errorf("an unregistered redirect answered %d, want 400", status)
	}
	if _, body := authorize("http://localhost:7777/callback", false); !strings.Contains(body, "access_denied") {
		t.Errorf("a refusal answered %s", body)
	}

	// Native clients pick their port at run time.
	_, body = authorize("http://localhost:51234/callback", true)
	var answer map[string]string
	check(t, json.Unmarshal([]byte(body), &answer))
	back, err := url.Parse(answer["redirect"])
	check(t, err)
	code := back.Query().Get("code")
	if code == "" || back.Query().Get("state") != "xyz" {
		t.Fatalf("consent answered %s", body)
	}

	exchange := func(verifier string) (int, map[string]any) {
		res, body := alice.call(t, "POST", "/oauth/token", form, url.Values{
			"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
			"redirect_uri": {"http://localhost:51234/callback"}, "code_verifier": {verifier}}.Encode())
		var out map[string]any
		json.Unmarshal([]byte(body), &out)
		return res.StatusCode, out
	}
	status, tokens := exchange(verifier)
	if status != http.StatusOK || tokens["access_token"] == nil || tokens["refresh_token"] == nil {
		t.Fatalf("token exchange answered %d: %+v", status, tokens)
	}
	if status, _ := exchange(verifier); status != http.StatusBadRequest {
		t.Errorf("a code was accepted twice (%d)", status)
	}
	access := tokens["access_token"].(string)

	res, body = alice.call(t, "POST", "/api/profile_get", bearer(access), `{}`)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "alice.test") {
		t.Errorf("the access token does not work: %d %s", res.StatusCode, body)
	}

	// Refreshing replaces both tokens.
	res, body = alice.call(t, "POST", "/oauth/token", form, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tokens["refresh_token"].(string)}}.Encode())
	var refreshed map[string]any
	check(t, json.Unmarshal([]byte(body), &refreshed))
	if res.StatusCode != http.StatusOK || refreshed["access_token"] == access {
		t.Fatalf("refresh answered %d: %s", res.StatusCode, body)
	}
	if res, _ := alice.call(t, "POST", "/api/profile_get", bearer(access), `{}`); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the old access token still works after a refresh (%d)", res.StatusCode)
	}

	// A wrong verifier does not redeem a code.
	_, body = authorize("http://localhost:7777/callback", true)
	check(t, json.Unmarshal([]byte(body), &answer))
	back, _ = url.Parse(answer["redirect"])
	code = back.Query().Get("code")
	res, _ = alice.call(t, "POST", "/oauth/token", form, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {"http://localhost:7777/callback"}, "code_verifier": {"something else"}}.Encode())
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("a wrong PKCE verifier answered %d, want 400", res.StatusCode)
	}
}

func TestWebmentionOutsideAtoll(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "notes on tide pools"}))

	// An ordinary blog that links to Alice's post and accepts Webmentions.
	var mu sync.Mutex
	var received []url.Values
	w.hosts["blog.test"] = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			rw.Header().Set("Content-Type", "text/html")
			rw.Header().Set("Link", `</webmention>; rel="webmention"`)
			io.WriteString(rw, `<html><head><title>A blog post about tide pools</title></head>
				<body><p>Worth reading: <a href="`+post.ID+`">these notes</a>.</p></body></html>`)
		case "/unrelated":
			rw.Header().Set("Content-Type", "text/html")
			io.WriteString(rw, `<html><body>nothing to see</body></html>`)
		case "/webmention":
			body, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(body))
			mu.Lock()
			received = append(received, form)
			mu.Unlock()
			rw.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(rw, r)
		}
	})
	mention := func(source string) int {
		return w.fetch("POST", "https://alice.test/atoll/webmention", "application/x-www-form-urlencoded",
			url.Values{"source": {source}, "target": {post.ID}}.Encode()).StatusCode
	}

	// Receiving: verified by reading the page, then held for approval.
	if status := mention("https://blog.test/article"); status != http.StatusAccepted {
		t.Fatalf("the webmention answered %d", status)
	}
	if status := mention("https://blog.test/unrelated"); status != http.StatusAccepted {
		t.Fatalf("the webmention answered %d", status)
	}
	w.settle()
	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.ID))
	if len(thread.Replies) != 1 {
		t.Fatalf("recorded %d mentions, want only the page that links here: %+v", len(thread.Replies), thread.Replies)
	}
	entry := thread.Replies[0]
	if !entry.Outside || entry.Status != "pending" || entry.Title != "A blog post about tide pools" {
		t.Errorf("the mention = %+v, want pending with the page's title", entry)
	}
	public := must[*app.Thread](t)(alice.app.PublicThread(ctx, post.ID))
	if len(public.Replies) != 0 {
		t.Error("a pending mention from outside is shown to visitors")
	}
	check(t, alice.app.ModerateMention(ctx, entry.MentionID, "approve"))
	feed := readFeed(t, w.fetch("GET", "https://alice.test/atoll/feed?id="+url.QueryEscape(post.ID), "", ""))
	replies := feed.Items[0].Meta().Replies
	if len(replies) != 1 || replies[0].URL != "https://blog.test/article" || replies[0].Title == "" {
		t.Errorf("reply list after approval = %+v", replies)
	}

	// Sending: Alice replies to the blog. Its endpoint is discovered from the
	// Link header and told; her page carries the link it will look for.
	reply := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "thanks for the link", Refs: []wire.Ref{{Rel: "reply", URL: "https://blog.test/article"}}}))
	w.settle()
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 || received[0].Get("source") != reply.ID || received[0].Get("target") != "https://blog.test/article" {
		t.Fatalf("the blog received %+v", received)
	}
	_, page := alice.call(t, "GET", strings.TrimPrefix(reply.ID, "https://alice.test"), nil, "")
	for _, want := range []string{`class="u-in-reply-to" href="https://blog.test/article"`, "thanks for the link", `class="h-entry"`,
		`<meta property="og:title"`, wire.FeedContentType} {
		if !strings.Contains(page, want) {
			t.Errorf("the reply's page lacks %q", want)
		}
	}
}

func TestPagesDoNotLeakRestrictedContent(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	secret := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "the launch code is 0000", Audience: "direct", To: []string{"bob.test"}}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "public greeting <script>alert(1)</script>"}))

	for _, path := range []string{"/", strings.TrimPrefix(secret.ID, "https://alice.test"), "/home"} {
		res, page := alice.call(t, "GET", path, nil, "")
		if res.StatusCode != http.StatusOK {
			t.Errorf("%s answered %d", path, res.StatusCode)
		}
		if strings.Contains(page, "launch code") {
			t.Errorf("%s leaks a restricted item", path)
		}
		if strings.Contains(page, "<script>alert") {
			t.Errorf("%s carries unsanitized content", path)
		}
		if res.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s has no content security policy", path)
		}
	}
	_, home := alice.call(t, "GET", "/", nil, "")
	if !strings.Contains(home, "public greeting") {
		t.Error("the home page does not carry the public post for readers without JavaScript")
	}
}
