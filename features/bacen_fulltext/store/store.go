// Package store implements the bacen_fulltext persistence ports on SQLite.
//
// It shares raw_bc_rss.db with bacen_rss. The rss_* tables are only ever
// read, through the read-only pool (spec §5, S26); every write goes to ft_*
// tables through the single writer connection.
package store

import (
	"context"
	"database/sql"
	"embed"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/shared/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Namespace is this feature's key in schema_migrations.
const Namespace = "bacen_fulltext"

// Store implements every persistence port of bacen_fulltext.
type Store struct {
	w *sql.DB // single writer connection: ft_* tables only
	r *sql.DB // read-only pool: rss_* and ft_* reads
}

// New wraps an opened database. Call Migrate before use.
func New(db *sqlite.DB) *Store { return &Store{w: db.Write, r: db.Read} }

// Migrate applies this feature's migrations.
func (s *Store) Migrate(ctx context.Context) error {
	return sqlite.Migrate(ctx, s.w, Namespace, migrations, "migrations")
}

// tsLayout is fixed-width UTC so that timestamps compare correctly as text
// (RFC3339Nano drops trailing zeros, which breaks lexical order).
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

func nullInt(n int) any {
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

// tables validates a source and returns its quoted table names. Every dynamic
// identifier in this package goes through here.
func tables(src domain.Source) (feed, doc, file string, err error) {
	if err := src.Validate(); err != nil {
		return "", "", "", err
	}
	q := func(n string) string { return `"` + n + `"` }
	return q(src.FeedTable), q(src.DocTable), q(src.FileTable), nil
}
