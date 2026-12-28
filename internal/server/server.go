// Package server is an instance's HTTP surface: the protocol endpoints other
// instances call, the API and MCP endpoint the owner's clients call, and the
// website.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/jysperm/Atoll/internal/api"
	"github.com/jysperm/Atoll/internal/app"
	"github.com/jysperm/Atoll/internal/config"
)

type Server struct {
	app    *app.App
	cfg    *config.Config
	ops    *api.Registry
	log    *slog.Logger
	wa     *webauthn.WebAuthn
	mcp    http.Handler
	static fs.FS
	index  string

	limits limiter
	// ceremonies holds passkey challenges between the two steps of a
	// registration or login.
	ceremonies sync.Map
}

// New builds the server. static is the built web interface; it may be nil,
// in which case only the protocol, the API and MCP are served.
func New(a *app.App, static fs.FS, log *slog.Logger) (*Server, error) {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{app: a, cfg: a.Config(), ops: api.New(a), log: log, static: static}
	s.limits.windows = map[string]*window{}

	wa, err := webauthn.New(&webauthn.Config{
		RPID:          s.cfg.Hostname(),
		RPDisplayName: s.cfg.Domain,
		RPOrigins:     []string{s.cfg.BaseURL()},
	})
	if err != nil {
		return nil, err
	}
	s.wa = wa
	s.mcp = s.newMCPHandler()

	if static != nil {
		if data, err := fs.ReadFile(static, "index.html"); err == nil {
			s.index = string(data)
		}
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// The protocol between instances.
	mux.HandleFunc("GET /.well-known/atoll", s.handleInstance)
	mux.HandleFunc("GET /.well-known/http-message-signatures-directory", s.handleKeys)
	mux.HandleFunc("GET /feed.json", s.handleFeed)
	mux.HandleFunc("GET /followers.json", s.handleFollows(app.ListFollowers))
	mux.HandleFunc("GET /following.json", s.handleFollows(app.ListFollowing))
	mux.HandleFunc("GET /profile.json", s.handleProfile)
	mux.HandleFunc("GET /posts/{id}", s.pageOrData(s.handleItem))
	mux.HandleFunc("GET /groups.json", s.handleGroups)
	mux.HandleFunc("GET /groups/{id}", s.pageOrData(s.handleGroup))
	mux.HandleFunc("GET /collections.json", s.handleCollections)
	mux.HandleFunc("GET /collections/{id}", s.pageOrData(s.handleCollection))
	mux.HandleFunc("POST /webmention", s.handleWebmention)
	mux.HandleFunc("GET /media/{name}", s.handleMedia)
	mux.HandleFunc("GET /media/icons/{name}", s.handleIcon)

	mux.HandleFunc("/discovery/", s.handleDiscovery)

	// The owner's clients.
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("PUT /api/language", s.owner(s.handleLanguageSet))
	mux.HandleFunc("POST /api/auth/register/begin", s.handleRegisterBegin)
	mux.HandleFunc("POST /api/auth/register/finish", s.handleRegisterFinish)
	mux.HandleFunc("POST /api/auth/login/begin", s.handleLoginBegin)
	mux.HandleFunc("POST /api/auth/login/finish", s.handleLoginFinish)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/auth/debug-login", s.handleDebugLogin)
	mux.HandleFunc("GET /api/auth/credentials", s.owner(s.handleCredentials))
	mux.HandleFunc("POST /api/auth/tokens", s.owner(s.handleTokenCreate))
	mux.HandleFunc("DELETE /api/auth/agents/{id}", s.owner(s.handleAgentDelete))
	mux.HandleFunc("GET /api/oauth/request", s.owner(s.handleOAuthRequest))
	mux.HandleFunc("POST /api/oauth/authorize", s.owner(s.handleOAuthAuthorize))
	mux.HandleFunc("POST /api/oauth/pending", s.handleOAuthPending)
	mux.HandleFunc("POST /api/oauth/pending/check", s.handleOAuthPendingCheck)
	mux.HandleFunc("DELETE /api/auth/passkeys/{id}", s.owner(s.handlePasskeyDelete))
	mux.HandleFunc("POST /api/upload", s.owner(s.handleUpload))
	mux.HandleFunc("GET /api/push", s.owner(s.handlePush))
	mux.HandleFunc("PUT /api/push", s.owner(s.handlePushUpdate))
	mux.HandleFunc("POST /api/push/subscriptions", s.handlePushSubscribe)
	mux.HandleFunc("DELETE /api/push/subscriptions/{id}", s.owner(s.handlePushUnsubscribe))
	mux.HandleFunc("POST /api/{op}", s.handleOp)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})

	// MCP, and the OAuth endpoints MCP clients use to get a token.
	mux.Handle("/mcp", s.mcp)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.handleResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", s.handleResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.handleAuthServerMetadata)
	mux.HandleFunc("POST /oauth/register", s.handleOAuthRegister)
	mux.HandleFunc("POST /oauth/token", s.handleOAuthToken)
	mux.HandleFunc("OPTIONS /oauth/", s.handleCORSPreflight)
	mux.HandleFunc("OPTIONS /.well-known/", s.handleCORSPreflight)

	// The website.
	mux.HandleFunc("GET /assets/manifest.webmanifest", s.handleManifest)
	mux.HandleFunc("/", s.handlePage)

	// Browsers refuse cross-site requests that carry the owner's cookie
	// unless they pass this check, which is what protects the API from CSRF.
	csrf := http.NewCrossOriginProtection()
	return s.recoverer(s.securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if err := csrf.Check(r); err != nil {
				writeError(w, http.StatusForbidden, "cross-site request refused")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})))
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				s.log.Error("panic serving request", "path", r.URL.Path, "panic", v)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if !s.cfg.DebugLocalhost {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP is the address a request came from. Behind a reverse proxy that
// is the last address the proxy added; nothing else in the header can be trusted.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.Listen != "" && !s.cfg.DebugLocalhost {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// fail answers with an error. Mistakes of the caller are reported as they
// are; anything else is logged and hidden.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var appErr *app.Error
	switch {
	case errors.As(err, &appErr):
		writeError(w, appErr.Status, appErr.Message)
	case api.IsInputError(err):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		// The client left; there is nobody to answer.
	default:
		s.log.Error("request failed", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// limiter counts requests per key in fixed windows. It is deliberately
// simple: its job is to stop floods, not to meter fairly.
type limiter struct {
	mu      sync.Mutex
	windows map[string]*window
	swept   time.Time
}

type window struct {
	count int
	reset time.Time
}

func (l *limiter) allow(key string, max int, per time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > time.Minute {
		for k, w := range l.windows {
			if now.After(w.reset) {
				delete(l.windows, k)
			}
		}
		l.swept = now
	}
	w := l.windows[key]
	if w == nil || now.After(w.reset) {
		w = &window{reset: now.Add(per)}
		l.windows[key] = w
	}
	w.count++
	return w.count <= max
}

func (s *Server) limit(w http.ResponseWriter, r *http.Request, kind string, max int) bool {
	if s.limits.allow(kind+"|"+s.clientIP(r), max, time.Minute) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "too many requests")
	return false
}
