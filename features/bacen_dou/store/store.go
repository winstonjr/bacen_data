// Package store implements the bacen_dou persistence ports on SQLite. It shares
// raw_bc_rss.db with the other features and writes only dou_* tables; it reads
// cad_instituicao (a bacen_cadastro view) to flag unknown CNPJs.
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
const Namespace = "bacen_dou"

// Store implements every persistence port of bacen_dou.
type Store struct {
	w *sql.DB
	r *sql.DB
}

// New wraps an opened database. Call Migrate before use.
func New(db *sqlite.DB) *Store { return &Store{w: db.Write, r: db.Read} }

// Migrate applies this feature's migrations (D1).
func (s *Store) Migrate(ctx context.Context) error {
	return sqlite.Migrate(ctx, s.w, Namespace, migrations, "migrations")
}

const tsLayout = "2006-01-02T15:04:05.000000000Z"

func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(tsLayout)
}

func parseTS(ns sql.NullString) time.Time {
	if !ns.Valid || ns.String == "" {
		return time.Time{}
	}
	for _, layout := range []string{tsLayout, time.RFC3339Nano} {
		if t, err := time.Parse(layout, ns.String); err == nil {
			return t
		}
	}
	return time.Time{}
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func joinFlags(f []string) any { return nullStr(strings.Join(f, ",")) }
