// Package httpsig signs and verifies HTTP requests per RFC 9421, in the
// profile PROTOCOL.md describes: Ed25519 keys published as a JWKS on the
// signer's domain, named by the Signature-Agent header.
package httpsig

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dunglas/httpsfv"
)

const (
	Tag         = "web-bot-auth"
	MaxValidity = 30 * time.Minute
	clockSkew   = time.Minute

	label = "sig"
)

// ErrNoSignature means the request carries no signature at all, which makes
// it anonymous, not invalid.
var ErrNoSignature = errors.New("request is not signed")

type Key struct {
	ID      string
	Private ed25519.PrivateKey
	Public  ed25519.PublicKey
}

func GenerateKey() (*Key, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Key{ID: Thumbprint(pub), Private: priv, Public: pub}, nil
}

func KeyFromPrivate(priv ed25519.PrivateKey) *Key {
	pub := priv.Public().(ed25519.PublicKey)
	return &Key{ID: Thumbprint(pub), Private: priv, Public: pub}
}

type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid,omitempty"`
}

type JWKS struct {
	Keys []JWK `json:"keys"`
}

func PublicJWK(pub ed25519.PublicKey) JWK {
	return JWK{Kty: "OKP", Crv: "Ed25519", X: base64.RawURLEncoding.EncodeToString(pub), Kid: Thumbprint(pub)}
}

// Thumbprint is the JWK SHA-256 thumbprint (RFC 7638, RFC 8037) used as keyid.
func Thumbprint(pub ed25519.PublicKey) string {
	canonical := `{"crv":"Ed25519","kty":"OKP","x":"` + base64.RawURLEncoding.EncodeToString(pub) + `"}`
	sum := sha256.Sum256([]byte(canonical))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *JWKS) Find(keyID string) (ed25519.PublicKey, bool) {
	for _, k := range s.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			continue
		}
		pub := ed25519.PublicKey(raw)
		if Thumbprint(pub) == keyID {
			return pub, true
		}
	}
	return nil, false
}

// TargetURI is the URI a request is signed for: the origin plus the request
// target exactly as it appears on the wire.
func TargetURI(origin string, u *url.URL) string {
	return origin + u.RequestURI()
}

func digest(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
}

// Sign adds the signature headers to req. agentURL is the signer's key
// directory URL. body must be the request body, or nil when there is none.
func Sign(req *http.Request, body []byte, key *Key, agentURL string, now time.Time) {
	agent := strconv.Quote(agentURL)
	req.Header.Set("Signature-Agent", label+"="+agent)

	components := `"@method" "@target-uri" "signature-agent";key="` + label + `"`
	base := `"@method": ` + req.Method + "\n" +
		`"@target-uri": ` + TargetURI(req.URL.Scheme+"://"+req.URL.Host, req.URL) + "\n" +
		`"signature-agent";key="` + label + `": ` + agent + "\n"
	if body != nil {
		d := digest(body)
		req.Header.Set("Content-Digest", d)
		components += ` "content-digest"`
		base += `"content-digest": ` + d + "\n"
	}
	params := fmt.Sprintf(`(%s);created=%d;expires=%d;keyid="%s";tag="%s"`,
		components, now.Unix(), now.Add(MaxValidity).Unix(), key.ID, Tag)
	base += `"@signature-params": ` + params

	sig := ed25519.Sign(key.Private, []byte(base))
	req.Header.Set("Signature-Input", label+"="+params)
	req.Header.Set("Signature", label+"=:"+base64.StdEncoding.EncodeToString(sig)+":")
}

// Signature is a parsed, not yet verified, request signature.
type Signature struct {
	AgentURL string
	KeyID    string
	base     []byte
	sig      []byte
	created  time.Time
	expires  time.Time
}

// Parse reads the signature from a request. targetURI is the URI the server
// considers the request to be for. body is the request body, or nil.
func Parse(r *http.Request, targetURI string, body []byte) (*Signature, error) {
	inputHeader := r.Header.Values("Signature-Input")
	if len(inputHeader) == 0 {
		return nil, ErrNoSignature
	}
	inputs, err := httpsfv.UnmarshalDictionary(inputHeader)
	if err != nil {
		return nil, fmt.Errorf("malformed Signature-Input: %w", err)
	}
	sigs, err := httpsfv.UnmarshalDictionary(r.Header.Values("Signature"))
	if err != nil {
		return nil, fmt.Errorf("malformed Signature: %w", err)
	}

	// A request may carry signatures for other purposes; take the one tagged for us.
	var name string
	var list httpsfv.InnerList
	for _, n := range inputs.Names() {
		m, _ := inputs.Get(n)
		l, ok := m.(httpsfv.InnerList)
		if !ok || l.Params == nil {
			continue
		}
		if tag, _ := l.Params.Get("tag"); tag == Tag {
			name, list = n, l
			break
		}
	}
	if name == "" {
		return nil, errors.New("no signature with tag " + Tag)
	}

	s := &Signature{}
	sigMember, ok := sigs.Get(name)
	if !ok {
		return nil, errors.New("Signature has no member " + name)
	}
	sigItem, ok := sigMember.(httpsfv.Item)
	if !ok {
		return nil, errors.New("malformed Signature member")
	}
	if s.sig, ok = sigItem.Value.([]byte); !ok {
		return nil, errors.New("malformed Signature member")
	}

	if s.KeyID, _ = paramString(list.Params, "keyid"); s.KeyID == "" {
		return nil, errors.New("signature has no keyid")
	}
	created, ok1 := paramInt(list.Params, "created")
	expires, ok2 := paramInt(list.Params, "expires")
	if !ok1 || !ok2 {
		return nil, errors.New("signature needs created and expires")
	}
	s.created, s.expires = time.Unix(created, 0), time.Unix(expires, 0)

	var base strings.Builder
	covered := map[string]bool{}
	for _, item := range list.Items {
		component, ok := item.Value.(string)
		if !ok {
			return nil, errors.New("malformed covered component")
		}
		id, err := httpsfv.Marshal(item)
		if err != nil {
			return nil, err
		}
		if covered[id] {
			return nil, errors.New("component covered twice: " + id)
		}
		covered[id] = true

		var value string
		key, hasKey := paramString(item.Params, "key")
		if item.Params != nil && len(item.Params.Names()) > 0 && !(hasKey && len(item.Params.Names()) == 1) {
			return nil, errors.New("unsupported component parameters: " + id)
		}
		switch {
		case component == "@method":
			value = r.Method
		case component == "@target-uri":
			value = targetURI
		case component == "@authority":
			value = strings.ToLower(r.Host)
		case component == "@path":
			value = r.URL.EscapedPath()
		case component == "@query":
			value = "?" + r.URL.RawQuery
		case strings.HasPrefix(component, "@"):
			return nil, errors.New("unsupported component: " + component)
		case hasKey:
			dict, err := httpsfv.UnmarshalDictionary(r.Header.Values(component))
			if err != nil {
				return nil, fmt.Errorf("malformed %s: %w", component, err)
			}
			member, ok := dict.Get(key)
			if !ok {
				return nil, fmt.Errorf("%s has no member %s", component, key)
			}
			if value, err = marshalMember(member); err != nil {
				return nil, err
			}
			if component == "signature-agent" && key == name {
				memberItem, _ := member.(httpsfv.Item)
				s.AgentURL, _ = memberItem.Value.(string)
			}
		default:
			values := r.Header.Values(component)
			if len(values) == 0 {
				return nil, errors.New("covered header is missing: " + component)
			}
			for i := range values {
				values[i] = strings.TrimSpace(values[i])
			}
			value = strings.Join(values, ", ")
		}
		base.WriteString(id + ": " + value + "\n")
	}

	if !covered[`"@method"`] || !covered[`"@target-uri"`] {
		return nil, errors.New("signature must cover @method and @target-uri")
	}
	if s.AgentURL == "" {
		return nil, errors.New("signature must cover its Signature-Agent member")
	}
	if len(body) > 0 || r.Header.Get("Content-Digest") != "" {
		if !covered[`"content-digest"`] {
			return nil, errors.New("signature must cover content-digest")
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Content-Digest")), []byte(digest(body))) != 1 {
			return nil, errors.New("content-digest does not match the body")
		}
	}

	params, err := httpsfv.Marshal(list)
	if err != nil {
		return nil, err
	}
	base.WriteString(`"@signature-params": ` + params)
	s.base = []byte(base.String())
	return s, nil
}

func (s *Signature) Verify(pub ed25519.PublicKey, now time.Time) error {
	if s.expires.Sub(s.created) > MaxValidity {
		return errors.New("signature is valid for too long")
	}
	if s.created.After(now.Add(clockSkew)) {
		return errors.New("signature was created in the future")
	}
	if s.expires.Before(now.Add(-clockSkew)) {
		return errors.New("signature has expired")
	}
	if !ed25519.Verify(pub, s.base, s.sig) {
		return errors.New("signature does not verify")
	}
	return nil
}

// SignerDomain derives the signer's domain from the key directory URL, which
// must be the well-known directory of a domain, or just its origin.
func (s *Signature) SignerDomain(scheme, wellKnownPath string) (string, error) {
	u, err := url.Parse(s.AgentURL)
	if err != nil || u.Host == "" {
		return "", errors.New("Signature-Agent is not a URL")
	}
	if u.Scheme != scheme {
		return "", errors.New("Signature-Agent must use " + scheme)
	}
	if u.Path != wellKnownPath && u.Path != "" && u.Path != "/" {
		return "", errors.New("Signature-Agent must be a domain's key directory")
	}
	if u.RawQuery != "" || u.User != nil {
		return "", errors.New("Signature-Agent must be a domain's key directory")
	}
	return strings.ToLower(u.Host), nil
}

func marshalMember(m httpsfv.Member) (string, error) {
	switch v := m.(type) {
	case httpsfv.Item:
		return httpsfv.Marshal(v)
	case httpsfv.InnerList:
		return httpsfv.Marshal(v)
	}
	return "", errors.New("unsupported structured field member")
}

func paramString(p *httpsfv.Params, name string) (string, bool) {
	if p == nil {
		return "", false
	}
	v, ok := p.Get(name)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func paramInt(p *httpsfv.Params, name string) (int64, bool) {
	if p == nil {
		return 0, false
	}
	v, ok := p.Get(name)
	if !ok {
		return 0, false
	}
	n, ok := v.(int64)
	return n, ok
}

func Equal(a, b ed25519.PublicKey) bool { return bytes.Equal(a, b) }
