// Package webpush prepares messages for push services: the encryption that
// keeps their content from the service (RFC 8291), and the signature that
// tells it who is sending (VAPID, RFC 8292).
package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"
)

const (
	// Push services need not take a body of more than 4096 bytes (RFC 8030),
	// 103 of which the encryption adds.
	maxBody    = 4096
	MaxMessage = maxBody - headerSize - 1 - 16

	saltSize   = 16
	pointSize  = 65
	headerSize = saltSize + 4 + 1 + pointSize
	authSize   = 16

	// Push services refuse signatures valid for more than a day.
	tokenLifetime = 12 * time.Hour
)

// Keys are the public key and the secret of a subscription.
type Keys struct {
	P256dh []byte
	Auth   []byte
}

func (k Keys) Validate() error {
	if len(k.Auth) != authSize {
		return fmt.Errorf("auth must be %d bytes", authSize)
	}
	if _, err := ecdh.P256().NewPublicKey(k.P256dh); err != nil {
		return errors.New("p256dh is not a public key on the curve P-256")
	}
	return nil
}

// Encrypt returns the body of a request to a push service. Its
// Content-Encoding is aes128gcm.
func Encrypt(message []byte, to Keys) ([]byte, error) {
	sender, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encrypt(message, to, sender, salt)
}

func encrypt(message []byte, to Keys, sender *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(message) > MaxMessage {
		return nil, errors.New("the message is too long")
	}
	if err := to.Validate(); err != nil {
		return nil, err
	}
	receiver, err := ecdh.P256().NewPublicKey(to.P256dh)
	if err != nil {
		return nil, err
	}
	shared, err := sender.ECDH(receiver)
	if err != nil {
		return nil, err
	}
	from := sender.PublicKey().Bytes()
	secret, err := hkdf.Key(sha256.New, shared, to.Auth, "WebPush: info\x00"+string(to.P256dh)+string(from), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	body := make([]byte, 0, headerSize+len(message)+1+gcm.Overhead())
	body = append(body, salt...)
	body = binary.BigEndian.AppendUint32(body, maxBody) // the size of a record; there is only one
	body = append(body, pointSize)
	body = append(body, from...)
	// 2 marks the last record.
	return gcm.Seal(body, nonce, append(append([]byte{}, message...), 2), nil), nil
}

// Signer is the key a sender is known by. A subscription is bound to it, so
// it has to stay the same.
type Signer struct {
	key    *ecdsa.PrivateKey
	public string
}

func NewSigner(private []byte) (*Signer, error) {
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), private)
	if err != nil {
		return nil, err
	}
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &Signer{key: key, public: base64.RawURLEncoding.EncodeToString(public)}, nil
}

// GenerateKey returns a new private key for NewSigner.
func GenerateKey() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return key.Bytes()
}

// PublicKey is what browsers call applicationServerKey, in base64url.
func (s *Signer) PublicKey() string { return s.public }

// Authorization is the header for a request to an endpoint. contact is a URL
// at which the push service can find who is responsible.
func (s *Signer) Authorization(endpoint, contact string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(tokenLifetime).Unix(),
		"sub": contact,
	})
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	token := encode([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + encode(claims)
	hash := sha256.Sum256([]byte(token))
	r, sig, err := ecdsa.Sign(rand.Reader, s.key, hash[:])
	if err != nil {
		return "", err
	}
	raw := make([]byte, 64)
	r.FillBytes(raw[:32])
	sig.FillBytes(raw[32:])
	return "vapid t=" + token + "." + encode(raw) + ", k=" + s.public, nil
}
