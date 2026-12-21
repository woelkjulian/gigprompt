// Package store persists songs, singers, programs and the display position
// in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

// Open opens or creates the database at path and applies migrations.
func Open(path string) (*Store, error) {
	q := url.Values{}
	for _, p := range []string{
		"foreign_keys(1)",
		"journal_mode(WAL)",
		// FULL survives the power cut at the end of every gig.
		"synchronous(FULL)",
		"busy_timeout(5000)",
	} {
		q.Add("_pragma", p)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// A handful of phones is the whole load; one connection rules out
	// SQLITE_BUSY between writers.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

var migrations = []string{
	`CREATE TABLE songs (
		id         INTEGER PRIMARY KEY,
		title      TEXT    NOT NULL,
		body       TEXT    NOT NULL DEFAULT '',
		tags       TEXT    NOT NULL DEFAULT '[]',
		media_dir  TEXT    NOT NULL DEFAULT '',
		pdf_pages  INTEGER NOT NULL DEFAULT 0,
		show_pdf   INTEGER NOT NULL DEFAULT 0,
		font_scale REAL,
		updated_at TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
	);
	CREATE TABLE singers (
		id    INTEGER PRIMARY KEY,
		name  TEXT NOT NULL UNIQUE COLLATE NOCASE,
		color TEXT NOT NULL
	);
	CREATE TABLE programs (
		id       INTEGER PRIMARY KEY,
		name     TEXT    NOT NULL,
		position INTEGER NOT NULL
	);
	CREATE TABLE sets (
		id         INTEGER PRIMARY KEY,
		program_id INTEGER NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
		name       TEXT    NOT NULL,
		position   INTEGER NOT NULL
	);
	CREATE TABLE set_items (
		id       INTEGER PRIMARY KEY,
		set_id   INTEGER NOT NULL REFERENCES sets(id) ON DELETE CASCADE,
		song_id  INTEGER NOT NULL REFERENCES songs(id) ON DELETE CASCADE,
		position INTEGER NOT NULL
	);
	CREATE INDEX set_items_set ON set_items(set_id, position);
	CREATE TABLE display_state (
		id         INTEGER PRIMARY KEY CHECK (id = 1),
		program_id INTEGER REFERENCES programs(id) ON DELETE SET NULL,
		item_id    INTEGER NOT NULL DEFAULT 0,
		page       INTEGER NOT NULL DEFAULT 0,
		last_index INTEGER NOT NULL DEFAULT 0,
		pages      INTEGER NOT NULL DEFAULT 1,
		font_scale REAL    NOT NULL DEFAULT 1
	);
	INSERT INTO display_state (id) VALUES (1);`,
	`ALTER TABLE display_state ADD COLUMN theme TEXT NOT NULL DEFAULT 'dark';`,
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	for i := version; i < len(migrations); i++ {
		err := s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func checkAffected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
