package httpsig

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const agent = "https://alice.example/.well-known/http-message-signatures-directory"

func signed(t *testing.T, key *Key, method, target string, body []byte, at time.Time) *http.Request {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	Sign(req, body, key, agent, at)
	return req
}

func TestRoundTrip(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	target := "https://bob.example/atoll/feed?since=2026-12-12T09%3A30%3A00Z&group=https%3A%2F%2Fcarol.example%2Fg%2Fx"

	req := signed(t, key, "GET", target, nil, now)
	sig, err := Parse(req, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sig.KeyID != key.ID {
		t.Fatalf("keyid = %q, want %q", sig.KeyID, key.ID)
	}
	domain, err := sig.SignerDomain("https", "/.well-known/http-message-signatures-directory")
	if err != nil || domain != "alice.example" {
		t.Fatalf("signer = %q, %v", domain, err)
	}
	if err := sig.Verify(key.Public, now); err != nil {
		t.Fatal(err)
	}

	jwks := JWKS{Keys: []JWK{PublicJWK(key.Public)}}
	if pub, ok := jwks.Find(sig.KeyID); !ok || !Equal(pub, key.Public) {
		t.Fatal("key not found in its own JWKS")
	}
}

func TestBodyIsCovered(t *testing.T) {
	key, _ := GenerateKey()
	now := time.Now()
	target := "https://bob.example/atoll/webmention"
	body := []byte("source=a&target=b")

	req := signed(t, key, "POST", target, body, now)
	sig, err := Parse(req, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if err := sig.Verify(key.Public, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(req, target, []byte("source=a&target=evil")); err == nil {
		t.Fatal("a changed body must be rejected")
	}
}

func TestRejections(t *testing.T) {
	key, _ := GenerateKey()
	other, _ := GenerateKey()
	now := time.Now()
	target := "https://bob.example/atoll/feed"

	t.Run("unsigned", func(t *testing.T) {
		req := httptest.NewRequest("GET", target, nil)
		if _, err := Parse(req, target, nil); err != ErrNoSignature {
			t.Fatalf("err = %v, want ErrNoSignature", err)
		}
	})
	t.Run("wrong key", func(t *testing.T) {
		sig, _ := Parse(signed(t, key, "GET", target, nil, now), target, nil)
		if sig.Verify(other.Public, now) == nil {
			t.Fatal("verified with the wrong key")
		}
	})
	t.Run("different url", func(t *testing.T) {
		sig, err := Parse(signed(t, key, "GET", target, nil, now), target+"?group=x", nil)
		if err == nil && sig.Verify(key.Public, now) == nil {
			t.Fatal("verified for a URL that was not signed")
		}
	})
	t.Run("different method", func(t *testing.T) {
		req := signed(t, key, "GET", target, nil, now)
		req.Method = "POST"
		sig, err := Parse(req, target, nil)
		if err == nil && sig.Verify(key.Public, now) == nil {
			t.Fatal("verified for a method that was not signed")
		}
	})
	t.Run("expired", func(t *testing.T) {
		sig, _ := Parse(signed(t, key, "GET", target, nil, now.Add(-time.Hour)), target, nil)
		if sig.Verify(key.Public, now) == nil {
			t.Fatal("verified an expired signature")
		}
	})
	t.Run("from the future", func(t *testing.T) {
		sig, _ := Parse(signed(t, key, "GET", target, nil, now.Add(time.Hour)), target, nil)
		if sig.Verify(key.Public, now) == nil {
			t.Fatal("verified a signature created in the future")
		}
	})
	t.Run("swapped agent", func(t *testing.T) {
		req := signed(t, key, "GET", target, nil, now)
		req.Header.Set("Signature-Agent", strings.Replace(req.Header.Get("Signature-Agent"), "alice", "mallory", 1))
		sig, err := Parse(req, target, nil)
		if err == nil && sig.Verify(key.Public, now) == nil {
			t.Fatal("verified with a Signature-Agent that was not signed")
		}
	})
	t.Run("agent is not a key directory", func(t *testing.T) {
		req := httptest.NewRequest("GET", target, nil)
		Sign(req, nil, key, "https://alice.example/some/page", now)
		sig, err := Parse(req, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sig.SignerDomain("https", "/.well-known/http-message-signatures-directory"); err == nil {
			t.Fatal("accepted an arbitrary path as a key directory")
		}
	})
}
