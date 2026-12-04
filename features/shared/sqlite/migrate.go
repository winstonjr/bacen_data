package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"
)

const migrationsTable = `CREATE TABLE IF NOT EXISTS schema_migrations(
  namespace  TEXT NOT NULL,
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL,
  PRIMARY KEY (namespace, name)
)`

// Migrate applies every *.sql file found in dir of fsys, in lexical order,
// that has not yet been recorded for namespace. Each file runs in its own
// transaction together with its bookkeeping row, so a failing file leaves
// no partial changes. Namespaces let several features share one database.
func Migrate(ctx context.Context, db *sql.DB, namespace string, fsys fs.FS, dir string) error {
	if namespace == "" {
		return fmt.Errorf("sqlite: migrate: empty namespace")
	}
	if _, err := db.ExecContext(ctx, migrationsTable); err != nil {
		return fmt.Errorf("sqlite: migrate: create table: %w", err)
	}

	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return fmt.Errorf("sqlite: migrate: read dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		if err := applyOne(ctx, db, namespace, fsys, path.Join(dir, name), name); err != nil {
			return err
		}
	}
	return nil
}

func applyOne(ctx context.Context, db *sql.DB, namespace string, fsys fs.FS, file, name string) error {
	var exists int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schema_migrations WHERE namespace = ? AND name = ?`, namespace, name,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("sqlite: migrate: check %s: %w", name, err)
	}
	if exists > 0 {
		return nil
	}

	body, err := fs.ReadFile(fsys, file)
	if err != nil {
		return fmt.Errorf("sqlite: migrate: read %s: %w", name, err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: migrate: begin %s: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return fmt.Errorf("sqlite: migrate: apply %s/%s: %w", namespace, name, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations(namespace, name, applied_at) VALUES (?, ?, ?)`,
		namespace, name, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return fmt.Errorf("sqlite: migrate: record %s: %w", name, err)
	}
	return tx.Commit()
}
