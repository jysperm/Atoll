package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/app"
)

// Connecting agents from the server's command line (atoll mcp ...), for
// whoever can run atoll there and so is the owner already: an agent setting
// up the instance, or an owner without a passkey at hand. create-token works
// without a browser; approve answers an app's OAuth request, which shows a
// code on the consent page when nobody is signed in there.
//
// The command runs as a process of its own beside the server, so a waiting
// request lives in the database. It is kept in settings, as the setup link
// is, since it lasts minutes and needs no table of its own.

const (
	pendingLifetime = 30 * time.Minute
	pendingPrefix   = "oauth_pending_"
	// Anyone can make a request wait; this bounds what they can store.
	maxPending = 20
)

type pendingRequest struct {
	Query string `json:"query"`
	// Only the consent page that made the request may collect the answer.
	PollHash string `json:"poll"`
	Expires  int64  `json:"expires"`
	// Set once approved: where the consent page sends the browser.
	Redirect string `json:"redirect,omitempty"`
}

// normalizeCode reads a code as typed, forgiving case, separators and the
// letters left out of the alphabet for looking like digits.
func normalizeCode(code string) string {
	return strings.NewReplacer("-", "", " ", "", "o", "0", "i", "1", "l", "1").Replace(strings.ToLower(strings.TrimSpace(code)))
}

func displayCode(code string) string { return strings.ToUpper(code[:4] + "-" + code[4:]) }

func (s *Server) pending(ctx context.Context, code string) (*pendingRequest, bool) {
	var p pendingRequest
	raw := s.app.Setting(ctx, pendingPrefix+code)
	if raw == "" || json.Unmarshal([]byte(raw), &p) != nil || s.app.Now().UnixMilli() > p.Expires {
		return nil, false
	}
	return &p, true
}

func (s *Server) savePending(ctx context.Context, code string, p *pendingRequest) error {
	raw, _ := json.Marshal(p)
	return s.app.SetSetting(ctx, pendingPrefix+code, string(raw))
}

// handleOAuthPending lets the consent page, with nobody signed in, make a
// request wait for approval from the command line.
func (s *Server) handleOAuthPending(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "oauth-pending", 10) {
		return
	}
	var in struct {
		Query string `json:"query"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request")
		return
	}
	ctx := r.Context()
	req, err := s.parseAuthRequest(ctx, in.Query)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	db := s.app.DB()
	now := s.app.Now()
	db.ExecContext(ctx, `DELETE FROM settings WHERE key LIKE ? ESCAPE '\' AND json_extract(value, '$.expires') < ?`,
		`oauth\_pending\_%`, now.UnixMilli())
	var waiting int
	db.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE key LIKE ? ESCAPE '\'`, `oauth\_pending\_%`).Scan(&waiting)
	if waiting >= maxPending {
		writeError(w, http.StatusTooManyRequests, "too many requests are waiting; try again in a few minutes")
		return
	}
	code, poll := app.NewID(8), randomToken(24)
	err = s.savePending(ctx, code, &pendingRequest{Query: in.Query, PollHash: hashToken(poll), Expires: now.Add(pendingLifetime).UnixMilli()})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := describeRequest(req)
	out["code"], out["poll"], out["expires_in"] = displayCode(code), poll, int(pendingLifetime.Seconds())
	writeJSON(w, http.StatusOK, out)
}

// handleOAuthPendingCheck tells the consent page whether its request has been
// approved, and if so where to send the browser.
func (s *Server) handleOAuthPendingCheck(w http.ResponseWriter, r *http.Request) {
	if !s.limit(w, r, "oauth-pending-check", 120) {
		return
	}
	var in struct {
		Code string `json:"code"`
		Poll string `json:"poll"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request")
		return
	}
	ctx := r.Context()
	code := normalizeCode(in.Code)
	p, ok := s.pending(ctx, code)
	if !ok || subtle.ConstantTimeCompare([]byte(hashToken(in.Poll)), []byte(p.PollHash)) != 1 {
		writeError(w, http.StatusNotFound, "this code has expired")
		return
	}
	if p.Redirect == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"waiting": true})
		return
	}
	s.app.DB().ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, pendingPrefix+code)
	writeJSON(w, http.StatusOK, map[string]string{"redirect": p.Redirect})
}

// ApproveRequest approves the request waiting under a code from the consent
// page. It returns who asked, and where the browser goes back to.
func (s *Server) ApproveRequest(ctx context.Context, code string) (name, redirect string, err error) {
	code = normalizeCode(code)
	p, ok := s.pending(ctx, code)
	if !ok {
		return "", "", errors.New("no request is waiting with this code. Codes work for 30 minutes; for a new one, start again from the app")
	}
	if p.Redirect != "" {
		return "", "", errors.New("this request has already been approved")
	}
	req, err := s.parseAuthRequest(ctx, p.Query)
	if err != nil {
		return "", "", err
	}
	if p.Redirect, err = s.decide(ctx, req, true); err != nil {
		return "", "", err
	}
	if err := s.savePending(ctx, code, p); err != nil {
		return "", "", err
	}
	about := describeRequest(req)
	return about["name"].(string), about["redirect"].(string), nil
}

// NewAgentToken connects an agent with a token of its own, as "Connect with a
// key" in Settings does.
func (s *Server) NewAgentToken(ctx context.Context, name string) (AgentToken, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Agent"
	}
	_, token, err := s.addAgent(ctx, clipString(name, 100), "")
	return AgentToken{Name: name, Token: token, MCPURL: s.mcpURL(), APIURL: s.cfg.BaseURL() + "/api/"}, err
}

type AgentToken struct {
	Name   string `json:"name"`
	Token  string `json:"token"`
	MCPURL string `json:"mcp_url"`
	APIURL string `json:"api_url"`
}
