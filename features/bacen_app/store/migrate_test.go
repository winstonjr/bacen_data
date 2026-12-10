package store

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/shared/sqlite"
)

// docs/specs/bacen_app_alertas.md §12, L23: migration 004 drops the company
// and leaves existing alerts as they were.
func TestMigration004(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	// The schema as it was before 004.
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations, "migrations")
	require.NoError(t, err)
	for _, e := range entries {
		if e.Name() < "004" {
			body, err := fs.ReadFile(migrations, "migrations/"+e.Name())
			require.NoError(t, err)
			before["migrations/"+e.Name()] = &fstest.MapFile{Data: body}
		}
	}
	require.NoError(t, sqlite.Migrate(ctx, db.Write, Namespace, before, "migrations"))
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
	alerts, err := s.Alerts(ctx, 1)
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, "Minha empresa", alerts[0].Name)
	assert.Equal(t, []domain.InstRule{{Raiz: "34337707"}}, alerts[0].Rules.Institutions)
}
