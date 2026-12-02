package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Opt-in migration rehearsal against a disposable local PostgreSQL server.
// CALM_MIGRATION_TEST_DSN: loopback admin DSN; each test creates and drops its own database.
// CALM_OLD_MIGRATIONS: previous fork migrations directory for the upgrade rehearsal.
func calmMigrationTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CALM_MIGRATION_TEST_DSN")
	if dsn == "" {
		t.Skip("set explicit loopback CALM_MIGRATION_TEST_DSN for a disposable PostgreSQL server")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, u.Hostname(), "local test database only")
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	name := fmt.Sprintf("calm_migration_test_%d", time.Now().UnixNano())
	_, err = admin.Exec(`CREATE DATABASE ` + name)
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = db.Close()
		_, err := admin.Exec(`DROP DATABASE ` + name + ` WITH (FORCE)`)
		require.NoError(t, err)
	})
	require.NoError(t, db.Ping())
	return db
}

// The runner records sha256 of the trimmed file content.
func calmRequireMigrationsRecorded(t *testing.T, db *sql.DB, fsys fs.FS) {
	t.Helper()
	names, err := fs.Glob(fsys, "*.sql")
	require.NoError(t, err)
	require.NotEmpty(t, names)
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n))
	require.Equal(t, len(names), n)
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		require.NoError(t, err)
		sum := sha256.Sum256([]byte(strings.TrimSpace(string(b))))
		var got string
		require.NoError(t, db.QueryRow(`SELECT checksum FROM schema_migrations WHERE filename=$1`, name).Scan(&got))
		require.Equal(t, hex.EncodeToString(sum[:]), got, name)
	}
}

func TestCalmMigrationFreshConcurrent(t *testing.T) {
	db := calmMigrationTestDB(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs[i] = ApplyMigrations(ctx, db) }(i)
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.NoError(t, ApplyMigrations(ctx, db))
	calmRequireMigrationsRecorded(t, db, migrations.FS)
}

func TestCalmMigrationUpgradePreservesIdentities(t *testing.T) {
	oldDir := os.Getenv("CALM_OLD_MIGRATIONS")
	if oldDir == "" {
		t.Skip("set CALM_OLD_MIGRATIONS to the previous fork migrations directory")
	}
	db := calmMigrationTestDB(t)
	ctx := context.Background()
	oldFS := os.DirFS(oldDir)
	require.NoError(t, applyMigrationsFS(ctx, db, oldFS))
	calmRequireMigrationsRecorded(t, db, oldFS)

	// Synthetic: established identity, legacy NULL reservation, soft-deleted account with identity.
	_, err := db.Exec(`INSERT INTO accounts (id,name,platform,type,deleted_at) VALUES
		(9001,'syn-a','anthropic','oauth',NULL),(9002,'syn-b','anthropic','setup-token',NULL),(9003,'syn-c','anthropic','oauth',now())`)
	require.NoError(t, err)
	a, c := strings.Repeat("a", 64), strings.Repeat("c", 64)
	_, err = db.Exec(`INSERT INTO calm_claude_identities VALUES (9001,$1),(9002,NULL),(9003,$2)`, a, c)
	require.NoError(t, err)

	require.NoError(t, ApplyMigrations(ctx, db))
	calmRequireMigrationsRecorded(t, db, migrations.FS)

	got := map[int64]sql.NullString{}
	rows, err := db.Query(`SELECT account_id, client_id FROM calm_claude_identities WHERE account_id >= 9001`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v sql.NullString
		require.NoError(t, rows.Scan(&id, &v))
		got[id] = v
	}
	require.NoError(t, rows.Err())
	require.Equal(t, map[int64]sql.NullString{9001: {String: a, Valid: true}, 9002: {}, 9003: {String: c, Valid: true}}, got)

	_, err = db.Exec(`UPDATE calm_claude_identities SET client_id=$1 WHERE account_id=9001`, strings.Repeat("b", 64))
	require.ErrorContains(t, err, "claude identity replacement forbidden")
}
