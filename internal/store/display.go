package store

import (
	"context"
	"database/sql"
)

// Display is the box screen's position. It is persisted so a reboot during
// a gig comes back on the same song.
type Display struct {
	ProgramID int64 `json:"programId"` // 0 when no program is active
	ItemID    int64 `json:"itemId"`
	Page      int   `json:"page"`
	// LastIndex is the item's index in the play order, used to recover when
	// the item is removed.
	LastIndex int `json:"lastIndex"`
	// Pages is the page count the box display reported for ItemID.
	Pages     int     `json:"pages"`
	FontScale float64 `json:"fontScale"`
	// Theme is "dark" (light text on black, for stages) or "light" (for
	// daylight).
	Theme string `json:"theme"`
}

func (s *Store) GetDisplay(ctx context.Context) (Display, error) {
	var d Display
	var programID sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT program_id, item_id, page, last_index, pages, font_scale, theme FROM display_state WHERE id = 1`).
		Scan(&programID, &d.ItemID, &d.Page, &d.LastIndex, &d.Pages, &d.FontScale, &d.Theme)
	d.ProgramID = programID.Int64
	return d, err
}

func (s *Store) SaveDisplay(ctx context.Context, d Display) error {
	var programID sql.NullInt64
	if d.ProgramID != 0 {
		programID = sql.NullInt64{Int64: d.ProgramID, Valid: true}
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE display_state SET program_id = ?, item_id = ?, page = ?, last_index = ?, pages = ?, font_scale = ?, theme = ?
		 WHERE id = 1`, programID, d.ItemID, d.Page, d.LastIndex, d.Pages, d.FontScale, d.Theme)
	return err
}
