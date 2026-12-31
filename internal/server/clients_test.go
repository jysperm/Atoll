package server

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

// token gives a test an access token, as the settings page would.
func (in *instance) token(t *testing.T) string {
	t.Helper()
	_, token, err := in.srv.addAgent(ctx, "test", "")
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
	res, _ = alice.call(t, "POST", "/api/auth/debug-login", nil, "")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("debug-login without --debug-no-auth answered %d, want 404", res.StatusCode)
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

// connectMCP connects an agent to an instance.
func connectMCP(t *testing.T, in *instance) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   "https://" + in.app.Config().Domain + "/mcp",
		HTTPClient: &http.Client{Transport: tokenTransport{in: in, token: in.token(t)}},
	}, nil)
	check(t, err)
	t.Cleanup(func() { session.Close() })
	return session
}

func TestMCP(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "tide is out"}))
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "tide is still out"}))

	res, _ := alice.call(t, "POST", "/mcp", http.Header{"Content-Type": {"application/json"}}, `{}`)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated MCP answered %d", res.StatusCode)
	}

	session := connectMCP(t, alice)

	if !strings.Contains(session.InitializeResult().Instructions, "Do not summarize ordinary posts") {
		t.Error("the server instructions do not carry the curation guidance")
	}
	if n := len(session.InitializeResult().Instructions); n > 4096 {
		t.Errorf("the server instructions have %d characters; Claude Code shows agents only the first 4096", n)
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
	for _, want := range []string{"post_create", "timeline_get", "follow", "group_create", "curation_annotate", "curation_stack_save"} {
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
	var urls []string
	for _, e := range entries {
		post := e.(map[string]any)["post"].(map[string]any)
		urls = append(urls, post["url"].(string))
		if _, hasHTML := post["html"]; hasHTML {
			t.Error("agents should get Markdown, not HTML")
		}
	}

	created := callTool("post_create", map[string]any{"content": "posted by my agent, hello @bob.test"})
	if created["content"] != "posted by my agent, hello @bob.test" {
		t.Errorf("post_create returned %+v", created)
	}

	callTool("curation_annotate", map[string]any{"items": []any{
		map[string]any{"url": urls[0], "emphasis": "fold", "reason": "repeats the earlier post"}}})
	callTool("curation_stack_save", map[string]any{"title": "Bob on the tide", "items": urls})
	curated := must[*app.Timeline](t)(alice.app.Timeline(ctx, app.TimelineQuery{}))
	stacks, posts := 0, 0
	for _, e := range curated.Entries {
		if e.Kind == "stack" {
			stacks++
			if len(e.Stack.Posts) != 2 {
				t.Errorf("the stack holds %d posts, want 2", len(e.Stack.Posts))
			}
		} else {
			posts++
		}
	}
	if stacks != 1 || posts != 1 {
		t.Errorf("the curated timeline has %d stacks and %d posts, want 1 and 1", stacks, posts)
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
	for _, n := range must[*app.NotificationList](t)(bob.app.Notifications(ctx, "", 0)).Notifications {
		kinds[n.Kind] = true
	}
	if !kinds["mention"] || !kinds["follow"] {
		t.Errorf("bob was notified of %v, want mention and follow", kinds)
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
				<body><p>Worth reading: <a href="`+post.URL+`">these notes</a>.</p></body></html>`)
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
		return w.fetch("POST", "https://alice.test/webmention", "application/x-www-form-urlencoded",
			url.Values{"source": {source}, "target": {post.URL}}.Encode()).StatusCode
	}

	// Receiving: verified by reading the page, then held for approval.
	if status := mention("https://blog.test/article"); status != http.StatusAccepted {
		t.Fatalf("the webmention answered %d", status)
	}
	if status := mention("https://blog.test/unrelated"); status != http.StatusAccepted {
		t.Fatalf("the webmention answered %d", status)
	}
	w.settle()
	thread := must[*app.Thread](t)(alice.app.Thread(ctx, post.URL))
	if len(thread.Replies) != 1 {
		t.Fatalf("recorded %d mentions, want only the page that links here: %+v", len(thread.Replies), thread.Replies)
	}
	entry := thread.Replies[0]
	if !entry.Outside || entry.Status != "pending" || entry.Title != "A blog post about tide pools" {
		t.Errorf("the mention = %+v, want pending with the page's title", entry)
	}
	public := must[*app.Thread](t)(alice.app.PublicThread(ctx, post.URL))
	if len(public.Replies) != 0 {
		t.Error("a pending mention from outside is shown to visitors")
	}
	check(t, alice.app.ModerateMention(ctx, entry.MentionID, "approve"))
	item := readJSON[wire.Item](t, w.fetch("GET", byID(post.URL), "", ""))
	replies := item.Meta().Replies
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
	if len(received) != 1 || received[0].Get("source") != reply.URL || received[0].Get("target") != "https://blog.test/article" {
		t.Fatalf("the blog received %+v", received)
	}
	_, page := alice.call(t, "GET", strings.TrimPrefix(reply.URL, "https://alice.test"), nil, "")
	for _, want := range []string{`class="u-in-reply-to" href="https://blog.test/article"`, "thanks for the link", `class="h-entry"`,
		`<meta property="og:title"`, `type="` + wire.FeedContentType + `"`, `type="application/json"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the reply's page lacks %q", want)
		}
	}
}

// Some sites answer every address with a page, the one an Atoll instance
// describes itself at included.
func TestWebmentionToSiteWithPageForEverything(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	var mu sync.Mutex
	received := map[string]int{}
	site := func(head string) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				mu.Lock()
				received[r.Host+r.URL.Path]++
				mu.Unlock()
				rw.WriteHeader(http.StatusAccepted)
				return
			}
			rw.Header().Set("Content-Type", "text/html")
			io.WriteString(rw, `<html><head><title>A page</title>`+head+`</head></html>`)
		})
	}
	w.hosts["blog.test"] = site(`<link rel="webmention" href="/wm">`)
	w.hosts["plain.test"] = site(``)
	quote := func(url, audience string) {
		must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "worth reading", Audience: audience, Refs: []wire.Ref{{Rel: wire.RelQuote, URL: url}}}))
	}
	quote("https://blog.test/article", "")
	quote("https://plain.test/article", "")
	quote("https://blog.test/private", "following")
	for range 3 {
		w.settle()
		w.advance(24 * time.Hour)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 || received["blog.test/wm"] != 1 {
		t.Errorf("webmentions received = %v, want one at blog.test/wm for the public post", received)
	}
	// The page may stand in for an instance that is there but cannot be
	// reached now, so the ones that led nowhere are tried again.
	asked := 0
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range w.requests {
		if r == "GET plain.test/.well-known/atoll" {
			asked++
		}
	}
	if asked < 2 {
		t.Errorf("plain.test was asked %d times, want a retry", asked)
	}
}

// A link to a post is shown with the post's own picture or none, never with
// the author's face.
func TestShareCards(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	var picture bytes.Buffer
	check(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	upload := func() *app.Media {
		return must[*app.Media](t)(alice.app.SaveMedia(ctx, bytes.NewReader(picture.Bytes()), ""))
	}
	avatar := upload()
	must[app.Profile](t)(alice.app.UpdateProfile(ctx, app.ProfileUpdate{Avatar: &avatar.ID}))
	photo := upload()
	tag := func(path, name string) string {
		_, page := alice.call(t, "GET", strings.TrimPrefix(path, "https://alice.test"), nil, "")
		_, rest, ok := strings.Cut(page, `"`+name+`" content="`)
		if !ok {
			return ""
		}
		content, _, _ := strings.Cut(rest, `"`)
		return content
	}
	note := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "a note"}))
	article := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Title: "An article", Content: "text"}))
	pictured := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Title: "Pictured", Content: "text", Media: []string{photo.ID}}))
	for _, c := range []struct{ path, image, card string }{
		{"/", avatar.URL, "summary"}, {note.URL, "", "summary"}, {article.URL, "", "summary"}, {pictured.URL, photo.URL, "summary_large_image"},
	} {
		if image, card := tag(c.path, "og:image"), tag(c.path, "twitter:card"); image != c.image || card != c.card {
			t.Errorf("%s is shared as %s with %q, want %s with %q", c.path, card, image, c.card, c.image)
		}
	}
}

// A visitor who leaves before the answer is no failure of the server.
func TestVisitorWhoLeavesIsNotLogged(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	var log bytes.Buffer
	alice.srv.log = slog.New(slog.NewTextHandler(&log, nil))
	left, leave := context.WithCancel(ctx)
	leave()
	req := httptest.NewRequest("POST", "https://alice.test/api/public_thread", strings.NewReader(`{"url":"`+post.URL+`"}`)).WithContext(left)
	req.Header.Set("Content-Type", "application/json")
	alice.handler.ServeHTTP(httptest.NewRecorder(), req)
	if log.Len() > 0 {
		t.Errorf("logged %s", log.String())
	}
	alice.srv.fail(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), context.Canceled)
	if log.Len() == 0 {
		t.Error("a request cancelled by the server itself is not logged")
	}
}

func TestPagesDoNotLeakRestrictedContent(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice := w.get("alice")
	secret := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{
		Content: "the launch code is 0000", Audience: "direct", To: []string{"bob.test"}}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "public greeting <script>alert(1)</script>"}))
	group := must[*app.Group](t)(alice.app.CreateGroup(ctx, app.GroupInput{Slug: "open", Name: "Open", Visibility: "public"}))
	must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "said in a group", Group: group.URL}))

	// What a visitor may not see answers like what does not exist.
	for path, want := range map[string]int{
		"/": http.StatusOK, "/timeline": http.StatusOK, "/people/bob.test": http.StatusOK, "/people/bob.test/posts/x": http.StatusOK,
		strings.TrimPrefix(secret.URL, "https://alice.test"): http.StatusNotFound,
		"/posts/nothing": http.StatusNotFound, "/groups/nothing/about": http.StatusNotFound, "/nowhere": http.StatusNotFound,
	} {
		res, page := alice.call(t, "GET", path, nil, "")
		if res.StatusCode != want {
			t.Errorf("%s answered %d, want %d", path, res.StatusCode, want)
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
	// A post's copy carries its public replies; a public group's, its posts.
	bob := w.get("bob")
	greeting := must[*app.PostList](t)(alice.app.PublicTimeline(ctx, "posts", "", 0)).Posts[0]
	must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "hello back", Refs: []wire.Ref{{Rel: "reply", URL: greeting.URL}}}))
	w.settle()
	if _, page := alice.call(t, "GET", strings.TrimPrefix(greeting.URL, "https://alice.test"), nil, ""); !strings.Contains(page, `class="p-comment h-entry"`) || !strings.Contains(page, "hello back") {
		t.Error("the copy of a post leaves out its replies")
	}
	if _, page := alice.call(t, "GET", "/groups/open", nil, ""); !strings.Contains(page, "said in a group") {
		t.Error("the copy of a public group leaves out its posts")
	}
	// Further pages are linked for readers without JavaScript.
	for range 20 {
		must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "filler"}))
	}
	_, first := alice.call(t, "GET", "/", nil, "")
	at := strings.Index(first, `rel="next" href="`)
	if at < 0 {
		t.Fatal("the copy of the home page has no link to older posts")
	}
	next := html.UnescapeString(first[at+len(`rel="next" href="`):])
	next = strings.TrimPrefix(next[:strings.Index(next, `"`)], "https://alice.test")
	if _, older := alice.call(t, "GET", next, nil, ""); !strings.Contains(older, "public greeting") {
		t.Errorf("%s does not lead to older posts", next)
	}

	// Someone mentioned in the text is not named a second time.
	mention := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "ask @bob.test"}))
	if _, page := alice.call(t, "GET", strings.TrimPrefix(mention.URL, "https://alice.test"), nil, ""); !strings.Contains(page, `href="https://bob.test/"`) || strings.Contains(page, "Mentions") {
		t.Errorf("the copy of a post with a mention reads %q", page[strings.Index(page, `<div id="root">`):])
	}

	// The copy follows the tab the interface shows.
	_, replies := bob.call(t, "GET", "/?tab=replies", nil, "")
	_, posts := bob.call(t, "GET", "/", nil, "")
	if !strings.Contains(replies, "hello back") || strings.Contains(posts, "hello back") {
		t.Error("the copy of the home page does not follow its tab")
	}
	// What is posted in groups is not on it, also where that had a tab before.
	_, groups := alice.call(t, "GET", "/?tab=groups", nil, "")
	if strings.Contains(home, "said in a group") || strings.Contains(groups, "said in a group") {
		t.Error("the copy of the home page has a post from a group")
	}
}

func TestLanguage(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	token := alice.token(t)
	shows := func(tag string) {
		t.Helper()
		if _, page := alice.call(t, "GET", "/", nil, ""); !strings.Contains(page, `<html lang="`+tag+`">`) {
			t.Errorf("the page is not marked as %s: %.80s", tag, page)
		}
	}
	shows("en")

	set := func(header http.Header, body string, want int) {
		t.Helper()
		if res, answer := alice.call(t, "POST", "/api/languages_set", header, body); res.StatusCode != want {
			t.Errorf("setting the languages answered %d, want %d: %s", res.StatusCode, want, answer)
		}
	}
	set(http.Header{"Content-Type": {"application/json"}}, `{"languages":["fr"]}`, http.StatusUnauthorized)
	check(t, alice.app.SetLanguage(ctx, "ja"))
	shows("ja")
	if got := alice.app.ReadLanguages(ctx); got.Confirmed {
		t.Error("choosing a language during setup says which languages the owner reads")
	}
	set(bearer(token), `{"languages":["zh-TW","en","zh-TW"]}`, http.StatusOK)
	shows("zh-TW")
	if got := alice.app.ReadLanguages(ctx); !got.Confirmed || !slices.Equal(got.Languages, []string{"zh-TW", "en"}) {
		t.Errorf("the languages are %+v", got)
	}
	set(bearer(token), `{"languages":["\"><script>"]}`, http.StatusBadRequest)
	set(bearer(token), `{"languages":[]}`, http.StatusBadRequest)
	shows("zh-TW")
}

// The interface and the server know the same languages.
func TestLanguagesOfTheInterface(t *testing.T) {
	source, err := os.ReadFile("../../web/src/lib/languages.ts")
	check(t, err)
	var tags []string
	for _, m := range regexp.MustCompile(`(?m)^  '?([a-zA-Z-]+)'?: '`).FindAllStringSubmatch(string(source), -1) {
		tags = append(tags, m[1])
	}
	if !slices.Equal(tags, app.Languages) {
		t.Errorf("the interface has %v, the server %v", tags, app.Languages)
	}
}
