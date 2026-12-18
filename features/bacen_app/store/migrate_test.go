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
	alerts, err := s.Alerts(ctx, output.Scope{AccountID: 1}, "")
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
	alerts, err := s.Alerts(ctx, output.Scope{AccountID: 1}, "")
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, "Minha empresa", alerts[0].Name)
	assert.Equal(t, []domain.InstRule{{Raiz: "34337707"}}, alerts[0].Rules.Institutions)
}

// docs/specs/bacen_app_equipes.md E16: migration 007 keeps the global feeds
// and their rules (in order); slugs and versions become unique per owner, and
// global queries never return a team feed.
func TestMigration007(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "app.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	migrateBefore(t, db, "007")
	s := New(db)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	rules := domain.Rules{Institutions: []domain.InstRule{{Raiz: "34337707"}, {Raiz: "11111111", Conglomerado: true}},
		Keywords: []string{"b", "a"}, Include: domain.Include{Mentions: true}}
	// Before 007 the store's columns are not there yet, so write the old shape.
	for v, status := range []string{"rascunho", "publicado"} {
		vs := "deprecated"
		if v == 1 {
			vs = "current"
		}
		res, err := db.Write.Exec(`INSERT INTO app_custom_feeds (slug, version, name, status, version_status, created_at)
VALUES ('parceiros', ?, 'Parceiros', ?, ?, ?)`, v+1, status, vs, now.Format(time.RFC3339))
		require.NoError(t, err)
		id, _ := res.LastInsertId()
		for _, r := range [][3]string{{"instituicao", "34337707", ""}, {"instituicao", "11111111", "conglomerado"},
			{"palavra", "b", ""}, {"palavra", "a", ""}, {"inclui", "mencoes", ""}} {
			_, err = db.Write.Exec(`INSERT INTO app_custom_feed_rules (feed_id, grupo, valor, opcao) VALUES (?, ?, ?, ?)`, id, r[0], r[1], r[2])
			require.NoError(t, err)
		}
	}
	require.NoError(t, s.Migrate(ctx))

	f, ok, err := s.CurrentFeed(ctx, 0, "parceiros")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, 2, f.Version)
	assert.Equal(t, rules, f.Rules)
	n, err := s.FeedVersions(ctx, 0, "parceiros")
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	// A team reuses the global slug; versions count per owner.
	_, err = db.Write.Exec(`INSERT INTO app_teams (name, active, created_at, active_since) VALUES ('Escritório', 1, ?, ?)`,
		now.Format(time.RFC3339), now.Format(time.RFC3339))
	require.NoError(t, err)
	team, err := s.SaveFeed(ctx, domain.CustomFeed{TeamID: 1, Slug: "parceiros", Name: "Nossos parceiros",
		Status: domain.StatusPublicado, Rules: rules}, "", now)
	require.NoError(t, err)
	assert.Equal(t, 1, team.Version)
	global, err := s.CurrentFeeds(ctx, 0)
	require.NoError(t, err)
	require.Len(t, global, 1)
	assert.Equal(t, "Parceiros", global[0].Name, "global queries stay global")
	f, _, err = s.CurrentFeed(ctx, 0, "parceiros")
	require.NoError(t, err)
	assert.Equal(t, "Parceiros", f.Name)
	mine, err := s.CurrentFeeds(ctx, 1)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, int64(1), mine[0].TeamID)

	// A new team version deprecates only the team's current one.
	team, err = s.SaveFeed(ctx, domain.CustomFeed{TeamID: 1, Slug: "parceiros", Name: "Nossos parceiros",
		Status: domain.StatusPublicado, Rules: rules}, "parceiros", now)
	require.NoError(t, err)
	assert.Equal(t, 2, team.Version)
	f, _, _ = s.CurrentFeed(ctx, 0, "parceiros")
	assert.Equal(t, 2, f.Version, "the global feed is untouched")
	n, _ = s.FeedVersions(ctx, 1, "parceiros")
	assert.Equal(t, 2, n)
	_, err = db.Write.Exec(`INSERT INTO app_custom_feeds (team_id, slug, version, name, status, created_at)
VALUES (1, 'parceiros', 3, 'x', 'rascunho', ?)`, now.Format(time.RFC3339))
	assert.Error(t, err, "one current version per team and slug")
}
