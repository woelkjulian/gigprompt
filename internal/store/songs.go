package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type Song struct {
	ID    int64    `json:"id"`
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Tags  []string `json:"tags"`
	// MediaDir holds the original PDF and its rendered page images.
	MediaDir string `json:"-"`
	PDFPages int    `json:"pdfPages"`
	// ShowPDF displays the original PDF instead of the extracted text.
	ShowPDF bool `json:"showPdf"`
	// FontScale overrides the display's global font scale when set.
	FontScale *float64 `json:"fontScale,omitempty"`
	UpdatedAt string   `json:"updatedAt"`
}

const songCols = `id, title, body, tags, media_dir, pdf_pages, show_pdf, font_scale, updated_at`

func scanSong(row interface{ Scan(...any) error }) (Song, error) {
	var s Song
	var tags string
	err := row.Scan(&s.ID, &s.Title, &s.Body, &tags, &s.MediaDir, &s.PDFPages, &s.ShowPDF, &s.FontScale, &s.UpdatedAt)
	if err != nil {
		return Song{}, err
	}
	if err := json.Unmarshal([]byte(tags), &s.Tags); err != nil {
		return Song{}, err
	}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	return s, nil
}

func encodeTags(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func (s *Store) CreateSong(ctx context.Context, song Song) (Song, error) {
	row := s.db.QueryRowContext(ctx,
		`INSERT INTO songs (title, body, tags, media_dir, pdf_pages, show_pdf, font_scale)
		 VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING `+songCols,
		song.Title, song.Body, encodeTags(song.Tags), song.MediaDir, song.PDFPages, song.ShowPDF, song.FontScale)
	return scanSong(row)
}

// UpdateSong overwrites the editable fields; MediaDir and PDFPages are left untouched.
func (s *Store) UpdateSong(ctx context.Context, song Song) (Song, error) {
	row := s.db.QueryRowContext(ctx,
		`UPDATE songs SET title = ?, body = ?, tags = ?, show_pdf = ?, font_scale = ?,
		        updated_at = strftime('%Y-%m-%dT%H:%M:%SZ','now')
		 WHERE id = ? RETURNING `+songCols,
		song.Title, song.Body, encodeTags(song.Tags), song.ShowPDF, song.FontScale, song.ID)
	got, err := scanSong(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Song{}, ErrNotFound
	}
	return got, err
}

func (s *Store) GetSong(ctx context.Context, id int64) (Song, error) {
	got, err := scanSong(s.db.QueryRowContext(ctx, `SELECT `+songCols+` FROM songs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Song{}, ErrNotFound
	}
	return got, err
}

func (s *Store) ListSongs(ctx context.Context) ([]Song, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+songCols+` FROM songs ORDER BY title COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	songs := []Song{}
	for rows.Next() {
		song, err := scanSong(rows)
		if err != nil {
			return nil, err
		}
		songs = append(songs, song)
	}
	return songs, rows.Err()
}

// DeleteSong removes the song and every set item that refers to it. It
// returns the deleted song so the caller can remove its media dir.
func (s *Store) DeleteSong(ctx context.Context, id int64) (Song, error) {
	got, err := scanSong(s.db.QueryRowContext(ctx, `DELETE FROM songs WHERE id = ? RETURNING `+songCols, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Song{}, ErrNotFound
	}
	return got, err
}

type Singer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (s *Store) ListSingers(ctx context.Context) ([]Singer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, color FROM singers ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	singers := []Singer{}
	for rows.Next() {
		var sg Singer
		if err := rows.Scan(&sg.ID, &sg.Name, &sg.Color); err != nil {
			return nil, err
		}
		singers = append(singers, sg)
	}
	return singers, rows.Err()
}

// SaveSinger creates the singer, or updates the colour of an existing one
// with the same name (case-insensitive).
func (s *Store) SaveSinger(ctx context.Context, name, color string) (Singer, error) {
	var sg Singer
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO singers (name, color) VALUES (?, ?)
		 ON CONFLICT (name) DO UPDATE SET color = excluded.color
		 RETURNING id, name, color`, name, color).Scan(&sg.ID, &sg.Name, &sg.Color)
	return sg, err
}

func (s *Store) DeleteSinger(ctx context.Context, id int64) error {
	return checkAffected(s.db.ExecContext(ctx, `DELETE FROM singers WHERE id = ?`, id))
}
