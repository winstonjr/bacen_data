// Package store implements the bacen_rss persistence ports on SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"time"

	"bacen/features/shared/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Namespace is this feature's key in schema_migrations.
const Namespace = "bacen_rss"

// Store implements every output port backed by raw_bc_rss.db.
type Store struct {
	w *sql.DB // single writer connection
	r *sql.DB // read-only pool
}

// New wraps an opened database. Call Migrate before use.
func New(db *sqlite.DB) *Store { return &Store{w: db.Write, r: db.Read} }

// Migrate applies this feature's migrations.
func (s *Store) Migrate(ctx context.Context) error {
	if err := sqlite.Migrate(ctx, s.w, Namespace, migrations, "migrations"); err != nil {
		return err
	}
	return s.RebuildPublicacoesView(ctx)
}

// ---------- time helpers: all timestamps are stored as UTC RFC3339Nano ----------

func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTS(ns sql.NullString) time.Time {
	if !ns.Valid || ns.String == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, ns.String)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
