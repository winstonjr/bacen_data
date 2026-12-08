// Package store implements the bacen_app persistence ports on SQLite. It
// shares raw_bc_rss.db with the raw features, reads only their views
// (ft_documentos, rss_publicacoes, cad_*, dou_eventos) and writes only app_*
// tables (A24).
package store

import (
	"context"
	"database/sql"
	"embed"
	"strings"
	"time"

	"bacen/features/shared/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Namespace is this feature's key in schema_migrations.
const Namespace = "bacen_app"

// Store implements every persistence port of bacen_app.
type Store struct {
	w *sql.DB
	r *sql.DB
}

// New wraps an opened database. Call Migrate before use.
func New(db *sqlite.DB) *Store { return &Store{w: db.Write, r: db.Read} }

// Migrate applies this feature's migrations.
func (s *Store) Migrate(ctx context.Context) error {
	return sqlite.Migrate(ctx, s.w, Namespace, migrations, "migrations")
}

const tsLayout = time.RFC3339

func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(tsLayout)
}

func parseTS(s string) time.Time {
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000000000Z", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// placeholders returns "?,?,?" and the args for an IN list.
func placeholders(vals []string) (string, []any) {
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(vals)), ","), args
}

func ns(n sql.NullString) string { return n.String }
