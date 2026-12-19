package discovery

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// storeVersion is bumped whenever cached local vectors need to be recomputed
// (for example when TextOf changes), independently of the wire protocolVersion.
const storeVersion = 2

// The index has a database of its own: all of it can be computed or fetched
// again, so it can be left out of backups and deleted at any time.
const schema = `
CREATE TABLE IF NOT EXISTS nodes (
  domain   TEXT PRIMARY KEY,
  networks TEXT NOT NULL,
  seen_at  INTEGER NOT NULL,
  -- When it first stopped answering; 0 while it answers.
  lost_at  INTEGER NOT NULL DEFAULT 0
);

-- The owner's public posts.
CREATE TABLE IF NOT EXISTS own (
  id       TEXT NOT NULL,
  model    TEXT NOT NULL,
  modified INTEGER NOT NULL,
  vector   BLOB NOT NULL,
  PRIMARY KEY (id, model)
);
CREATE TABLE IF NOT EXISTS own_cells (
  network TEXT NOT NULL,
  cell    INTEGER NOT NULL,
  id      TEXT NOT NULL,
  PRIMARY KEY (network, cell, id)
);
CREATE INDEX IF NOT EXISTS own_cells_id ON own_cells (id);

-- Cells the owner has, or just had, posts in, and when to tell their keepers again.
CREATE TABLE IF NOT EXISTS announcements (
  network TEXT NOT NULL,
  cell    INTEGER NOT NULL,
  due_at  INTEGER NOT NULL,
  -- Whether the posts in it changed, not just the time or the keepers.
  changed INTEGER NOT NULL DEFAULT 1,
  -- JSON: who was told, and when. They may keep it until the entries expire.
  told    TEXT NOT NULL DEFAULT '{}',
  PRIMARY KEY (network, cell)
);

-- Posts this instance keeps for the network.
CREATE TABLE IF NOT EXISTS entries (
  url      TEXT NOT NULL,
  model    TEXT NOT NULL,
  domain   TEXT NOT NULL,
  site     TEXT NOT NULL,
  modified INTEGER NOT NULL,
  vector   BLOB NOT NULL,
  added_at INTEGER NOT NULL,
  PRIMARY KEY (url, model)
);
CREATE INDEX IF NOT EXISTS entries_site ON entries (site, added_at);
CREATE TABLE IF NOT EXISTS entry_cells (
  network    TEXT NOT NULL,
  cell       INTEGER NOT NULL,
  url        TEXT NOT NULL,
  domain     TEXT NOT NULL,
  renewed_at INTEGER NOT NULL,
  PRIMARY KEY (network, cell, url)
);
CREATE INDEX IF NOT EXISTS entry_cells_url ON entry_cells (url);
CREATE INDEX IF NOT EXISTS entry_cells_domain ON entry_cells (domain, network, cell);

-- Cells other instances have announced and that are still to be read.
CREATE TABLE IF NOT EXISTS reading (
  domain   TEXT NOT NULL,
  network  TEXT NOT NULL,
  cell     INTEGER NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  due_at   INTEGER NOT NULL,
  PRIMARY KEY (domain, network, cell)
);
`

func openStore(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	if version != storeVersion {
		// Embedded vectors depend on what TextOf includes. Force re-embedding
		// while keeping own_cells so placeOwn announces any cells a post leaves.
		for _, q := range []string{
			`UPDATE own SET modified = -1`,
			`UPDATE entries SET modified = -1`,
			fmt.Sprintf(`PRAGMA user_version = %d`, storeVersion),
		} {
			if _, err := db.Exec(q); err != nil {
				db.Close()
				return nil, err
			}
		}
	}
	return db, nil
}

func (s *Service) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
