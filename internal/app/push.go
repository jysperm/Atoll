package app

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jysperm/Atoll/internal/webpush"
	"github.com/jysperm/Atoll/internal/wire"
)

// Notifications are pushed to the owner's browsers and apps with Web Push. A
// client brings its own endpoint, at a push service of its choice.

const (
	pushKeyKey    = "push_key"
	pushFilterKey = "push_filter"

	// How long a push service keeps a message for a device that is off.
	pushTTL     = 7 * 24 * time.Hour
	pushTimeout = 15 * time.Second

	// Less than what Web Push allows: Apple's service takes 4 KB in all, in
	// which a relay for an app has to fit the encrypted message as base64.
	maxPushMessage = 2800
	maxPushExcerpt = 600
	maxPushURL     = 1000
	maxEndpoint    = 2048
)

// Whose actions are pushed.
const (
	PushOff       = "off"
	PushFollowing = "following"
	PushEveryone  = "everyone"
)

// PushFilter is the choice for each category of notifications.
type PushFilter map[string]string

const pushOutside = "outside"

var defaultPushFilter = PushFilter{
	"replies":   PushEveryone,
	"reactions": PushFollowing,
	"follows":   PushEveryone,
	"groups":    PushEveryone,
	pushOutside: PushEveryone,
}

var pushCategories = map[string]string{
	"reply": "replies", "quote": "replies", "mention": "replies",
	"reaction": "reactions",
	"follow":   "follows", "moved": "follows",
	"invite": "groups", "join_request": "groups", "member_joined": "groups", "member_left": "groups", "group_joined": "groups",
	"outside_mention": pushOutside,
	kindDraft:         "replies",
}

func (a *App) PushFilter(ctx context.Context) PushFilter {
	filter := maps.Clone(defaultPushFilter)
	json.Unmarshal([]byte(a.setting(ctx, pushFilterKey)), &filter)
	return filter
}

// UpdatePushFilter changes the given categories and leaves the others as they are.
func (a *App) UpdatePushFilter(ctx context.Context, changes PushFilter) error {
	filter := a.PushFilter(ctx)
	for category, choice := range changes {
		if _, ok := defaultPushFilter[category]; !ok {
			return invalid("%q is not a category of notifications", category)
		}
		switch {
		case choice == PushOff, choice == PushEveryone, choice == PushFollowing && category != pushOutside:
			filter[category] = choice
		default:
			return invalid("%q is not a choice for %s", choice, category)
		}
	}
	encoded, err := json.Marshal(filter)
	if err != nil {
		return err
	}
	return a.setSetting(ctx, pushFilterKey, string(encoded))
}

// pushSigner returns the key that push services know this instance by. It is
// not the one that signs requests, as Web Push needs one on another curve.
func (a *App) pushSigner(ctx context.Context) (*webpush.Signer, error) {
	stored := a.setting(ctx, pushKeyKey)
	if stored == "" {
		key, err := webpush.GenerateKey()
		if err != nil {
			return nil, err
		}
		// Another request may have been faster, and its key given out.
		if _, err := a.db.ExecContext(ctx, `INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`,
			pushKeyKey, base64.RawURLEncoding.EncodeToString(key)); err != nil {
			return nil, err
		}
		stored = a.setting(ctx, pushKeyKey)
	}
	key, err := base64.RawURLEncoding.DecodeString(stored)
	if err != nil {
		return nil, err
	}
	return webpush.NewSigner(key)
}

func (a *App) PushPublicKey(ctx context.Context) (string, error) {
	signer, err := a.pushSigner(ctx)
	if err != nil {
		return "", err
	}
	return signer.PublicKey(), nil
}

type PushSubscription struct {
	Endpoint string
	Keys     webpush.Keys
	// What it goes with: the hash of a session or the id of an agent.
	Session string
	Agent   string
}

// SavePushSubscription adds a subscription, or brings one with the same
// endpoint up to date, and returns its id.
func (a *App) SavePushSubscription(ctx context.Context, s PushSubscription) (string, error) {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || len(s.Endpoint) > maxEndpoint ||
		u.Scheme != "https" && !(a.cfg.DebugLocalhost && u.Scheme == "http") {
		return "", invalid("the endpoint must be an https URL")
	}
	if err := s.Keys.Validate(); err != nil {
		return "", invalid("%s", err)
	}
	var id string
	err = a.db.QueryRowContext(ctx, `
		INSERT INTO push_subscriptions (id, endpoint, p256dh, auth, session, agent_id, created_at)
		VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth,
			session = excluded.session, agent_id = excluded.agent_id
		RETURNING id`,
		NewID(12), s.Endpoint, s.Keys.P256dh, s.Keys.Auth, s.Session, s.Agent, a.nowMs()).Scan(&id)
	return id, err
}

func (a *App) DeletePushSubscription(ctx context.Context, id string) error {
	_, err := a.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, id)
	return err
}

// queuePush has a notification pushed to every device, if the owner wants to
// hear of it. One that comes back before the owner has read it is not pushed
// again.
func (a *App) queuePush(ctx context.Context, id int64, kind, actor string) error {
	switch a.PushFilter(ctx)[pushCategories[kind]] {
	case PushOff:
		return nil
	case PushFollowing:
		// The owner asked to join, whoever runs the group.
		if kind != "group_joined" && !a.follows(ctx, actor) {
			return nil
		}
	}
	err := a.tx(ctx, func(tx *sql.Tx) error {
		// Without a device nothing is pushed, so the next one still is.
		res, err := tx.ExecContext(ctx, `
			UPDATE notifications SET pushed_at = ? WHERE id = ? AND pushed_at IS NULL AND EXISTS (SELECT 1 FROM push_subscriptions)`,
			a.nowMs(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO push_queue (subscription_id, notification_id, actor) SELECT id, ?, ? FROM push_subscriptions WHERE true
			ON CONFLICT (subscription_id, notification_id) DO UPDATE SET actor = excluded.actor, attempts = 0, next_attempt_at = 0`, id, actor)
		return err
	})
	wake(a.wakePush)
	return err
}

type pushJob struct {
	id           int64
	notification int64
	actor        string
	attempts     int
	subscription string
	endpoint     string
	keys         webpush.Keys
}

// errGone is a subscription that the push service does not know any more.
var errGone = errors.New("the subscription has ended")

func (a *App) ProcessPush(ctx context.Context) int {
	var jobs []pushJob
	a.each(ctx, `
		SELECT q.id, q.notification_id, q.actor, q.attempts, s.id, s.endpoint, s.p256dh, s.auth
		FROM push_queue q JOIN push_subscriptions s ON s.id = q.subscription_id
		WHERE q.next_attempt_at <= ? ORDER BY q.id LIMIT 50`, []any{a.nowMs()}, func(s scanner) error {
		var j pushJob
		if err := s.Scan(&j.id, &j.notification, &j.actor, &j.attempts, &j.subscription, &j.endpoint, &j.keys.P256dh, &j.keys.Auth); err != nil {
			return err
		}
		jobs = append(jobs, j)
		return nil
	})
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		err := a.sendPush(ctx, j)
		var permanent errPermanent
		switch {
		case errors.Is(err, errGone):
			if err := a.DeletePushSubscription(ctx, j.subscription); err != nil {
				a.log.Warn("removing a push subscription", "error", err)
			}
		case err == nil, errors.As(err, &permanent), j.attempts+1 >= maxDeliveryAttempts:
			if err != nil {
				// Whoever knows the whole endpoint can send to it.
				a.log.Warn("notification not pushed", "service", wire.HostOf(j.endpoint), "error", err)
			}
			a.db.ExecContext(ctx, `DELETE FROM push_queue WHERE id = ?`, j.id)
		default:
			a.db.ExecContext(ctx, `UPDATE push_queue SET attempts = attempts + 1, next_attempt_at = ? WHERE id = ?`,
				a.now().Add(retryDelay(j.attempts+1)).UnixMilli(), j.id)
		}
	}
	return len(jobs)
}

func (a *App) sendPush(ctx context.Context, j pushJob) error {
	message, err := a.pushMessage(ctx, j.notification, j.actor)
	if err != nil || message == nil {
		return err
	}
	body, err := webpush.Encrypt(message, j.keys)
	if err != nil {
		return errPermanent{err}
	}
	signer, err := a.pushSigner(ctx)
	if err != nil {
		return err
	}
	authorization, err := signer.Authorization(j.endpoint, a.cfg.BaseURL(), a.now())
	if err != nil {
		return errPermanent{err}
	}

	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	res, err := a.do(ctx, request{method: http.MethodPost, url: j.endpoint, body: body, contentType: "application/octet-stream", header: http.Header{
		"Authorization":    {authorization},
		"Content-Encoding": {"aes128gcm"},
		"Ttl":              {strconv.Itoa(int(pushTTL.Seconds()))},
		// Phones save power by holding back what is not urgent.
		"Urgency": {"high"},
	}})
	if err != nil {
		// The error of the HTTP client names the endpoint.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		if errors.Is(err, errBlockedAddress) {
			return errPermanent{err}
		}
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusNotFound, res.StatusCode == http.StatusGone:
		return errGone
	}
	reason, _ := io.ReadAll(io.LimitReader(res.Body, 500))
	err = fmt.Errorf("the push service answered %d: %s", res.StatusCode, strings.TrimSpace(string(reason)))
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return err
	}
	return errPermanent{err}
}

// PushMessage is what a device gets. It holds no text to show but what people
// wrote themselves: each client words notifications in the owner's language.
type PushMessage struct {
	ID       int64     `json:"id"`
	Kind     string    `json:"kind"`
	Language string    `json:"language"`
	Actor    PushActor `json:"actor"`
	Icon     string    `json:"icon,omitempty"`
	Emoji    string    `json:"emoji,omitempty"`
	Post     string    `json:"post,omitempty"`
	Target   string    `json:"target,omitempty"`
	URL      string    `json:"url,omitempty"`
	Group    *GroupRef `json:"group,omitempty"`
	MovedTo  string    `json:"moved_to,omitempty"`
	Agents   string    `json:"agents,omitempty"`
	Excerpt  string    `json:"excerpt,omitempty"`
	Warning  string    `json:"warning,omitempty"`
	Unread   int       `json:"unread"`
}

type PushActor struct {
	Domain string `json:"domain"`
	Name   string `json:"name,omitempty"`
}

// pushMessage describes a notification as it is now. It returns nil when
// there is nothing to tell any more: the owner has read it, or what it was
// about is gone.
func (a *App) pushMessage(ctx context.Context, id int64, actor string) ([]byte, error) {
	m := PushMessage{ID: id, Actor: PushActor{Domain: actor}, Language: a.Language(ctx)}
	var source, target, group string
	var read bool
	err := a.db.QueryRowContext(ctx, `SELECT kind, source, target, group_url, read_at IS NOT NULL FROM notifications WHERE id = ?`, id).
		Scan(&m.Kind, &source, &target, &group, &read)
	if errors.Is(err, sql.ErrNoRows) || err == nil && read {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	who := a.person(ctx, actor)
	m.Actor.Name = clip(who.Name, 200)
	m.Unread = a.UnreadNotifications(ctx)

	// What the excerpt is from, which has to be there still.
	from := source
	switch m.Kind {
	case wire.RelReply, wire.RelQuote, wire.RelMention:
		m.Post = source
	case kindDraft:
		m.Post, from = source, ""
		if err := a.db.QueryRowContext(ctx, `SELECT draft FROM agent_answers WHERE item_url = ? AND outcome = ''`, source).Scan(&m.Excerpt); errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		m.Excerpt = oneLine(a.PlainText(ctx, m.Excerpt))
	case wire.RelReaction:
		from = target
		// Without one it was taken back.
		if err := a.db.QueryRowContext(ctx, `SELECT emoji FROM mentions WHERE target = ? AND domain = ? AND rel = 'reaction' ORDER BY id DESC LIMIT 1`,
			target, actor).Scan(&m.Emoji); errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	case "outside_mention":
		from = target
		if len(source) <= maxPushURL {
			m.URL = source
		}
	case "moved":
		if err := a.db.QueryRowContext(ctx, `SELECT moved_to FROM peers WHERE domain = ?`, actor).Scan(&m.MovedTo); err != nil {
			return nil, err
		}
	}
	if _, own := a.localItemID(target); own {
		m.Target = target
	}
	if group != "" {
		m.Group = &GroupRef{URL: group}
		a.db.QueryRowContext(ctx, `SELECT name FROM groups WHERE url = ?`, group).Scan(&m.Group.Name)
		m.Group.Name = clip(m.Group.Name, 200)
	}
	if from != "" {
		posts, err := a.postsByID(MarkdownOnly(ctx), []string{from})
		if err != nil {
			return nil, err
		}
		post := posts[from]
		if post == nil || post.Deleted {
			return nil, nil
		}
		m.Agents = a.statedFor(ctx, post)
		if m.Excerpt = post.Title; m.Excerpt == "" && post.Warning != "" {
			m.Warning = post.Warning
		} else if m.Excerpt == "" {
			m.Excerpt = strings.Join(strings.Fields(a.PlainText(ctx, post.Content)), " ")
		}
	}
	if m.Icon, err = a.pushIcon(ctx, m.Kind, who, group); err != nil {
		a.log.Warn("making the icon of a notification", "error", err)
	}
	return encodePush(m)
}

// pushIcon is empty where the client is to show the mark of Atoll.
func (a *App) pushIcon(ctx context.Context, kind string, who Person, group string) (string, error) {
	switch kind {
	case "outside_mention":
		return "", nil // from a site, not a person
	case "group_joined":
		var icon string
		a.db.QueryRowContext(ctx, `SELECT icon FROM groups WHERE url = ?`, group).Scan(&icon)
		if icon == "" {
			return "", nil
		}
		return a.remoteIcon(ctx, icon, rounded)
	}
	return a.personIcon(ctx, who)
}

// encodePush shortens the excerpt until the message fits: how long it gets
// depends on how much of it JSON has to escape.
func encodePush(m PushMessage) ([]byte, error) {
	whole := m.Excerpt
	for limit := maxPushExcerpt; ; limit /= 2 {
		if m.Excerpt = clip(whole, limit); m.Excerpt != whole && m.Excerpt != "" {
			m.Excerpt += "…"
		}
		encoded, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		if len(encoded) <= maxPushMessage {
			return encoded, nil
		}
		if limit == 0 {
			return nil, errPermanent{errors.New("the notification is too long to push")}
		}
	}
}
