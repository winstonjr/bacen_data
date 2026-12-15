package store

import (
	"context"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
	"bacen/features/shared/sqlite"
)

// migrateBefore applies the migrations older than the named one.
func migrateBefore(t *testing.T, db *sqlite.DB, name string) {
	t.Helper()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations, "migrations")
	require.NoError(t, err)
	for _, e := range entries {
		if e.Name() < name {
			body, err := fs.ReadFile(migrations, "migrations/"+e.Name())
			require.NoError(t, err)
			before["migrations/"+e.Name()] = &fstest.MapFile{Data: body}
		}
	}
	require.NoError(t, sqlite.Migrate(context.Background(), db.Write, Namespace, before, "migrations"))
}

// docs/specs/bacen_app_equipes.md E22: migration 005 moves read and e-mail
// state to app_alert_deliveries without losing it.
func TestMigration005(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	migrateBefore(t, db, "005")

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	at := now.Format(time.RFC3339)
	_, err = db.Write.Exec(`INSERT INTO app_accounts (email, name, active, created_at) VALUES ('ana@example.com', 'Ana', 1, ?)`, at)
	require.NoError(t, err)
	_, err = db.Write.Exec(`INSERT INTO app_alerts (account_id, name, rules_json, frequency, email, active, created_at, updated_at)
VALUES (1, 'BMP', '{}', 'diario', 1, 1, ?, ?)`, at, at)
	require.NoError(t, err)
	for i := 1; i <= 10; i++ {
		var read, emailed any
		if i <= 4 {
			read = at
		}
		if i == 9 || i == 10 {
			emailed = at
		}
		_, err = db.Write.Exec(`INSERT INTO app_alert_hits (alert_id, item_key, kind, item_date, label, created_at, read_at, emailed_at)
VALUES (1, ?, 'atos', ?, 'x', ?, ?, ?)`, "k"+strconv.Itoa(i), at, at, read, emailed)
		require.NoError(t, err)
	}

	s := New(db)
	require.NoError(t, s.Migrate(ctx))

	unread, err := s.Unread(ctx, output.Scope{AccountID: 1})
	require.NoError(t, err)
	assert.Equal(t, 6, unread)
	alerts, err := s.Alerts(ctx, output.Scope{AccountID: 1})
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, 6, alerts[0].Unread)
	digest, err := s.HitsForDigest(ctx, output.Scope{AccountID: 1}, domain.FreqDiario, now.Add(-time.Hour))
	require.NoError(t, err)
	assert.Len(t, digest, 8, "the 2 e-mailed hits are not sent again")

	var cols []string
	rows, err := db.Read.Query(`SELECT name FROM pragma_table_info('app_alert_hits')`)
	require.NoError(t, err)
	for rows.Next() {
		var c string
		require.NoError(t, rows.Scan(&c))
		cols = append(cols, c)
	}
	require.NoError(t, rows.Err())
	assert.NotContains(t, cols, "read_at")
	assert.NotContains(t, cols, "emailed_at")
}

// docs/specs/bacen_app_alertas.md §12, L23: migration 004 drops the company
// and leaves existing alerts as they were.
func TestMigration004(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	migrateBefore(t, db, "004")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	_, err = db.Write.Exec(`INSERT INTO app_accounts (email, name, company_raiz, active, created_at)
VALUES ('ana@example.com', 'Ana', '34337707', 1, ?)`, now)
	require.NoError(t, err)
	_, err = db.Write.Exec(`INSERT INTO app_alerts (account_id, name, rules_json, frequency, email, active, created_at, updated_at)
VALUES (1, 'Minha empresa', '{"Institutions":[{"Raiz":"34337707","Conglomerado":false}],"Include":{"Mentions":true}}', 'imediato', 0, 1, ?, ?)`, now, now)
	require.NoError(t, err)

	s := New(db)
	require.NoError(t, s.Migrate(ctx))

	var cols []string
	rows, err := db.Read.Query(`SELECT name FROM pragma_table_info('app_accounts')`)
	require.NoError(t, err)
	for rows.Next() {
		var c string
		require.NoError(t, rows.Scan(&c))
		cols = append(cols, c)
	}
	require.NoError(t, rows.Err())
	assert.NotContains(t, strings.Join(cols, ","), "company_raiz")

	acc, ok, err := s.Account(ctx, 1)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ana@example.com", acc.Email)
	alerts, err := s.Alerts(ctx, output.Scope{AccountID: 1})
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, "Minha empresa", alerts[0].Name)
	assert.Equal(t, []domain.InstRule{{Raiz: "34337707"}}, alerts[0].Rules.Institutions)
}
