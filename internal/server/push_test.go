package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/wire"
)

// device is a browser that notifications are pushed to, together with its
// push service.
type device struct {
	t        *testing.T
	host     string
	private  *ecdh.PrivateKey
	auth     []byte
	status   int
	received []app.PushMessage
	last     http.Header
}

func newDevice(t *testing.T, w *world, host string) *device {
	t.Helper()
	d := &device{t: t, host: host, private: must[*ecdh.PrivateKey](t)(ecdh.P256().GenerateKey(rand.Reader)), auth: make([]byte, 16), status: http.StatusCreated}
	rand.Read(d.auth)
	w.hosts[host] = d
	return d
}

func (d *device) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.WriteHeader(d.status)
	if d.status != http.StatusCreated {
		return
	}
	d.last = r.Header
	var m app.PushMessage
	check(d.t, json.Unmarshal(d.decrypt(body), &m))
	d.received = append(d.received, m)
}

// decrypt is what a browser does with a message (RFC 8291).
func (d *device) decrypt(body []byte) []byte {
	d.t.Helper()
	salt, from, sealed := body[:16], body[21:86], body[86:]
	sender := must[*ecdh.PublicKey](d.t)(ecdh.P256().NewPublicKey(from))
	shared := must[[]byte](d.t)(d.private.ECDH(sender))
	secret := must[[]byte](d.t)(hkdf.Key(sha256.New, shared, d.auth, "WebPush: info\x00"+string(d.private.PublicKey().Bytes())+string(from), 32))
	key := must[[]byte](d.t)(hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16))
	nonce := must[[]byte](d.t)(hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12))
	gcm := must[cipher.AEAD](d.t)(cipher.NewGCM(must[cipher.Block](d.t)(aes.NewCipher(key))))
	message := must[[]byte](d.t)(gcm.Open(nil, nonce, sealed, nil))
	return message[:len(message)-1]
}

func (d *device) subscription() string {
	encode := base64.RawURLEncoding.EncodeToString
	return `{"endpoint":"https://` + d.host + `/send/secret","expirationTime":null,"keys":{"p256dh":"` +
		encode(d.private.PublicKey().Bytes()) + `","auth":"` + encode(d.auth) + `"}}`
}

func (d *device) subscribe(in *instance, header http.Header) string {
	d.t.Helper()
	res, body := in.call(d.t, "POST", "/api/push/subscriptions", header, d.subscription())
	var out struct{ ID string }
	if json.Unmarshal([]byte(body), &out); res.StatusCode != http.StatusOK || out.ID == "" {
		d.t.Fatalf("subscribing answered %d: %s", res.StatusCode, body)
	}
	return out.ID
}

// take returns what arrived since the last time.
func (d *device) take(in *instance) []app.PushMessage {
	in.app.ProcessPush(ctx)
	got := d.received
	d.received = nil
	return got
}

func pushKinds(messages []app.PushMessage) []string {
	kinds := []string{}
	for _, m := range messages {
		kinds = append(kinds, m.Kind+" "+m.Actor.Domain)
	}
	slices.Sort(kinds)
	return kinds
}

func wantPushes(t *testing.T, got []app.PushMessage, want ...string) {
	t.Helper()
	if kinds := pushKinds(got); !slices.Equal(kinds, want) {
		t.Errorf("pushed %q, want %q", kinds, want)
	}
}

func TestPushTellsWhatHappened(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	phone := newDevice(t, w, "push.test")
	token := alice.token(t)
	phone.subscribe(alice, bearer(token))
	name := "Bob"
	must[app.Profile](t)(bob.app.UpdateProfile(ctx, app.ProfileUpdate{Name: &name}))
	check(t, alice.app.SetLanguage(ctx, "zh-CN"))

	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	reply := must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "**well** said\n\n" + strings.Repeat("啊", 900), Refs: []wire.Ref{{Rel: wire.RelReply, URL: post.URL}}}))
	w.settle()
	got := phone.take(alice)
	if len(got) != 1 {
		t.Fatalf("pushed %+v, want the reply", got)
	}
	m := got[0]
	if m.Kind != "reply" || m.Actor != (app.PushActor{Domain: "bob.test", Name: "Bob"}) || m.Language != "zh-CN" ||
		m.Post != reply.URL || m.Target != post.URL || m.Unread != 1 || m.ID == 0 {
		t.Errorf("pushed %+v", m)
	}
	if !strings.HasPrefix(m.Excerpt, "well said 啊") || !strings.HasSuffix(m.Excerpt, "啊…") || len(m.Excerpt) > 610 {
		t.Errorf("the excerpt is %q", m.Excerpt)
	}
	if h := phone.last; h.Get("Content-Encoding") != "aes128gcm" || h.Get("Ttl") == "" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") || h.Get("Signature") != "" {
		t.Errorf("the headers are %v", h)
	}

	// An edit is sent again, but is no news.
	edited := "never mind"
	must[*app.Post](t)(bob.app.UpdatePost(ctx, app.PostUpdate{URL: reply.URL, Content: &edited}))
	w.settle()
	wantPushes(t, phone.take(alice))
}

func TestPushFilter(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol")
	alice, bob, carol := w.get("alice"), w.get("bob"), w.get("carol")
	phone := newDevice(t, w, "push.test")
	token := alice.token(t)
	phone.subscribe(alice, bearer(token))
	follow(t, w, "alice>bob")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	w.settle()

	// By default a stranger's reaction is only on the list, and does not keep
	// one by someone followed from being pushed.
	react(t, carol, post.URL, "👀", false)
	w.settle()
	wantPushes(t, phone.take(alice))
	react(t, bob, post.URL, "🎉", false)
	w.settle()
	got := phone.take(alice)
	wantPushes(t, got, "reaction bob.test")
	if len(got) == 1 && (got[0].Emoji != "🎉" || got[0].Target != post.URL || got[0].Excerpt != "hello") {
		t.Errorf("pushed %+v", got[0])
	}
	if n := alice.app.UnreadNotifications(ctx); n != 1 {
		t.Errorf("%d unread, want the reactions as one", n)
	}

	set := func(filter string) (int, string) {
		res, body := alice.call(t, "PUT", "/api/push", bearer(token), `{"filter":`+filter+`}`)
		return res.StatusCode, body
	}
	status, body := set(`{"replies":"following","reactions":"off"}`)
	if status != http.StatusOK || !strings.Contains(body, `"follows":"everyone"`) || !strings.Contains(body, `"reactions":"off"`) {
		t.Errorf("changing the filter answered %d: %s", status, body)
	}
	for _, wrong := range []string{`{"outside":"following"}`, `{"replies":"nobody"}`, `{"other":"off"}`} {
		if status, _ := set(wrong); status != http.StatusBadRequest {
			t.Errorf("the filter %s answered %d, want 400", wrong, status)
		}
	}
	for _, in := range []*instance{bob, carol} {
		must[*app.Post](t)(in.app.CreatePost(ctx, app.PostInput{Content: "me too", Refs: []wire.Ref{{Rel: wire.RelReply, URL: post.URL}}}))
	}
	w.settle()
	wantPushes(t, phone.take(alice), "reply bob.test")
	if n := alice.app.UnreadNotifications(ctx); n != 3 {
		t.Errorf("%d unread, want what is not pushed as well", n)
	}
}

// Reactions to one post are pushed once until the owner has looked.
func TestPushOnceUntilRead(t *testing.T) {
	w := newWorld(t, "alice", "bob", "carol", "dave")
	alice := w.get("alice")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	phone := newDevice(t, w, "push.test")
	phone.subscribe(alice, bearer(alice.token(t)))
	check(t, alice.app.UpdatePushFilter(ctx, app.PushFilter{"reactions": app.PushEveryone}))

	react(t, w.get("bob"), post.URL, "🎉", false)
	w.settle()
	wantPushes(t, phone.take(alice), "reaction bob.test")
	react(t, w.get("carol"), post.URL, "🎉", false)
	w.settle()
	wantPushes(t, phone.take(alice))
	check(t, alice.app.MarkNotificationsRead(ctx))
	react(t, w.get("dave"), post.URL, "🎉", false)
	w.settle()
	wantPushes(t, phone.take(alice), "reaction dave.test")
}

func TestPushRetries(t *testing.T) {
	w := newWorld(t, "alice", "bob")
	alice, bob := w.get("alice"), w.get("bob")
	post := must[*app.Post](t)(alice.app.CreatePost(ctx, app.PostInput{Content: "hello"}))
	reply := func() {
		t.Helper()
		must[*app.Post](t)(bob.app.CreatePost(ctx, app.PostInput{Content: "hi", Refs: []wire.Ref{{Rel: wire.RelReply, URL: post.URL}}}))
		w.settle()
	}
	phone := newDevice(t, w, "push.test")
	phone.subscribe(alice, bearer(alice.token(t)))
	pending := func() (n int) {
		t.Helper()
		check(t, alice.app.DB().QueryRow(`SELECT COUNT(*) FROM push_queue`).Scan(&n))
		return n
	}

	phone.status = http.StatusServiceUnavailable
	reply()
	wantPushes(t, phone.take(alice))
	phone.status = http.StatusCreated
	wantPushes(t, phone.take(alice)) // too early
	w.advance(2 * time.Minute)
	wantPushes(t, phone.take(alice), "reply bob.test")

	// What the owner has read in the meantime is no longer news.
	phone.status = http.StatusTooManyRequests
	reply()
	phone.take(alice)
	check(t, alice.app.MarkNotificationsRead(ctx))
	phone.status = http.StatusCreated
	w.advance(2 * time.Minute)
	wantPushes(t, phone.take(alice))
	if n := pending(); n != 0 {
		t.Errorf("%d pushes are still waiting", n)
	}

	// A message that is refused is not sent again, but the device stays.
	phone.status = http.StatusBadRequest
	reply()
	phone.take(alice)
	if n := pending(); n != 0 {
		t.Errorf("%d pushes are still waiting after a refusal", n)
	}
	phone.status = http.StatusCreated
	reply()
	wantPushes(t, phone.take(alice), "reply bob.test")

	phone.status = http.StatusGone
	reply()
	phone.take(alice)
	var left int
	check(t, alice.app.DB().QueryRow(`SELECT COUNT(*) FROM push_subscriptions`).Scan(&left))
	if left != 0 {
		t.Error("a subscription that ended is kept")
	}
}

func TestPushSubscriptions(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	count := func() (n int) {
		t.Helper()
		check(t, alice.app.DB().QueryRow(`SELECT COUNT(*) FROM push_subscriptions`).Scan(&n))
		return n
	}
	phone, laptop := newDevice(t, w, "push.test"), newDevice(t, w, "other.test")

	for _, path := range []string{"GET /api/push", "PUT /api/push", "POST /api/push/subscriptions", "DELETE /api/push/subscriptions/x"} {
		method, path, _ := strings.Cut(path, " ")
		if res, _ := alice.call(t, method, path, nil, phone.subscription()); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s answered %d to a visitor", method, path, res.StatusCode)
		}
	}
	token := alice.token(t)
	for _, wrong := range []string{
		strings.Replace(phone.subscription(), "https://", "http://", 1),
		strings.Replace(phone.subscription(), `"p256dh":"B`, `"p256dh":"C`, 1),
		strings.Replace(phone.subscription(), `"auth":"`, `"auth":"abcd`, 1),
		`{}`,
	} {
		if res, _ := alice.call(t, "POST", "/api/push/subscriptions", bearer(token), wrong); res.StatusCode != http.StatusBadRequest {
			t.Errorf("subscribing with %s answered %d, want 400", wrong, res.StatusCode)
		}
	}

	key := func() string {
		_, body := alice.call(t, "GET", "/api/push", bearer(token), "")
		var out struct {
			Key string `json:"public_key"`
		}
		check(t, json.Unmarshal([]byte(body), &out))
		return out.Key
	}
	if first := key(); len(first) != 87 || key() != first {
		t.Errorf("the public key is %q, then %q", first, key())
	}

	// The same browser again is the same subscription.
	id := phone.subscribe(alice, bearer(token))
	if again := phone.subscribe(alice, bearer(token)); again != id || count() != 1 {
		t.Errorf("subscribing twice gives %s and %s, %d in all", id, again, count())
	}
	alice.call(t, "DELETE", "/api/push/subscriptions/"+id, bearer(token), "")
	if count() != 0 {
		t.Error("the subscription is still there")
	}

	// It goes with the client that added it.
	phone.subscribe(alice, bearer(token))
	cookie := alice.ownerBrowser(t)
	laptop.subscribe(alice, cookie)
	var agent string
	check(t, alice.app.DB().QueryRow(`SELECT id FROM agents`).Scan(&agent))
	alice.call(t, "DELETE", "/api/auth/agents/"+agent, cookie, "")
	if count() != 1 {
		t.Errorf("%d subscriptions after removing the agent, want that of the session", count())
	}
	alice.call(t, "POST", "/api/auth/logout", cookie, "")
	if count() != 0 {
		t.Error("the subscription outlives the session")
	}
}

// A session ends when it has not been used for 90 days.
func TestSessionRenewal(t *testing.T) {
	w := newWorld(t, "alice")
	alice := w.get("alice")
	cookie := alice.ownerBrowser(t)
	open := func() (owner bool, renewed bool) {
		t.Helper()
		res, body := alice.call(t, "GET", "/api/session", cookie, "")
		return strings.Contains(body, `"owner":true`), res.Header.Get("Set-Cookie") != ""
	}
	if _, renewed := open(); renewed {
		t.Error("a new session was renewed at once")
	}
	for range 3 {
		w.advance(60 * 24 * time.Hour)
		if owner, renewed := open(); !owner || !renewed {
			t.Fatalf("after 60 more days: owner %v, renewed %v", owner, renewed)
		}
	}
	w.advance(91 * 24 * time.Hour)
	if owner, renewed := open(); owner || renewed {
		t.Errorf("after 91 days without use: owner %v, renewed %v", owner, renewed)
	}
}

func TestManifest(t *testing.T) {
	alice := newWorld(t, "alice").get("alice")
	res, body := alice.call(t, "GET", "/assets/manifest.webmanifest", nil, "")
	if res.Header.Get("Content-Type") != "application/manifest+json" || !strings.Contains(body, `"name":"Atoll (alice.test)"`) || !strings.Contains(body, `"short_name":"Atoll"`) {
		t.Errorf("the manifest is %s, %s", res.Header.Get("Content-Type"), body)
	}
	// Unlike the rest of the build, the service worker keeps its name.
	res, _ = alice.call(t, "GET", "/assets/sw.js", nil, "")
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("the service worker answers %d with Cache-Control %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
}
