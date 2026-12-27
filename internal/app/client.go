package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jysperm/Atoll/internal/config"
	"github.com/jysperm/Atoll/internal/httpsig"
	"github.com/jysperm/Atoll/internal/wire"
)

const (
	userAgent       = "Atoll (jysperm/Atoll)"
	maxDocumentSize = 4 << 20
	// How long a cached profile (name, avatar) and key directory are trusted.
	// A changed profile shows up for others within this time; shorter means
	// more requests to every domain the owner reads.
	peerDocMaxAge  = time.Hour
	peerKeysMaxAge = time.Hour
	// A missing key triggers a fresh look at the signer's directory, but not
	// more often than this, so bad signatures cannot be used to make us hammer a domain.
	peerKeysMinAge = time.Minute

	maxDomainRedirects = 5
)

var protocolUserAgent = fmt.Sprintf("%s protocol/%d", userAgent, wire.Version)

var errBlockedAddress = errors.New("address is not on the public internet")

// reservedPrefixes are ranges netip does not classify but that never belong
// to a public host.
var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

func publicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range reservedPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// newHTTPClient builds the client for everything this instance fetches. Other
// people choose most of those URLs, so unless debugging on localhost the dialer refuses
// addresses that are not public. The check runs on the resolved address,
// which also covers redirects and DNS answers that point inward.
func newHTTPClient(cfg *config.Config, transport http.RoundTripper) *http.Client {
	if transport == nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		if !cfg.DebugLocalhost {
			dialer.Control = func(network, address string, _ syscall.RawConn) error {
				ap, err := netip.ParseAddrPort(address)
				if err != nil || !publicAddress(ap.Addr()) {
					return errBlockedAddress
				}
				if ap.Port() != 443 && ap.Port() != 80 {
					return errBlockedAddress
				}
				return nil
			}
		}
		transport = &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConnsPerHost:   2,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// A signed request names its exact URL, so a redirect cannot be
			// followed with the same signature; and protocol endpoints are fixed.
			if via[0].Header.Get("Signature") != "" || !followRedirects(req.Context()) {
				return http.ErrUseLastResponse
			}
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

type redirectKey struct{}

func withRedirects(ctx context.Context) context.Context {
	return context.WithValue(ctx, redirectKey{}, true)
}

func followRedirects(ctx context.Context) bool {
	v, _ := ctx.Value(redirectKey{}).(bool)
	return v
}

type request struct {
	method      string
	url         string
	body        []byte
	contentType string
	accept      string
	userAgent   string
	header      http.Header
	signed      bool
	protocol    bool
}

func (a *App) do(ctx context.Context, r request) (*http.Response, error) {
	u, err := url.Parse(r.url)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("cannot fetch %q", r.url)
	}
	if r.method == "" {
		r.method = http.MethodGet
	}
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, err
	}
	ua := userAgent
	if r.userAgent != "" {
		ua = r.userAgent
	} else if r.protocol {
		ua = protocolUserAgent
	}
	maps.Copy(req.Header, r.header)
	req.Header.Set("User-Agent", ua)
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	if r.accept != "" {
		req.Header.Set("Accept", r.accept)
	}
	if r.signed {
		httpsig.Sign(req, r.body, a.signingKey(), a.keyDirectoryURL(), a.now())
	}
	return a.http.Do(req)
}

// getJSON fetches a JSON document from an Atoll protocol endpoint and returns
// the HTTP status. out is filled only on 200.
func (a *App) getJSON(ctx context.Context, rawURL string, signed bool, out any) (int, error) {
	return a.doJSON(ctx, request{url: rawURL, signed: signed, accept: "application/json", protocol: true}, out)
}

func (a *App) doJSON(ctx context.Context, r request, out any) (int, error) {
	res, err := a.do(ctx, r)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
		// A reverse proxy whose instance is down may answer 404 to everything,
		// which does not mean that the item or group asked for is gone.
		path := res.Request.URL.Path
		if r.protocol && res.StatusCode == http.StatusNotFound && (strings.HasPrefix(path, "/posts/") || strings.HasPrefix(path, "/groups/") || strings.HasPrefix(path, "/collections/")) {
			var missing wire.Error
			json.Unmarshal(body, &missing)
			if missing.Error != wire.NotFound(path) {
				return res.StatusCode, fmt.Errorf("%s: the 404 is not from an Atoll instance", r.url)
			}
		}
		return res.StatusCode, nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxDocumentSize+1))
	if err != nil {
		return res.StatusCode, err
	}
	if len(data) > maxDocumentSize {
		return res.StatusCode, errors.New("response is too large")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return res.StatusCode, errNotJSON{fmt.Errorf("%s: %w", r.url, err)}
	}
	return res.StatusCode, nil
}

// errNotJSON is an answer of 200 with something else, such as from a site
// that has a page for every address.
type errNotJSON struct{ error }

// FetchJSON reads a JSON document from anywhere on the public internet,
// unsigned and without following redirects, as an OAuth client's metadata
// document is read.
func (a *App) FetchJSON(ctx context.Context, rawURL string, out any) error {
	status, err := a.doJSON(ctx, request{url: rawURL, accept: "application/json"}, out)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("%s answered %d", rawURL, status)
	}
	return nil
}

type Peer struct {
	Domain string
	// The version of the protocol it speaks, or 0 if it is not an Atoll instance.
	Atoll   int
	Name    string
	Summary string
	Avatar  string
	Profile string
	// Domains this one points to, as its instance document says. See
	// resolvePeer for the first; the second is only shown to the owner, and
	// only known here once the new domain has confirmed it.
	RedirectTo string
	MovedTo    string
}

// peer returns what is known about a domain, fetching its instance document
// when the cached copy is older than maxAge.
func (a *App) peer(ctx context.Context, domain string, maxAge time.Duration) (*Peer, error) {
	if a.isSelf(domain) {
		profile := a.Profile(ctx)
		p := &Peer{Domain: domain, Atoll: wire.Version, Name: profile.Name, Summary: profile.Summary, Avatar: profile.Avatar}
		if a.cfg.ProfilePath != "/" {
			p.Profile = a.cfg.ProfileURL()
		}
		return p, nil
	}
	p := &Peer{Domain: domain}
	var fetchedAt int64
	err := a.db.QueryRowContext(ctx,
		`SELECT atoll, name, summary, avatar, profile, redirect_to, moved_to, doc_fetched_at FROM peers WHERE domain = ?`, domain).
		Scan(&p.Atoll, &p.Name, &p.Summary, &p.Avatar, &p.Profile, &p.RedirectTo, &p.MovedTo, &fetchedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if fetchedAt > 0 && a.now().Sub(time.UnixMilli(fetchedAt)) < maxAge {
		return p, nil
	}

	var doc wire.Instance
	status, err := a.getJSON(ctx, a.origin(domain)+"/.well-known/atoll", false, &doc)
	if err == nil && (status >= 500 || (status != http.StatusOK && p.Atoll != 0)) {
		// A 404 can come from a proxy; see getJSON.
		err = fmt.Errorf("%s answered %d", domain, status)
	}
	if err != nil {
		if fetchedAt > 0 {
			return p, nil // keep what we had; the domain may just be down
		}
		return nil, err
	}
	p.Atoll = 0
	if status == http.StatusOK && doc.Domain == domain {
		p.Atoll = doc.Atoll
	}
	if p.Atoll != 0 {
		p.Name, p.Summary = clip(doc.Name, 200), clip(doc.Summary, 2000)
		p.Avatar, p.Profile = "", ""
		if a.hostOf(doc.Avatar) == domain {
			p.Avatar = doc.Avatar
		}
		if a.hostOf(doc.Profile) == domain {
			p.Profile = doc.Profile
		}
	}
	movedBefore := p.MovedTo
	p.RedirectTo, p.MovedTo = "", ""
	if p.Atoll != 0 {
		if to := a.otherDomain(doc.MovedTo, domain); to != "" {
			confirmed, err := a.confirmsMove(ctx, domain, to)
			if confirmed || (err != nil && to == movedBefore) {
				p.MovedTo = to
			}
		}
	}
	// A domain that only redirects need not say anything else about itself.
	if p.Atoll != 0 || (status == http.StatusOK && doc.Atoll != 0 && doc.Domain == "") {
		p.RedirectTo = a.otherDomain(doc.RedirectTo, domain)
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO peers (domain, atoll, name, summary, avatar, profile, redirect_to, moved_to, doc_fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET atoll = excluded.atoll, name = excluded.name,
			summary = excluded.summary, avatar = excluded.avatar, profile = excluded.profile,
			redirect_to = excluded.redirect_to, moved_to = excluded.moved_to, doc_fetched_at = excluded.doc_fetched_at`,
		domain, p.Atoll, p.Name, p.Summary, p.Avatar, p.Profile, p.RedirectTo, p.MovedTo, a.nowMs())
	if err == nil && p.MovedTo != "" && p.MovedTo != movedBefore && a.follows(ctx, domain) {
		a.notifyAgain(ctx, "moved", domain, "", "", "")
	}
	if err == nil && p.MovedTo == "" && movedBefore != "" {
		_, err = a.db.ExecContext(ctx, `DELETE FROM notifications WHERE kind = 'moved' AND domain = ?`, domain)
	}
	return p, err
}

// confirmsMove asks a domain whether another one moved to it, so that nobody
// can send their followers to someone who has nothing to do with them.
func (a *App) confirmsMove(ctx context.Context, from, to string) (bool, error) {
	var doc wire.Instance
	if a.isSelf(to) {
		doc = a.InstanceDocument(ctx)
	} else {
		status, err := a.getJSON(ctx, a.origin(to)+"/.well-known/atoll", false, &doc)
		if err == nil && status >= 500 {
			err = fmt.Errorf("%s answered %d", to, status)
		}
		if err != nil {
			return false, err
		}
		if status != http.StatusOK {
			return false, nil
		}
	}
	if doc.Atoll == 0 || doc.Domain != to {
		return false, nil
	}
	for _, d := range doc.MovedFrom {
		if a.otherDomain(d, to) == from {
			return true, nil
		}
	}
	return false, nil
}

// otherDomain cleans a domain another instance points to. It returns "" for
// what is not a domain and for one that points to itself.
func (a *App) otherDomain(s, self string) string {
	if s == "" {
		return ""
	}
	domain, err := a.NormalizeDomain(s)
	if err != nil || domain == self {
		return ""
	}
	return domain
}

// resolvePeer is peer for a domain someone typed in: it follows redirect_to
// to the domain that is meant.
func (a *App) resolvePeer(ctx context.Context, domain string) (*Peer, error) {
	start := domain
	for range maxDomainRedirects + 1 {
		p, err := a.peer(ctx, domain, peerDocMaxAge)
		if err != nil {
			return nil, &Error{Status: http.StatusBadGateway, Message: fmt.Sprintf("could not reach %s", domain)}
		}
		if p.RedirectTo == "" {
			return p, nil
		}
		domain = p.RedirectTo
	}
	return nil, invalid("%s redirects too many times", start)
}

// requirePeer is resolvePeer for when only an Atoll instance will do.
func (a *App) requirePeer(ctx context.Context, domain string) (*Peer, error) {
	p, err := a.resolvePeer(ctx, domain)
	if err != nil {
		return nil, err
	}
	if p.Atoll == 0 {
		return nil, invalid("%s is not an Atoll instance", p.Domain)
	}
	return p, nil
}

// peerKey finds a domain's public key by keyid, refreshing the cached
// directory when the key is not in it.
func (a *App) peerKey(ctx context.Context, domain, keyID string) (ed25519.PublicKey, error) {
	var raw string
	var fetchedAt int64
	err := a.db.QueryRowContext(ctx, `SELECT keys, keys_fetched_at FROM peers WHERE domain = ?`, domain).Scan(&raw, &fetchedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	age := a.now().Sub(time.UnixMilli(fetchedAt))
	if raw != "" && age < peerKeysMaxAge {
		var set httpsig.JWKS
		if json.Unmarshal([]byte(raw), &set) == nil {
			if pub, ok := set.Find(keyID); ok {
				return pub, nil
			}
		}
	}
	if fetchedAt > 0 && age < peerKeysMinAge {
		return nil, errors.New("unknown signing key")
	}

	var set httpsig.JWKS
	status, err := a.getJSON(ctx, a.origin(domain)+"/.well-known/http-message-signatures-directory", false, &set)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("%s has no key directory", domain)
	}
	encoded, _ := json.Marshal(set)
	if _, err := a.db.ExecContext(ctx, `
		INSERT INTO peers (domain, keys, keys_fetched_at) VALUES (?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET keys = excluded.keys, keys_fetched_at = excluded.keys_fetched_at`,
		domain, string(encoded), a.nowMs()); err != nil {
		return nil, err
	}
	if pub, ok := set.Find(keyID); ok {
		return pub, nil
	}
	return nil, errors.New("unknown signing key")
}

// Authenticate identifies who sent a request. It returns "" for an unsigned
// request, the signer's domain for a correctly signed one, and an error for
// a signature that does not hold.
func (a *App) Authenticate(r *http.Request, body []byte) (string, error) {
	sig, err := httpsig.Parse(r, httpsig.TargetURI(a.cfg.BaseURL(), r.URL), body)
	if errors.Is(err, httpsig.ErrNoSignature) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	domain, err := sig.SignerDomain(a.cfg.Scheme(), "/.well-known/http-message-signatures-directory")
	if err != nil {
		return "", err
	}
	if domain, err = a.NormalizeDomain(domain); err != nil {
		return "", err
	}
	pub, err := a.peerKey(r.Context(), domain, sig.KeyID)
	if err != nil {
		return "", err
	}
	if err := sig.Verify(pub, a.now()); err != nil {
		return "", err
	}
	return domain, nil
}

// parallel runs fn for each value, a few at a time.
func (a *App) parallel(values []string, fn func(string)) {
	var wg sync.WaitGroup
	limit := make(chan struct{}, 6)
	for _, v := range values {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-limit }()
			fn(v)
		}()
	}
	wg.Wait()
}

// fetchItems gets the current version of other people's items, keyed by id.
// Those that cannot be fetched are absent.
func (a *App) fetchItems(ctx context.Context, ids []string, signed bool) map[string]*wire.Item {
	out := map[string]*wire.Item{}
	var mu sync.Mutex
	a.parallel(ids, func(id string) {
		domain := a.hostOf(id)
		if domain == "" || a.isSelf(domain) {
			return
		}
		item, err := a.fetchFromPeer(ctx, domain, id, signed)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		out[id] = item
	})
	return out
}

// fetchFromPeer gets an item from a domain that need not run Atoll, in which
// case there is none.
func (a *App) fetchFromPeer(ctx context.Context, domain, id string, signed bool) (*wire.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	peer, err := a.peer(ctx, domain, peerDocMaxAge)
	if err != nil {
		return nil, err
	}
	if peer.Atoll == 0 {
		return nil, ErrNotFound
	}
	return a.fetchItemAs(ctx, domain, id, signed)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Do not cut a multi-byte character in half.
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
