package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// migrations are applied in order, each exactly once. Never edit one that has
// shipped; append a new one.
var migrations = []string{`
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE signing_keys (
  kid         TEXT PRIMARY KEY,
  private_key BLOB NOT NULL,
  created_at  INTEGER NOT NULL,
  -- A retired key stays published for a while so signatures in flight still verify.
  retired_at  INTEGER
);

CREATE TABLE media (
  id         TEXT PRIMARY KEY,
  ext        TEXT NOT NULL,
  mime       TEXT NOT NULL,
  size       INTEGER NOT NULL,
  width      INTEGER NOT NULL DEFAULT 0,
  height     INTEGER NOT NULL DEFAULT 0,
  alt        TEXT NOT NULL DEFAULT '',
  -- Avatars and group icons are public whatever items they appear in.
  public     INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

-- Content published by this instance's owner.
CREATE TABLE items (
  id             TEXT PRIMARY KEY,
  type           TEXT NOT NULL DEFAULT 'note',
  title          TEXT NOT NULL DEFAULT '',
  -- Markdown, as written. HTML is rendered from it whenever it is shown.
  content        TEXT NOT NULL DEFAULT '',
  audience       TEXT NOT NULL DEFAULT 'public',
  audience_group TEXT NOT NULL DEFAULT '',
  group_url      TEXT NOT NULL DEFAULT '',
  -- Not listed: reactions and items that only carry a follow, join and the like.
  listed         INTEGER NOT NULL DEFAULT 1,
  -- Reactions only: whether anyone but the author of the target may know.
  disclosed      INTEGER NOT NULL DEFAULT 0,
  published_at   INTEGER NOT NULL,
  modified_at    INTEGER NOT NULL,
  deleted_at     INTEGER,
  -- When the item last changed here. Unlike published_at and modified_at,
  -- which imported history sets to the past, it answers "what is new since".
  changed_at     INTEGER NOT NULL,
  -- When the list of replies and reactions others can see last changed.
  replies_changed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX items_changed ON items (changed_at);
CREATE INDEX items_replies_changed ON items (replies_changed_at);
CREATE INDEX items_published ON items (published_at DESC);
CREATE INDEX items_group ON items (group_url, published_at DESC);

CREATE TABLE item_audience (
  item_id TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
  domain  TEXT NOT NULL,
  PRIMARY KEY (item_id, domain)
);

CREATE TABLE item_refs (
  item_id TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
  rel     TEXT NOT NULL,
  url     TEXT NOT NULL,
  PRIMARY KEY (item_id, rel, url)
);
CREATE INDEX item_refs_url ON item_refs (url, rel);

CREATE TABLE item_media (
  item_id  TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
  media_id TEXT NOT NULL REFERENCES media (id),
  position INTEGER NOT NULL,
  PRIMARY KEY (item_id, media_id)
);

CREATE TABLE follows (
  domain     TEXT PRIMARY KEY,
  -- Without an item that says so: neither told to them nor counted.
  silent     INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE followers (
  domain      TEXT PRIMARY KEY,
  -- The URL of the item, on their domain, that says so.
  source      TEXT NOT NULL,
  followed_at INTEGER NOT NULL
);

-- What this instance knows about other domains.
CREATE TABLE peers (
  domain          TEXT PRIMARY KEY,
  atoll           INTEGER NOT NULL DEFAULT 0,
  name            TEXT NOT NULL DEFAULT '',
  summary         TEXT NOT NULL DEFAULT '',
  avatar          TEXT NOT NULL DEFAULT '',
  redirect_to     TEXT NOT NULL DEFAULT '',
  -- Only once that domain has confirmed it.
  moved_to        TEXT NOT NULL DEFAULT '',
  doc_fetched_at  INTEGER NOT NULL DEFAULT 0,
  keys            TEXT NOT NULL DEFAULT '',
  keys_fetched_at INTEGER NOT NULL DEFAULT 0
);

-- One row per feed this instance pulls: a followed person (group_url = ''),
-- or one member of a group the owner is in.
CREATE TABLE sources (
  id              INTEGER PRIMARY KEY,
  domain          TEXT NOT NULL,
  group_url       TEXT NOT NULL DEFAULT '',
  next_fetch_at   INTEGER NOT NULL DEFAULT 0,
  -- When the last successful pull started; 0 before the first.
  last_fetched_at INTEGER NOT NULL DEFAULT 0,
  failures        INTEGER NOT NULL DEFAULT 0,
  last_error      TEXT NOT NULL DEFAULT '',
  UNIQUE (domain, group_url)
);

-- Copies of other people's content.
CREATE TABLE remote_items (
  id           TEXT PRIMARY KEY, -- the item's URL
  domain       TEXT NOT NULL,
  type         TEXT NOT NULL DEFAULT 'note',
  title        TEXT NOT NULL DEFAULT '',
  content      TEXT NOT NULL DEFAULT '',
  attachments  TEXT NOT NULL DEFAULT '[]',
  refs         TEXT NOT NULL DEFAULT '[]',
  visibility   TEXT NOT NULL DEFAULT 'public',
  group_url    TEXT NOT NULL DEFAULT '',
  listed       INTEGER NOT NULL DEFAULT 1,
  disclosed    INTEGER NOT NULL DEFAULT 0,
  -- Arrived through a followed feed or a joined group, as opposed to being
  -- fetched to show a thread.
  in_timeline  INTEGER NOT NULL DEFAULT 0,
  deleted      INTEGER NOT NULL DEFAULT 0,
  published_at INTEGER NOT NULL DEFAULT 0,
  modified_at  INTEGER NOT NULL DEFAULT 0,
  fetched_at   INTEGER NOT NULL,
  -- The replies and reactions its author's instance last listed, as JSON.
  replies      TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX remote_items_timeline ON remote_items (in_timeline, published_at DESC);
CREATE INDEX remote_items_group ON remote_items (group_url, published_at DESC);
CREATE INDEX remote_items_domain ON remote_items (domain);

CREATE TABLE remote_refs (
  item_id TEXT NOT NULL REFERENCES remote_items (id) ON DELETE CASCADE,
  rel     TEXT NOT NULL,
  url     TEXT NOT NULL,
  PRIMARY KEY (item_id, rel, url)
);
CREATE INDEX remote_refs_url ON remote_refs (url, rel);

-- Groups the owner runs (mine = 1) and groups the owner has been invited to,
-- has asked to join, or is a member of.
CREATE TABLE groups (
  url            TEXT PRIMARY KEY,
  owner          TEXT NOT NULL,
  mine           INTEGER NOT NULL DEFAULT 0,
  slug           TEXT NOT NULL DEFAULT '',
  name           TEXT NOT NULL DEFAULT '',
  summary        TEXT NOT NULL DEFAULT '',
  icon           TEXT NOT NULL DEFAULT '',
  visibility     TEXT NOT NULL DEFAULT 'private',
  join_mode      TEXT NOT NULL DEFAULT 'invite',
  members_public INTEGER NOT NULL DEFAULT 0,
  -- The owner's relation to the group: invited, requested, active, left, removed.
  status         TEXT NOT NULL DEFAULT '',
  fetched_at     INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL
);

-- For groups the owner runs this is the authoritative list, including
-- invited and requested people. For other groups it is a copy of the active members.
CREATE TABLE group_members (
  group_url TEXT NOT NULL REFERENCES groups (url) ON DELETE CASCADE,
  domain    TEXT NOT NULL,
  status    TEXT NOT NULL DEFAULT 'active',
  event_at  INTEGER NOT NULL DEFAULT 0,
  -- When this instance learned that the member is active, by its own clock
  -- (event_at can be the member's). From then on it serves them the group.
  active_since INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (group_url, domain)
);

-- References to this instance's content, learned through Webmention.
CREATE TABLE mentions (
  id           INTEGER PRIMARY KEY,
  source       TEXT NOT NULL,
  target       TEXT NOT NULL,
  rel          TEXT NOT NULL,
  domain       TEXT NOT NULL,
  external     INTEGER NOT NULL DEFAULT 0,
  title        TEXT NOT NULL DEFAULT '',
  -- visible, hidden (by the owner), or pending (from outside Atoll, awaiting approval).
  status       TEXT NOT NULL DEFAULT 'visible',
  visibility   TEXT NOT NULL DEFAULT 'public',
  group_url    TEXT NOT NULL DEFAULT '',
  -- Reactions only. Nobody but the owner may learn of a private one.
  emoji        TEXT NOT NULL DEFAULT '',
  private      INTEGER NOT NULL DEFAULT 0,
  published_at INTEGER NOT NULL DEFAULT 0,
  created_at   INTEGER NOT NULL,
  UNIQUE (source, target)
);
CREATE INDEX mentions_target ON mentions (target, status);

-- All reactions to one item share a notification, which names only the target.
CREATE TABLE notifications (
  id         INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL,
  domain     TEXT NOT NULL,
  source     TEXT NOT NULL DEFAULT '',
  target     TEXT NOT NULL DEFAULT '',
  group_url  TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  read_at    INTEGER,
  UNIQUE (kind, domain, source, target, group_url)
);
CREATE INDEX notifications_created ON notifications (created_at DESC);

-- Webmentions waiting to be sent.
CREATE TABLE outbox (
  id              INTEGER PRIMARY KEY,
  source          TEXT NOT NULL,
  target          TEXT NOT NULL,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  last_error      TEXT NOT NULL DEFAULT '',
  UNIQUE (source, target)
);

-- Webmentions received and waiting to be verified.
CREATE TABLE inbox (
  id              INTEGER PRIMARY KEY,
  source          TEXT NOT NULL,
  target          TEXT NOT NULL,
  -- The verified signer, or '' for a Webmention from outside Atoll.
  signer          TEXT NOT NULL DEFAULT '',
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE (source, target)
);

-- The curation layer an agent writes on top of the raw timeline.
CREATE TABLE annotations (
  item_id    TEXT PRIMARY KEY,
  emphasis   TEXT NOT NULL DEFAULT '',
  tags       TEXT NOT NULL DEFAULT '[]',
  reason     TEXT NOT NULL DEFAULT '',
  -- JSON list of the replies to show under the item; null leaves it to the default.
  replies    TEXT NOT NULL DEFAULT 'null',
  updated_at INTEGER NOT NULL
);

CREATE TABLE stacks (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL DEFAULT '',
  summary    TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE stack_items (
  stack_id TEXT NOT NULL REFERENCES stacks (id) ON DELETE CASCADE,
  item_id  TEXT NOT NULL,
  position INTEGER NOT NULL,
  PRIMARY KEY (stack_id, item_id)
);
CREATE INDEX stack_items_item ON stack_items (item_id);

CREATE TABLE feedback (
  id         INTEGER PRIMARY KEY,
  item_id    TEXT NOT NULL,
  kind       TEXT NOT NULL,
  note       TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

-- Who asked for the owner's feed (item_id = '') or one of their posts, by day.
-- domain is '' for all anonymous requests together. See insights.go.
CREATE TABLE visits (
  day        TEXT NOT NULL,
  item_id    TEXT NOT NULL,
  domain     TEXT NOT NULL,
  requests   INTEGER NOT NULL,
  -- Whether they followed publicly when they last came that day. The first
  -- time, the follow that brings them may not have been verified yet.
  follower   INTEGER NOT NULL,
  -- Pulled what is new in the feed, as subscribers do.
  subscribed INTEGER NOT NULL,
  PRIMARY KEY (day, item_id, domain)
) WITHOUT ROWID;
CREATE INDEX visits_item ON visits (item_id, domain, day);

-- What is kept for good: numbers, without who.
CREATE TABLE daily_stats (
  day                TEXT PRIMARY KEY,
  followers_gained   INTEGER NOT NULL DEFAULT 0,
  followers_lost     INTEGER NOT NULL DEFAULT 0,
  -- Null while the visits of the day have not been counted.
  subscribers        INTEGER,
  feed_visitors      INTEGER NOT NULL DEFAULT 0,
  feed_non_followers INTEGER NOT NULL DEFAULT 0,
  feed_requests      INTEGER NOT NULL DEFAULT 0,
  post_visitors      INTEGER NOT NULL DEFAULT 0,
  post_non_followers INTEGER NOT NULL DEFAULT 0,
  post_requests      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE daily_post_stats (
  item_id           TEXT NOT NULL,
  day               TEXT NOT NULL,
  visitors          INTEGER NOT NULL,
  non_followers     INTEGER NOT NULL,
  requests          INTEGER NOT NULL,
  -- Those who had not come for this post before, which can be added up.
  new_visitors      INTEGER NOT NULL,
  new_non_followers INTEGER NOT NULL,
  PRIMARY KEY (item_id, day)
) WITHOUT ROWID;
CREATE INDEX daily_post_stats_day ON daily_post_stats (day);

CREATE TABLE passkeys (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL DEFAULT '',
  credential   TEXT NOT NULL,
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE sessions (
  hash       TEXT PRIMARY KEY,
  label      TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

-- Access tokens the owner hands to agents. Only hashes are stored.
CREATE TABLE tokens (
  id           TEXT PRIMARY KEY,
  hash         TEXT NOT NULL UNIQUE,
  name         TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);
`,
	// Post tags were removed later; these columns stay unused rather than being dropped.
	`
-- JSON arrays.
ALTER TABLE items ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
ALTER TABLE remote_items ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
`, `
-- An id is the owner's own, as in items; what can be anyone's is known by its URL.
ALTER TABLE remote_items RENAME COLUMN id TO url;
ALTER TABLE remote_refs RENAME COLUMN item_id TO item_url;
ALTER TABLE annotations RENAME COLUMN item_id TO item_url;
ALTER TABLE stack_items RENAME COLUMN item_id TO item_url;
ALTER TABLE feedback RENAME COLUMN item_id TO item_url;

-- The same as in remote_refs.
ALTER TABLE remote_items DROP COLUMN refs;
-- Never read.
ALTER TABLE sessions DROP COLUMN label;
ALTER TABLE groups DROP COLUMN slug;
`, `
-- Whether a page links back to a domain with rel="me", as last seen.
CREATE TABLE link_checks (
  url        TEXT NOT NULL,
  domain     TEXT NOT NULL,
  verified   INTEGER NOT NULL,
  checked_at INTEGER NOT NULL,
  PRIMARY KEY (url, domain)
);
`, `
ALTER TABLE peers ADD COLUMN profile TEXT NOT NULL DEFAULT '';
`, `
-- An agent the owner connected, by copying a token to it or through OAuth.
-- A copied token becomes an agent with one access token that never expires.
CREATE TABLE agents (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL DEFAULT '',
  -- The OAuth client it connected through; empty for a copied token.
  client_id    TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO agents (id, name, created_at, last_used_at) SELECT id, name, created_at, last_used_at FROM tokens;

-- Only hashes are stored.
CREATE TABLE agent_tokens (
  hash       TEXT PRIMARY KEY,
  agent_id   TEXT NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
  kind       TEXT NOT NULL,              -- access, refresh
  expires_at INTEGER NOT NULL DEFAULT 0  -- 0: never
);
CREATE INDEX agent_tokens_agent ON agent_tokens (agent_id);
INSERT INTO agent_tokens (hash, agent_id, kind) SELECT hash, id, 'access' FROM tokens;
DROP TABLE tokens;

-- Clients that registered dynamically, and the last copy of each client
-- metadata document read.
CREATE TABLE oauth_clients (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL DEFAULT '',
  redirect_uris TEXT NOT NULL,             -- JSON array
  secret_hash   TEXT NOT NULL DEFAULT '',  -- empty for a public client
  created_at    INTEGER NOT NULL           -- for a metadata document: when it was read
);

CREATE TABLE oauth_codes (
  hash         TEXT PRIMARY KEY,
  client_id    TEXT NOT NULL,
  redirect_uri TEXT NOT NULL,
  challenge    TEXT NOT NULL,
  expires_at   INTEGER NOT NULL
);
`, `
-- What the page behind a link in a post says of itself, for its preview card.
-- found is 0 when it says nothing usable, so it is not asked again soon.
CREATE TABLE link_previews (
  url         TEXT PRIMARY KEY,
  found       INTEGER NOT NULL,
  title       TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  image       TEXT NOT NULL DEFAULT '',
  site        TEXT NOT NULL DEFAULT '',
  fetched_at  INTEGER NOT NULL
);
`, `
-- Its author's mark that AI or automation helped publish it: null without one,
-- otherwise the tool or model they named, which may be empty.
ALTER TABLE items ADD COLUMN assisted TEXT;
ALTER TABLE remote_items ADD COLUMN assisted TEXT;
`, `
-- The link its author chose for the preview card: null when they did not
-- choose, empty for none.
ALTER TABLE items ADD COLUMN preview TEXT;
ALTER TABLE remote_items ADD COLUMN preview TEXT;
`, `
-- Link preview cards were unified into quotes before release; the separate
-- preview column is no longer used.
ALTER TABLE items DROP COLUMN preview;
ALTER TABLE remote_items DROP COLUMN preview;
`, `
-- Posts the owner chose to show together on their page.
CREATE TABLE collections (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  summary    TEXT NOT NULL DEFAULT '',
  layout     TEXT NOT NULL,            -- photos, cards, list, timeline
  sort       TEXT NOT NULL,            -- manual, newest, oldest
  position   INTEGER NOT NULL,         -- among the collections
  created_at INTEGER NOT NULL
);

CREATE TABLE collection_items (
  collection_id TEXT NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
  item_id       TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
  position      INTEGER NOT NULL,      -- for the manual order
  PRIMARY KEY (collection_id, item_id)
);
CREATE INDEX collection_items_item ON collection_items (item_id);
`, `
-- The browsers and apps that notifications are pushed to. Each goes with the
-- session or agent that added it.
CREATE TABLE push_subscriptions (
  id         TEXT PRIMARY KEY,
  endpoint   TEXT NOT NULL UNIQUE,
  p256dh     BLOB NOT NULL,
  auth       BLOB NOT NULL,
  session    TEXT REFERENCES sessions (hash) ON DELETE CASCADE,
  agent_id   TEXT REFERENCES agents (id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL
);
CREATE INDEX push_subscriptions_session ON push_subscriptions (session);
CREATE INDEX push_subscriptions_agent ON push_subscriptions (agent_id);

-- Pushes waiting to be sent.
CREATE TABLE push_queue (
  id              INTEGER PRIMARY KEY,
  subscription_id TEXT NOT NULL REFERENCES push_subscriptions (id) ON DELETE CASCADE,
  notification_id INTEGER NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
  -- Who it names. A notification about reactions does not say who caused it.
  actor           TEXT NOT NULL,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE (subscription_id, notification_id)
);
CREATE INDEX push_queue_notification ON push_queue (notification_id);

-- When it was last pushed, null again once the owner has read it.
ALTER TABLE notifications ADD COLUMN pushed_at INTEGER;
`, `
-- location is JSON as in the protocol, null without one.
ALTER TABLE items ADD COLUMN location TEXT;
ALTER TABLE items ADD COLUMN warning TEXT NOT NULL DEFAULT '';
ALTER TABLE remote_items ADD COLUMN location TEXT;
ALTER TABLE remote_items ADD COLUMN warning TEXT NOT NULL DEFAULT '';
`, `
-- Agents have notes of their own instead, below.
ALTER TABLE annotations DROP COLUMN tags;
-- JSON, null without one. See translation in curation.go.
ALTER TABLE annotations ADD COLUMN translation TEXT;
DELETE FROM annotations WHERE emphasis = '' AND reason = '' AND replies = 'null';

-- What an agent wrote down about a post, for itself.
CREATE TABLE post_notes (
  item_url   TEXT PRIMARY KEY,
  note       TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

-- When the item came to this instance or last changed, which is what an agent
-- goes by: a post can arrive long after it was published.
ALTER TABLE remote_items ADD COLUMN arrived_at INTEGER NOT NULL DEFAULT 0;
UPDATE remote_items SET arrived_at = published_at;

INSERT INTO settings (key, value)
  SELECT 'agent_memory', json_object('text', value, 'version', 1, 'updated_at', 0)
  FROM settings WHERE key = 'timeline_instructions' AND value <> '';
DELETE FROM settings WHERE key = 'timeline_instructions';

-- What the owner tells their agent about an item is one text. An id is never
-- used again: an agent names what it has taken in by it.
CREATE TABLE feedback_new (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  item_url   TEXT NOT NULL UNIQUE,
  note       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
INSERT INTO feedback_new (item_url, note, created_at)
  SELECT item_url, group_concat(text, char(10)), MAX(created_at) FROM (
    SELECT item_url, created_at, trim(CASE kind WHEN 'more' THEN 'more-like-this' WHEN 'less' THEN 'less-like-this' ELSE '' END
      || char(10) || note, char(10)) AS text
    FROM feedback f WHERE note <> '' OR id = (SELECT MAX(id) FROM feedback WHERE item_url = f.item_url) ORDER BY id)
  GROUP BY item_url;
DROP TABLE feedback;
ALTER TABLE feedback_new RENAME TO feedback;
`, `
ALTER TABLE items ADD COLUMN agents TEXT NOT NULL DEFAULT '';
ALTER TABLE remote_items ADD COLUMN agents TEXT NOT NULL DEFAULT '';

-- What agents made of posts by others that wanted an answer: a draft for the
-- owner to review, or none, which leaves the post unanswered. outcome is what
-- the owner did with a draft they did not send as it was: changed or discarded.
CREATE TABLE agent_answers (
  item_url    TEXT PRIMARY KEY,
  draft       TEXT NOT NULL DEFAULT '',
  assisted_by TEXT NOT NULL DEFAULT '',
  outcome     TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL
);
`}

// migrate brings the database at path up to date, after copying it: an older
// version of Atoll cannot use it any more, and the copy is the way back.
func migrate(ctx context.Context, db *sql.DB, path string) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var version int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		name, backup := filepath.Base(path), backupPath(path, len(migrations))
		if _, err := os.Stat(backup); err != nil {
			return fmt.Errorf("%s was last used by a later version of Atoll: update Atoll, or restore a backup from before that", name)
		}
		return fmt.Errorf("%s was last used by a later version of Atoll: update Atoll, or, to go back to the data from before that, remove %s-wal and %s-shm and replace %s with %s",
			name, name, name, name, backup)
	}
	if version > 0 && version < len(migrations) {
		if err := backUp(ctx, db, backupPath(path, version)); err != nil {
			return fmt.Errorf("copying the database before changing it: %w", err)
		}
	}
	for i := version; i < len(migrations); i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func backupPath(path string, version int) string { return fmt.Sprintf("%s.v%d", path, version) }

// backUp copies the database to a file, replacing it only once the copy is
// complete. Copying the file itself would miss what is still in the WAL.
func backUp(ctx context.Context, db *sql.DB, to string) error {
	part := to + ".part"
	// SQLite accepts an empty file, and would create one that others can read.
	if err := os.WriteFile(part, nil, 0o600); err != nil {
		return err
	}
	defer os.Remove(part)
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, part); err != nil {
		return err
	}
	// SQLite leaves it to the system when the copy reaches the disk.
	f, err := os.OpenFile(part, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, to)
}
