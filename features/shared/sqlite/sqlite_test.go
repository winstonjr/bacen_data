package sqlite_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/shared/sqlite"
)

func openTemp(t *testing.T) *sqlite.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "test.db")
	db, err := sqlite.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestOpenCreatesFileInWALMode(t *testing.T) {
	db := openTemp(t)

	_, err := os.Stat(db.Path)
	require.NoError(t, err, "database file should exist")

	var mode string
	require.NoError(t, db.Write.QueryRow(`PRAGMA journal_mode`).Scan(&mode))
	assert.Equal(t, "wal", mode)

	var fk int
	require.NoError(t, db.Write.QueryRow(`PRAGMA foreign_keys`).Scan(&fk))
	assert.Equal(t, 1, fk)
}

func TestReaderIsReadOnly(t *testing.T) {
	db := openTemp(t)
	_, err := db.Write.Exec(`CREATE TABLE t(x INTEGER)`)
	require.NoError(t, err)

	_, err = db.Read.Exec(`INSERT INTO t(x) VALUES (1)`)
	assert.Error(t, err, "reader pool must reject writes")

	_, err = db.Write.Exec(`INSERT INTO t(x) VALUES (1)`)
	require.NoError(t, err)
	var n int
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n))
	assert.Equal(t, 1, n, "reader sees committed writes")
}

func TestMigrateAppliesInOrderOnce(t *testing.T) {
	db := openTemp(t)
	ctx := context.Background()
	fsys := fstest.MapFS{
		"m/002_add.sql":  {Data: []byte(`INSERT INTO a(v) VALUES ('second');`)},
		"m/001_init.sql": {Data: []byte(`CREATE TABLE a(v TEXT); INSERT INTO a(v) VALUES ('first');`)},
		"m/readme.txt":   {Data: []byte(`ignored`)},
	}

	require.NoError(t, sqlite.Migrate(ctx, db.Write, "feat", fsys, "m"))
	require.NoError(t, sqlite.Migrate(ctx, db.Write, "feat", fsys, "m"), "second run is a no-op")

	rows, err := db.Read.Query(`SELECT v FROM a ORDER BY rowid`)
	require.NoError(t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var v string
		require.NoError(t, rows.Scan(&v))
		got = append(got, v)
	}
	assert.Equal(t, []string{"first", "second"}, got)

	var n int
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE namespace='feat'`).Scan(&n))
	assert.Equal(t, 2, n)
}

func TestMigrateFailureRollsBackThatFile(t *testing.T) {
	db := openTemp(t)
	ctx := context.Background()
	fsys := fstest.MapFS{
		"m/001_ok.sql":  {Data: []byte(`CREATE TABLE ok(v TEXT);`)},
		"m/002_bad.sql": {Data: []byte(`CREATE TABLE half(v TEXT); THIS IS NOT SQL;`)},
	}

	err := sqlite.Migrate(ctx, db.Write, "feat", fsys, "m")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "002_bad.sql")

	var n int
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='half'`).Scan(&n))
	assert.Equal(t, 0, n, "failed migration must leave no partial table")
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='ok'`).Scan(&n))
	assert.Equal(t, 1, n, "earlier migration stays applied")
}

func TestMigrateNamespacesAreIndependent(t *testing.T) {
	db := openTemp(t)
	ctx := context.Background()
	a := fstest.MapFS{"m/001.sql": {Data: []byte(`CREATE TABLE a1(v TEXT);`)}}
	b := fstest.MapFS{"m/001.sql": {Data: []byte(`CREATE TABLE b1(v TEXT);`)}}

	require.NoError(t, sqlite.Migrate(ctx, db.Write, "a", a, "m"))
	require.NoError(t, sqlite.Migrate(ctx, db.Write, "b", b, "m"))

	var n int
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('a1','b1')`).Scan(&n))
	assert.Equal(t, 2, n)
}
