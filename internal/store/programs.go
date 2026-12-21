package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Program is a gig or any other structure of ordered sets.
type Program struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sets []Set  `json:"sets"`
}

type Set struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

// Item is one place of a song in a set; the same song may appear several
// times, so the display position refers to items, not songs.
type Item struct {
	ID     int64  `json:"id"`
	SongID int64  `json:"songId"`
	Title  string `json:"title"`
}

func (s *Store) ListPrograms(ctx context.Context) ([]Program, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM programs ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	programs := []Program{}
	for rows.Next() {
		p := Program{Sets: []Set{}}
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		programs = append(programs, p)
	}
	return programs, rows.Err()
}

// CreateProgram creates a program with sets named "Set 1" to "Set n".
func (s *Store) CreateProgram(ctx context.Context, name string, sets int) (Program, error) {
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO programs (name, position)
			 VALUES (?, (SELECT COALESCE(MAX(position), -1) + 1 FROM programs)) RETURNING id`, name).Scan(&id)
		if err != nil {
			return err
		}
		for i := range sets {
			if _, err := tx.ExecContext(ctx, `INSERT INTO sets (program_id, name, position) VALUES (?, ?, ?)`,
				id, fmt.Sprintf("Set %d", i+1), i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Program{}, err
	}
	return s.GetProgram(ctx, id)
}

func (s *Store) RenameProgram(ctx context.Context, id int64, name string) error {
	return checkAffected(s.db.ExecContext(ctx, `UPDATE programs SET name = ? WHERE id = ?`, name, id))
}

func (s *Store) DeleteProgram(ctx context.Context, id int64) error {
	return checkAffected(s.db.ExecContext(ctx, `DELETE FROM programs WHERE id = ?`, id))
}

func (s *Store) GetProgram(ctx context.Context, id int64) (Program, error) {
	p := Program{Sets: []Set{}}
	err := s.db.QueryRowContext(ctx, `SELECT id, name FROM programs WHERE id = ?`, id).Scan(&p.ID, &p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return Program{}, ErrNotFound
	}
	if err != nil {
		return Program{}, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT st.id, st.name, i.id, i.song_id, sg.title
		 FROM sets st
		 LEFT JOIN set_items i ON i.set_id = st.id
		 LEFT JOIN songs sg ON sg.id = i.song_id
		 WHERE st.program_id = ?
		 ORDER BY st.position, st.id, i.position, i.id`, id)
	if err != nil {
		return Program{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var setID int64
		var setName string
		var itemID, songID sql.NullInt64
		var title sql.NullString
		if err := rows.Scan(&setID, &setName, &itemID, &songID, &title); err != nil {
			return Program{}, err
		}
		if n := len(p.Sets); n == 0 || p.Sets[n-1].ID != setID {
			p.Sets = append(p.Sets, Set{ID: setID, Name: setName, Items: []Item{}})
		}
		if itemID.Valid {
			last := &p.Sets[len(p.Sets)-1]
			last.Items = append(last.Items, Item{ID: itemID.Int64, SongID: songID.Int64, Title: title.String})
		}
	}
	return p, rows.Err()
}

// PlayOrder returns the program's item IDs in the order the footswitch walks
// through them: sets in order, items in order.
func (p Program) PlayOrder() []int64 {
	var ids []int64
	for _, st := range p.Sets {
		for _, it := range st.Items {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

func (s *Store) AddSet(ctx context.Context, programID int64, name string) (Set, error) {
	st := Set{Name: name, Items: []Item{}}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO sets (program_id, name, position)
		 VALUES (?, ?, (SELECT COALESCE(MAX(position), -1) + 1 FROM sets WHERE program_id = ?))
		 RETURNING id`, programID, name, programID).Scan(&st.ID)
	if isForeignKeyErr(err) {
		return Set{}, ErrNotFound
	}
	return st, err
}

func (s *Store) RenameSet(ctx context.Context, id int64, name string) error {
	return checkAffected(s.db.ExecContext(ctx, `UPDATE sets SET name = ? WHERE id = ?`, name, id))
}

func (s *Store) DeleteSet(ctx context.Context, id int64) error {
	return checkAffected(s.db.ExecContext(ctx, `DELETE FROM sets WHERE id = ?`, id))
}

// MoveSet moves a set to index within its program.
func (s *Store) MoveSet(ctx context.Context, id int64, index int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var programID int64
		err := tx.QueryRowContext(ctx, `SELECT program_id FROM sets WHERE id = ?`, id).Scan(&programID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ids, err := orderedIDs(ctx, tx, `SELECT id FROM sets WHERE program_id = ? AND id != ? ORDER BY position, id`, programID, id)
		if err != nil {
			return err
		}
		return renumber(ctx, tx, "sets", insertAt(ids, id, index))
	})
}

// AddItems appends songs to the end of a set, in the given order.
func (s *Store) AddItems(ctx context.Context, setID int64, songIDs []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var next int
		err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(position), -1) + 1 FROM set_items WHERE set_id = ?`, setID).Scan(&next)
		if err != nil {
			return err
		}
		for i, songID := range songIDs {
			_, err := tx.ExecContext(ctx, `INSERT INTO set_items (set_id, song_id, position) VALUES (?, ?, ?)`,
				setID, songID, next+i)
			if isForeignKeyErr(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RemoveItem(ctx context.Context, id int64) error {
	return checkAffected(s.db.ExecContext(ctx, `DELETE FROM set_items WHERE id = ?`, id))
}

// MoveItem moves an item to index within toSetID, which may be another set
// of the same program. This is what a drag and drop maps to.
func (s *Store) MoveItem(ctx context.Context, id, toSetID int64, index int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var fromSetID, fromProgram, toProgram int64
		err := tx.QueryRowContext(ctx,
			`SELECT i.set_id, st.program_id FROM set_items i JOIN sets st ON st.id = i.set_id WHERE i.id = ?`, id).
			Scan(&fromSetID, &fromProgram)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT program_id FROM sets WHERE id = ?`, toSetID).Scan(&toProgram)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if fromProgram != toProgram {
			return fmt.Errorf("move item %d: set %d belongs to another program", id, toSetID)
		}
		target, err := orderedIDs(ctx, tx,
			`SELECT id FROM set_items WHERE set_id = ? AND id != ? ORDER BY position, id`, toSetID, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE set_items SET set_id = ? WHERE id = ?`, toSetID, id); err != nil {
			return err
		}
		if err := renumber(ctx, tx, "set_items", insertAt(target, id, index)); err != nil {
			return err
		}
		if fromSetID == toSetID {
			return nil
		}
		source, err := orderedIDs(ctx, tx, `SELECT id FROM set_items WHERE set_id = ? ORDER BY position, id`, fromSetID)
		if err != nil {
			return err
		}
		return renumber(ctx, tx, "set_items", source)
	})
}

func orderedIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func insertAt(ids []int64, id int64, index int) []int64 {
	index = min(max(index, 0), len(ids))
	out := make([]int64, 0, len(ids)+1)
	out = append(out, ids[:index]...)
	out = append(out, id)
	return append(out, ids[index:]...)
}

// renumber is only called with the constant table names "sets" and
// "set_items".
func renumber(ctx context.Context, tx *sql.Tx, table string, ids []int64) error {
	for pos, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET position = ? WHERE id = ?`, pos, id); err != nil {
			return err
		}
	}
	return nil
}

func isForeignKeyErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}
