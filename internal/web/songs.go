package web

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"teleprompter/internal/lyrics"
	"teleprompter/internal/store"
)

const (
	maxUploadFile  = 30 << 20
	maxUploadTotal = 300 << 20
)

func (s *Server) listSongs(w http.ResponseWriter, r *http.Request) {
	songs, err := s.store.ListSongs(r.Context())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeCached(w, r, songs)
}

func (s *Server) getSong(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	song, err := s.store.GetSong(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, song)
}

type songInput struct {
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Tags      []string `json:"tags"`
	ShowPDF   bool     `json:"showPdf"`
	FontScale *float64 `json:"fontScale"`
}

func (in songInput) validate() error {
	if strings.TrimSpace(in.Title) == "" {
		return badRequest("title is required")
	}
	if in.FontScale != nil && (*in.FontScale < 0.3 || *in.FontScale > 4) {
		return badRequest("fontScale must be between 0.3 and 4")
	}
	return nil
}

// createSong adds a typed-in song without a PDF.
func (s *Server) createSong(w http.ResponseWriter, r *http.Request) {
	var in songInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := in.validate(); err != nil {
		s.writeErr(w, r, err)
		return
	}
	song, err := s.store.CreateSong(r.Context(), store.Song{
		Title: strings.TrimSpace(in.Title), Body: in.Body, Tags: in.Tags, FontScale: in.FontScale,
	})
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("song created", "id", song.ID, "title", song.Title)
	s.changed(r.Context())
	writeJSON(w, http.StatusCreated, song)
}

func (s *Server) updateSong(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	var in songInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, r, err)
		return
	}
	if err := in.validate(); err != nil {
		s.writeErr(w, r, err)
		return
	}
	song, err := s.store.UpdateSong(r.Context(), store.Song{
		ID: id, Title: strings.TrimSpace(in.Title), Body: in.Body, Tags: in.Tags,
		ShowPDF: in.ShowPDF, FontScale: in.FontScale,
	})
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.log.Info("song updated", "id", id, "title", song.Title)
	s.changed(r.Context())
	writeJSON(w, http.StatusOK, song)
}

func (s *Server) deleteSong(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	song, err := s.store.DeleteSong(r.Context(), id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if song.MediaDir != "" {
		if err := os.RemoveAll(filepath.Join(s.mediaDir, song.MediaDir)); err != nil {
			s.log.Warn("remove song media", "id", id, "err", err)
		}
	}
	s.log.Info("song deleted", "id", id, "title", song.Title)
	s.changed(r.Context())
	ok(w)
}

func (s *Server) songPDF(w http.ResponseWriter, r *http.Request) {
	song, ok := s.songWithMedia(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", song.Title+".pdf"))
	http.ServeFile(w, r, filepath.Join(s.mediaDir, song.MediaDir, "original.pdf"))
}

func (s *Server) songPage(w http.ResponseWriter, r *http.Request) {
	song, ok := s.songWithMedia(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 || n > song.PDFPages {
		s.writeErr(w, r, store.ErrNotFound)
		return
	}
	// Page images never change for a given media dir.
	w.Header().Set("Cache-Control", "max-age=31536000, immutable")
	http.ServeFile(w, r, lyrics.PageImage(filepath.Join(s.mediaDir, song.MediaDir), n))
}

func (s *Server) songWithMedia(w http.ResponseWriter, r *http.Request) (store.Song, bool) {
	id, err := pathID(r, "id")
	if err != nil {
		s.writeErr(w, r, err)
		return store.Song{}, false
	}
	song, err := s.store.GetSong(r.Context(), id)
	if err == nil && song.MediaDir == "" {
		err = store.ErrNotFound
	}
	if err != nil {
		s.writeErr(w, r, err)
		return store.Song{}, false
	}
	return song, true
}

type uploadResult struct {
	Songs  []store.Song  `json:"songs"`
	Errors []uploadError `json:"errors"`
}

type uploadError struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// uploadSongs imports any number of PDFs from the multipart field "files".
// With an optional "setId" field the new songs are appended to that set in
// upload order. A broken file does not stop the others.
func (s *Server) uploadSongs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadTotal)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.writeErr(w, r, badRequest("invalid upload: "+err.Error()))
		return
	}
	defer r.MultipartForm.RemoveAll()

	var setID int64
	if v := r.FormValue("setId"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			s.writeErr(w, r, badRequest("invalid setId"))
			return
		}
		setID = id
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		s.writeErr(w, r, badRequest("no files"))
		return
	}

	res := uploadResult{Songs: []store.Song{}, Errors: []uploadError{}}
	var ids []int64
	for _, fh := range files {
		song, err := s.importPDF(r, fh)
		if err != nil {
			s.log.Warn("pdf import failed", "file", fh.Filename, "err", err)
			res.Errors = append(res.Errors, uploadError{File: fh.Filename, Error: err.Error()})
			continue
		}
		s.log.Info("pdf imported", "file", fh.Filename, "id", song.ID, "title", song.Title,
			"hasText", !song.ShowPDF, "pages", song.PDFPages)
		res.Songs = append(res.Songs, song)
		ids = append(ids, song.ID)
	}
	if setID != 0 && len(ids) > 0 {
		if err := s.store.AddItems(r.Context(), setID, ids); err != nil {
			s.log.Warn("add uploaded songs to set", "setId", setID, "err", err)
			res.Errors = append(res.Errors, uploadError{Error: "songs were imported but not added to the set: " + err.Error()})
		}
	}
	if len(ids) > 0 {
		s.changed(r.Context())
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) importPDF(r *http.Request, fh *multipart.FileHeader) (store.Song, error) {
	if fh.Size > maxUploadFile {
		return store.Song{}, fmt.Errorf("file is larger than %d MB", maxUploadFile>>20)
	}
	f, err := fh.Open()
	if err != nil {
		return store.Song{}, err
	}
	defer f.Close()
	head := make([]byte, 5)
	if _, err := io.ReadFull(f, head); err != nil || !bytes.Equal(head, []byte("%PDF-")) {
		return store.Song{}, fmt.Errorf("not a PDF")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return store.Song{}, err
	}

	name, err := randomName()
	if err != nil {
		return store.Song{}, err
	}
	dir := filepath.Join(s.mediaDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return store.Song{}, err
	}
	song, err := s.importInto(r, f, fh.Filename, dir)
	if err != nil {
		os.RemoveAll(dir)
		return store.Song{}, err
	}
	song.MediaDir = name
	return s.store.CreateSong(r.Context(), song)
}

func (s *Server) importInto(r *http.Request, src io.Reader, filename, dir string) (store.Song, error) {
	pdfPath := filepath.Join(dir, "original.pdf")
	dst, err := os.Create(pdfPath)
	if err != nil {
		return store.Song{}, err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return store.Song{}, err
	}
	if err := dst.Close(); err != nil {
		return store.Song{}, err
	}
	ex, err := s.pdf.Extract(r.Context(), pdfPath, filename)
	if err != nil {
		return store.Song{}, fmt.Errorf("could not read PDF: %w", err)
	}
	pages, err := s.pdf.Render(r.Context(), pdfPath, dir)
	if err != nil {
		// Text is still usable; only the PDF fallback view is missing.
		s.log.Warn("pdf render failed", "file", filename, "err", err)
		pages = 0
	}
	if !ex.HasText && pages == 0 {
		return store.Song{}, fmt.Errorf("PDF has neither text nor renderable pages")
	}
	return store.Song{Title: ex.Title, Body: ex.Body, ShowPDF: !ex.HasText, PDFPages: pages}, nil
}

func randomName() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
