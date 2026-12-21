// Package web serves the phone UI, the display page and the JSON API.
package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"teleprompter/internal/lyrics"
	"teleprompter/internal/store"
)

//go:embed static
var staticFS embed.FS

type Server struct {
	store    *store.Store
	pdf      lyrics.PDF
	dataDir  string
	mediaDir string
	log      *slog.Logger
	hub      *Hub
	sys      System
	started  time.Time

	// mu serialises changes to the display position so footswitch presses
	// and phone edits can't interleave between read and write.
	mu sync.Mutex
	// layout is the box display's page layout of the current item.
	layout layout
}

type layout struct {
	itemID  int64
	anchors []int // first line index of each page
}

func New(st *store.Store, pdf lyrics.PDF, dataDir string, log *slog.Logger) *Server {
	return &Server{
		store:    st,
		pdf:      pdf,
		dataDir:  dataDir,
		mediaDir: filepath.Join(dataDir, "songs"),
		started:  time.Now(),
		log:      log,
		hub:      NewHub(),
	}
}

func (s *Server) Hub() *Hub { return s.hub }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /events", s.hub)

	mux.HandleFunc("GET /api/songs", s.listSongs)
	mux.HandleFunc("POST /api/songs", s.createSong)
	mux.HandleFunc("POST /api/songs/upload", s.uploadSongs)
	mux.HandleFunc("GET /api/songs/{id}", s.getSong)
	mux.HandleFunc("PUT /api/songs/{id}", s.updateSong)
	mux.HandleFunc("DELETE /api/songs/{id}", s.deleteSong)
	mux.HandleFunc("GET /api/songs/{id}/view", s.getSongView)
	mux.HandleFunc("GET /api/songs/{id}/pdf", s.songPDF)
	mux.HandleFunc("GET /api/songs/{id}/pages/{n}", s.songPage)

	mux.HandleFunc("GET /api/singers", s.listSingers)
	mux.HandleFunc("POST /api/singers", s.saveSinger)
	mux.HandleFunc("DELETE /api/singers/{id}", s.deleteSinger)

	mux.HandleFunc("GET /api/programs", s.listPrograms)
	mux.HandleFunc("POST /api/programs", s.createProgram)
	mux.HandleFunc("GET /api/programs/{id}", s.getProgram)
	mux.HandleFunc("PATCH /api/programs/{id}", s.renameProgram)
	mux.HandleFunc("DELETE /api/programs/{id}", s.deleteProgram)
	mux.HandleFunc("POST /api/programs/{id}/activate", s.activateProgram)
	mux.HandleFunc("POST /api/programs/{id}/sets", s.addSet)
	mux.HandleFunc("PATCH /api/sets/{id}", s.renameSet)
	mux.HandleFunc("DELETE /api/sets/{id}", s.deleteSet)
	mux.HandleFunc("POST /api/sets/{id}/move", s.moveSet)
	mux.HandleFunc("POST /api/sets/{id}/items", s.addItems)
	mux.HandleFunc("DELETE /api/items/{id}", s.removeItem)
	mux.HandleFunc("POST /api/items/{id}/move", s.moveItem)

	mux.HandleFunc("GET /api/display", s.getDisplay)
	mux.HandleFunc("POST /api/display/action", s.displayAction)
	mux.HandleFunc("POST /api/display/goto", s.displayGoto)
	mux.HandleFunc("POST /api/display/font", s.displayFont)
	mux.HandleFunc("POST /api/display/layout", s.displayLayout)
	mux.HandleFunc("POST /api/display/theme", s.displayTheme)

	mux.HandleFunc("GET /api/status", s.getStatus)
	mux.HandleFunc("GET /api/diagnostics", s.diagnostics)
	mux.HandleFunc("GET /api/backup", s.backup)
	mux.HandleFunc("POST /api/restore", s.restore)

	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /display", serveFile(static, "display.html"))
	mux.HandleFunc("GET /status", serveFile(static, "status.html"))
	mux.HandleFunc("GET /{$}", serveFile(static, "index.html"))
	return mux
}

func serveFile(fsys fs.FS, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, fsys, name)
	}
}

// changed reconciles the display with the edit that was just made and tells
// all clients to refetch.
func (s *Server) changed(ctx context.Context) {
	s.mu.Lock()
	_, _, err := s.reconcile(ctx)
	s.mu.Unlock()
	if err != nil {
		s.log.Error("reconcile display", "err", err)
	}
	s.hub.Publish()
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, badRequest("invalid " + name)
	}
	return id, nil
}

type badRequest string

func (e badRequest) Error() string { return string(e) }

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return badRequest("invalid json: " + err.Error())
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeCached answers a GET with an ETag. Clients refetch on every change
// event, so unchanged data costs a 304 instead of a full body over the
// stage Wi-Fi.
func writeCached(w http.ResponseWriter, r *http.Request, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var br badRequest
	switch {
	case errors.As(err, &br):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": br.Error()})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

func ok(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) }
