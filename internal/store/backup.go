package store

import (
	"context"
	"fmt"
)

// Snapshot writes a consistent copy of the database to path, which must not
// exist.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// tables in insert order; deletes run in reverse.
var tables = []string{"songs", "singers", "programs", "sets", "set_items"}

// RestoreFrom replaces all data with the database at path, in one
// transaction. path is migrated to the current schema first, so backups
// from older versions restore too; that modifies the file at path.
func (s *Store) RestoreFrom(ctx context.Context, path string) error {
	src, err := Open(path)
	if err != nil {
		return fmt.Errorf("backup database: %w", err)
	}
	if err := src.Close(); err != nil {
		return err
	}

	// ATTACH is per connection and not allowed inside a transaction, so pin
	// one connection for the whole restore.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS b`, path); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), `DETACH DATABASE b`)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := len(tables) - 1; i >= 0; i-- {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+tables[i]); err != nil {
			return err
		}
	}
	for _, t := range tables {
		if _, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+` SELECT * FROM b.`+t); err != nil {
			return fmt.Errorf("restore %s: %w", t, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM main.display_state`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO main.display_state SELECT * FROM b.display_state`); err != nil {
		return fmt.Errorf("restore display_state: %w", err)
	}
	return tx.Commit()
}
