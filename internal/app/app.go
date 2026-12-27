// Package app is an Atoll instance's logic: the owner's content, what is
// served to whom, and the exchange with other instances.
package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jysperm/Atoll/internal/config"
	"github.com/jysperm/Atoll/internal/discovery"
	"github.com/jysperm/Atoll/internal/httpsig"
)

type App struct {
	cfg  *config.Config
	db   *sql.DB
	http *http.Client
	log  *slog.Logger
	now  func() time.Time

	keyMu sync.RWMutex
	key   *httpsig.Key

	// Each background worker has a channel that wakes it before its next tick.
	wakeSync, wakeOutbox, wakeInbox, wakePush chan struct{}

	// refreshing collapses concurrent refreshes of the same peer or group.
	refreshMu  sync.Mutex
	refreshing map[string]time.Time

	// asked holds when each item was last asked for; see claim.
	askedMu sync.Mutex
	asked   map[string]time.Time
	// denied holds the items that someone else's instance lists and that were
	// not confirmed when last asked for; see checkListed.
	denied map[string]denial

	// discovery is nil while the owner has it turned off.
	discoveryMu       sync.Mutex
	discovery         *runningDiscovery
	wakeDiscovery     chan struct{}
	discoveryNetworks []*discovery.Network
	discoveryModel    discovery.Embedder

	// thumbnailMu lets one thumbnail be made at a time: a photo takes up a
	// lot of memory once decoded.
	thumbnailMu sync.Mutex

	version string
	// latest is the version of the latest release, once known.
	latest atomic.Value

	// What a request leaves running; Close ends it. See refreshInBackground.
	background       sync.WaitGroup
	backgroundCtx    context.Context
	cancelBackground context.CancelFunc
}

type Options struct {
	// Transport replaces the network, for tests.
	Transport http.RoundTripper
	Logger    *slog.Logger
	Now       func() time.Time
	// Version replaces that of the build, for tests.
	Version string
	// DiscoveryModel and DiscoveryNetworks replace those of the release, for tests.
	DiscoveryModel    discovery.Embedder
	DiscoveryNetworks []*discovery.Network
}

// Error is a failure the caller caused, safe to show to them.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	ErrNotFound  = &Error{Status: http.StatusNotFound, Message: "not found"}
	ErrForbidden = &Error{Status: http.StatusForbidden, Message: "not allowed"}
)

func invalid(format string, args ...any) error {
	return &Error{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, args...)}
}

func Open(cfg *config.Config, opts Options) (*App, error) {
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "media"), 0o700); err != nil {
		return nil, err
	}
	// _txlock=immediate makes write transactions take the write lock up
	// front, so they wait for each other instead of failing midway.
	path := filepath.Join(cfg.DataDir, "atoll.db")
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)

	a := &App{
		cfg:            cfg,
		db:             db,
		log:            opts.Logger,
		now:            opts.Now,
		wakeSync:       make(chan struct{}, 1),
		wakeOutbox:     make(chan struct{}, 1),
		wakeInbox:      make(chan struct{}, 1),
		wakePush:       make(chan struct{}, 1),
		wakeDiscovery:  make(chan struct{}, 1),
		discoveryModel: opts.DiscoveryModel, discoveryNetworks: opts.DiscoveryNetworks,
		refreshing: map[string]time.Time{},
		asked:      map[string]time.Time{},
		denied:     map[string]denial{},
	}
	a.backgroundCtx, a.cancelBackground = context.WithCancel(context.Background())
	if a.log == nil {
		a.log = slog.Default()
	}
	if a.now == nil {
		a.now = time.Now
	}
	if a.version = opts.Version; a.version == "" {
		a.version = BuildVersion()
	}
	a.http = newHTTPClient(cfg, opts.Transport)

	ctx := context.Background()
	if err := migrate(ctx, db, path); err != nil {
		db.Close()
		return nil, err
	}
	if err := a.loadKey(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if a.setting(ctx, discoveryKey) != "" {
		// Nothing else depends on the index, so a damaged one stops nothing.
		if err := a.startDiscovery(ctx); err != nil {
			a.log.Error("starting discovery", "error", err)
		}
	}
	return a, nil
}

func (a *App) Close() error {
	a.cancelBackground()
	a.background.Wait()
	a.stopDiscovery()
	return a.db.Close()
}

func (a *App) Config() *config.Config { return a.cfg }

// DB exposes the database to the server package, which keeps its own tables
// (sessions, tokens, passkeys) in it.
func (a *App) DB() *sql.DB { return a.db }

func (a *App) Domain() string { return a.cfg.Domain }

func (a *App) Now() time.Time { return a.now() }

func (a *App) nowMs() int64 { return a.now().UnixMilli() }

func (a *App) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (a *App) setting(ctx context.Context, key string) string {
	var v string
	a.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v
}

func (a *App) setSetting(ctx context.Context, key, value string) error {
	_, err := a.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Setting and SetSetting let the server package keep small values of its own.
func (a *App) Setting(ctx context.Context, key string) string { return a.setting(ctx, key) }

func (a *App) SetSetting(ctx context.Context, key, value string) error {
	return a.setSetting(ctx, key, value)
}

// languageTag is the form of the tags that web/src/lib/i18n.ts has. Which
// languages there are is known only there.
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)

const languageKey = "language"

// Language is the language of the interface.
func (a *App) Language(ctx context.Context) string {
	if tag := a.setting(ctx, languageKey); languageTag.MatchString(tag) {
		return tag
	}
	return "en"
}

func (a *App) SetLanguage(ctx context.Context, tag string) error {
	if !languageTag.MatchString(tag) {
		return invalid("language must be a tag such as en or zh-CN")
	}
	return a.setSetting(ctx, languageKey, tag)
}

const idAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// NewID returns a random identifier of n characters, safe in URLs.
func NewID(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	for i, b := range buf {
		buf[i] = idAlphabet[int(b)%len(idAlphabet)]
	}
	return string(buf)
}

// --- URLs ---

func (a *App) BaseURL() string { return a.cfg.BaseURL() }

func (a *App) HomeURL() string { return a.cfg.BaseURL() + "/" }

func (a *App) itemURL(localID string) string { return a.itemURLAt(a.cfg.Domain, localID) }

// itemURLAt is the URL of an item of any instance: the protocol fixes the path.
func (a *App) itemURLAt(domain, id string) string { return a.origin(domain) + "/posts/" + id }

var itemIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// remoteItemID is the opposite of itemURLAt.
func (a *App) remoteItemID(domain, itemURL string) (string, bool) {
	id, ok := strings.CutPrefix(itemURL, a.itemURLAt(domain, ""))
	return id, ok && itemIDPattern.MatchString(id)
}

func (a *App) groupURL(slug string) string { return a.cfg.BaseURL() + "/groups/" + slug }

func (a *App) collectionURLAt(domain, id string) string {
	return a.origin(domain) + "/collections/" + id
}

func (a *App) mediaURL(id, ext string) string { return a.cfg.BaseURL() + "/media/" + id + "." + ext }

func (a *App) origin(domain string) string { return a.cfg.Scheme() + "://" + domain }

func (a *App) homeOf(domain string) string { return a.origin(domain) + "/" }

func (a *App) localItemID(id string) (string, bool) {
	return a.remoteItemID(a.cfg.Domain, id)
}

func (a *App) isSelf(domain string) bool { return domain == a.cfg.Domain }

// hostOf is the domain a URL belongs to, or "" when the URL does not use the
// scheme instances talk over.
func (a *App) hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != a.cfg.Scheme() {
		return ""
	}
	return strings.ToLower(u.Host)
}

func (a *App) domainOfHome(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != a.cfg.Scheme() || u.Host == "" {
		return "", false
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return "", false
	}
	return strings.ToLower(u.Host), true
}

var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var localDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:\d{1,5})?$`)

// NormalizeDomain accepts the ways people write a domain ("alice.example",
// "@alice.example", "https://alice.example/") and returns the bare domain.
func (a *App) NormalizeDomain(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "@")
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	pattern := domainPattern
	if a.cfg.DebugLocalhost {
		pattern = localDomainPattern
	}
	if !pattern.MatchString(s) {
		return "", invalid("%q is not a domain", s)
	}
	return s, nil
}

// --- Signing keys ---

func (a *App) loadKey(ctx context.Context) error {
	var priv []byte
	err := a.db.QueryRowContext(ctx,
		`SELECT private_key FROM signing_keys WHERE retired_at IS NULL ORDER BY created_at DESC LIMIT 1`).Scan(&priv)
	if errors.Is(err, sql.ErrNoRows) {
		return a.RotateKey(ctx)
	}
	if err != nil {
		return err
	}
	a.keyMu.Lock()
	a.key = httpsig.KeyFromPrivate(ed25519.PrivateKey(priv))
	a.keyMu.Unlock()
	return nil
}

// RotateKey starts signing with a new key. The previous key stays published
// for a day so requests already in flight still verify.
func (a *App) RotateKey(ctx context.Context) error {
	key, err := httpsig.GenerateKey()
	if err != nil {
		return err
	}
	now := a.nowMs()
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE signing_keys SET retired_at = ? WHERE retired_at IS NULL`, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO signing_keys (kid, private_key, created_at) VALUES (?, ?, ?)`,
			key.ID, []byte(key.Private), now)
		return err
	})
	if err != nil {
		return err
	}
	a.keyMu.Lock()
	a.key = key
	a.keyMu.Unlock()
	return nil
}

func (a *App) signingKey() *httpsig.Key {
	a.keyMu.RLock()
	defer a.keyMu.RUnlock()
	return a.key
}

func (a *App) KeyDirectory(ctx context.Context) (*httpsig.JWKS, error) {
	rows, err := a.db.QueryContext(ctx,
		`SELECT private_key FROM signing_keys WHERE retired_at IS NULL OR retired_at > ? ORDER BY created_at DESC`,
		a.now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := &httpsig.JWKS{Keys: []httpsig.JWK{}}
	for rows.Next() {
		var priv []byte
		if err := rows.Scan(&priv); err != nil {
			return nil, err
		}
		set.Keys = append(set.Keys, httpsig.PublicJWK(ed25519.PrivateKey(priv).Public().(ed25519.PublicKey)))
	}
	return set, rows.Err()
}

func (a *App) keyDirectoryURL() string {
	return a.cfg.BaseURL() + "/.well-known/http-message-signatures-directory"
}

func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
