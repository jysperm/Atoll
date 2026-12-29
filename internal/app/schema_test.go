package app

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// An instance from before 0.1 keeps its data.
func TestMigrateFromBefore01(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "atoll.db")
	db := openTestDB(t, path)
	all := migrations
	defer func() { migrations = all }()
	migrations = all[:2]
	if err := migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO remote_items (id, domain, refs, fetched_at) VALUES ('https://bob.test/posts/1', 'bob.test', '[{}]', 1)`)
	exec(t, db, `INSERT INTO remote_refs (item_id, rel, url) VALUES ('https://bob.test/posts/1', 'reply', 'https://alice.test/posts/1')`)
	exec(t, db, `INSERT INTO annotations (item_id, emphasis, updated_at) VALUES ('https://bob.test/posts/1', 'fold', 1)`)
	exec(t, db, `INSERT INTO sessions (hash, label, created_at, expires_at) VALUES ('h', 'browser', 1, 2)`)
	exec(t, db, `INSERT INTO groups (url, owner, slug, created_at) VALUES ('https://alice.test/groups/reef', 'alice.test', 'reef', 1)`)

	// Left by an earlier attempt.
	if err := os.WriteFile(path+".v2", []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	migrations = all
	if err := migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	backup := openTestDB(t, path+".v2")
	if n := count(t, backup, `SELECT COUNT(*) FROM remote_items WHERE id = 'https://bob.test/posts/1' AND refs = '[{}]'`); n != 1 {
		t.Error("the copy from before the migration lacks the item")
	}
	if n := count(t, backup, `SELECT MAX(version) FROM schema_version`); n != 2 {
		t.Errorf("the copy has version %d, want 2", n)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM remote_items r JOIN remote_refs rr ON rr.item_url = r.url
		JOIN annotations n ON n.item_url = r.url, sessions, groups`); n != 1 {
		t.Errorf("%d rows after the migration, want 1", n)
	}
	exec(t, db, `DELETE FROM remote_items`)
	if n := count(t, db, `SELECT COUNT(*) FROM remote_refs`); n != 0 {
		t.Errorf("%d references outlive their item", n)
	}
}

func TestDataFromALaterVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "atoll.db")
	db := openTestDB(t, path)
	if err := migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, path); err != nil {
		t.Fatalf("starting again: %v", err)
	}
	if files, _ := filepath.Glob(path + ".v*"); len(files) != 0 {
		t.Errorf("copies without a migration: %v", files)
	}
	if _, err := db.Exec(`INSERT INTO schema_version (version) VALUES (?)`, len(migrations)+1); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, path); err == nil {
		t.Error("data of a later version was accepted")
	}
	backup := backupPath(path, len(migrations))
	if err := os.WriteFile(backup, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, path); err == nil || !strings.Contains(err.Error(), backup) {
		t.Errorf("the error does not name the copy to go back to: %v", err)
	}
}

// Tokens copied to agents before OAuth keep working, as agents of their own.
func TestMigrateTokensToAgents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "atoll.db")
	db := openTestDB(t, path)
	all := migrations
	defer func() { migrations = all }()
	migrations = all[:5] // up to the one before agents
	if err := migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO tokens (id, hash, name, created_at, last_used_at) VALUES ('t1', 'h1', 'Claude Code', 5, 7)`)
	migrations = all
	if err := migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM agents a JOIN agent_tokens k ON k.agent_id = a.id
		WHERE a.id = 't1' AND a.name = 'Claude Code' AND a.client_id = '' AND a.created_at = 5 AND a.last_used_at = 7
		AND k.hash = 'h1' AND k.kind = 'access' AND k.expires_at = 0`); n != 1 {
		t.Error("the token did not become an agent")
	}
	exec(t, db, `DELETE FROM agents`)
	if n := count(t, db, `SELECT COUNT(*) FROM agent_tokens`); n != 0 {
		t.Error("tokens outlive their agent")
	}
}
