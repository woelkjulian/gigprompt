package web

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gigprompt/internal/diag"
	"gigprompt/internal/footswitch"
)

const maxRestoreBytes = 4 << 30

// System is what the status page needs beyond the store.
type System struct {
	Version    string
	LogDir     string
	Footswitch func() footswitch.Status // nil when disabled
}

func (s *Server) SetSystem(sys System) { s.sys = sys }

type check struct {
	Name   string `json:"name"`
	State  string `json:"state"` // ok, warn, bad
	Detail string `json:"detail"`
}

type statusView struct {
	Version    string             `json:"version"`
	Hostname   string             `json:"hostname"`
	Model      string             `json:"model"`
	StartedAt  time.Time          `json:"startedAt"`
	DataDir    string             `json:"dataDir"`
	DataFree   uint64             `json:"dataFree"`
	DataTotal  uint64             `json:"dataTotal"`
	CPUTemp    *float64           `json:"cpuTemp,omitempty"`
	Throttle   *diag.Throttle     `json:"throttle,omitempty"`
	Footswitch *footswitch.Status `json:"footswitch,omitempty"`
	Clients    map[string]int     `json:"clients"`
	Display    struct {
		Program string `json:"program"`
		Set     string `json:"set"`
		Song    string `json:"song"`
		Page    int    `json:"page"`
		Pages   int    `json:"pages"`
	} `json:"display"`
	Checks []check `json:"checks"`
}

func (s *Server) status(ctx context.Context) statusView {
	v := statusView{
		Version: s.sys.Version, Model: diag.Model(), StartedAt: s.started,
		DataDir: s.dataDir, Clients: s.hub.Clients(), Checks: []check{},
	}
	v.Hostname, _ = os.Hostname()
	add := func(name, state, detail string) { v.Checks = append(v.Checks, check{name, state, detail}) }

	if dv, err := s.view(ctx); err != nil {
		add("Database", "bad", err.Error())
	} else {
		v.Display.Program, v.Display.Set, v.Display.Page, v.Display.Pages = dv.ProgramName, dv.SetName, dv.Page+1, dv.Pages
		if dv.Song != nil {
			v.Display.Song = dv.Song.Title
		}
	}

	if v.Clients["box"] > 0 {
		add("Stage screen", "ok", "connected")
	} else {
		add("Stage screen", "bad", "the display page in the box is not connected")
	}

	if s.sys.Footswitch != nil {
		fs := s.sys.Footswitch()
		v.Footswitch = &fs
		switch {
		case len(fs.Devices) > 0:
			add("Footswitch", "ok", strings.Join(fs.Devices, ", "))
		case fs.Error != "":
			add("Footswitch", "bad", fs.Error)
		default:
			add("Footswitch", "bad", "not detected — check the USB cable; phone controls still work")
		}
	}

	if runtime.GOOS == "linux" {
		sep, err := diag.SeparateDevice(s.dataDir)
		switch {
		case err == nil && sep:
			add("Data stick", "ok", "songs are stored on the USB stick")
		case diag.RootIsOverlay():
			add("Data stick", "bad", "no GIGPROMPT stick — changes will be lost at power-off")
		default:
			add("Data stick", "warn", "songs are stored on the SD card — plug in the GIGPROMPT stick")
		}
	}

	if free, total, err := diag.DiskFree(s.dataDir); err == nil {
		v.DataFree, v.DataTotal = free, total
		if free < 200<<20 {
			add("Free space", "warn", fmt.Sprintf("%d MB left", free>>20))
		} else {
			add("Free space", "ok", fmt.Sprintf("%.1f GB free", float64(free)/(1<<30)))
		}
	}

	if t, ok := diag.CPUTemp(); ok {
		v.CPUTemp = &t
		state := "ok"
		if t >= 80 {
			state = "bad"
		} else if t >= 70 {
			state = "warn"
		}
		add("Temperature", state, fmt.Sprintf("%.0f °C", t))
	}

	th, err := diag.ReadThrottled(ctx)
	switch {
	case err != nil:
		add("Power", "warn", err.Error())
	case th == nil: // not a Pi
	case len(th.Now) > 0:
		v.Throttle = th
		add("Power", "bad", "now: "+strings.Join(th.Now, ", ")+" — use the official power supply")
	case len(th.Past) > 0:
		v.Throttle = th
		add("Power", "warn", "since boot: "+strings.Join(th.Past, ", "))
	default:
		v.Throttle = th
		add("Power", "ok", "no under-voltage since boot")
	}
	return v
}

func (s *Server) getStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.status(r.Context()))
}

func (s *Server) downloadName(kind string) string {
	host, _ := os.Hostname()
	return fmt.Sprintf("gigprompt-%s-%s-%s.zip", kind, host, time.Now().Format("20060102-150405"))
}

// diagnostics returns logs and system state, but no song data, so it is
// small enough to send by messenger.
func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	files := map[string]string{"config.toml": filepath.Join(s.dataDir, "config.toml")}
	if s.sys.LogDir != "" {
		logs, _ := filepath.Glob(filepath.Join(s.sys.LogDir, "*"))
		for _, l := range logs {
			files["logs/"+filepath.Base(l)] = l
		}
	}
	status, _ := json.MarshalIndent(s.status(r.Context()), "", "  ")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", s.downloadName("diag")))
	s.log.Info("diagnostics downloaded", "remote", r.RemoteAddr)
	if err := diag.Diagnostics(r.Context(), w, files, map[string][]byte{"status.json": status}); err != nil {
		s.log.Error("write diagnostics", "err", err)
	}
}

func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", s.downloadName("backup")))
	if err := s.writeBackup(r.Context(), w); err != nil {
		// Headers are gone; the client gets a truncated zip.
		s.log.Error("write backup", "err", err)
		return
	}
	s.log.Info("backup downloaded", "remote", r.RemoteAddr)
}

func (s *Server) writeBackup(ctx context.Context, w io.Writer) error {
	tmp, err := os.MkdirTemp(s.dataDir, ".backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	db := filepath.Join(tmp, "gigprompt.db")
	if err := s.store.Snapshot(ctx, db); err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	if err := diag.AddFile(zw, "gigprompt.db", db); err != nil {
		return err
	}
	if err := diag.AddFile(zw, "config.toml", filepath.Join(s.dataDir, "config.toml")); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := diag.AddDir(zw, "songs", s.mediaDir); err != nil && !os.IsNotExist(err) {
		return err
	}
	return zw.Close()
}

var backupEntry = regexp.MustCompile(`^(gigprompt\.db|config\.toml|songs/[0-9a-f]+/(original\.pdf|page-[0-9]+\.png))$`)

var restoreMu sync.Mutex

// restore replaces all songs, programs, singers and the config with a
// backup zip, after saving a safety backup of the current state.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	if !restoreMu.TryLock() {
		s.writeErr(w, r, badRequest("a restore is already running"))
		return
	}
	defer restoreMu.Unlock()

	tmp, err := os.MkdirTemp(s.dataDir, ".restore-")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	defer os.RemoveAll(tmp)

	upload := filepath.Join(tmp, "upload.zip")
	if err := saveUpload(r, w, upload); err != nil {
		s.writeErr(w, r, err)
		return
	}
	zr, err := zip.OpenReader(upload)
	if err != nil {
		s.writeErr(w, r, badRequest("not a zip file"))
		return
	}
	defer zr.Close()
	unpacked := filepath.Join(tmp, "data")
	if _, err := diag.Extract(&zr.Reader, unpacked, maxRestoreBytes, backupEntry.MatchString); err != nil {
		s.writeErr(w, r, badRequest("invalid backup: "+err.Error()))
		return
	}
	if _, err := os.Stat(filepath.Join(unpacked, "gigprompt.db")); err != nil {
		s.writeErr(w, r, badRequest("invalid backup: gigprompt.db is missing"))
		return
	}

	safety, err := s.safetyBackup(r.Context())
	if err != nil {
		s.writeErr(w, r, fmt.Errorf("safety backup failed, nothing was changed: %w", err))
		return
	}
	if err := s.store.RestoreFrom(r.Context(), filepath.Join(unpacked, "gigprompt.db")); err != nil {
		s.writeErr(w, r, badRequest("restore failed, nothing was changed: "+err.Error()))
		return
	}
	if err := s.swapMedia(filepath.Join(unpacked, "songs")); err != nil {
		s.writeErr(w, r, fmt.Errorf("songs restored but PDF files could not be replaced (safety backup %s): %w", safety, err))
		return
	}
	configRestored := false
	if _, err := os.Stat(filepath.Join(unpacked, "config.toml")); err == nil {
		if err := os.Rename(filepath.Join(unpacked, "config.toml"), filepath.Join(s.dataDir, "config.toml")); err != nil {
			s.log.Warn("restore config", "err", err)
		} else {
			configRestored = true
		}
	}

	s.mu.Lock()
	s.layout = layout{}
	s.mu.Unlock()
	s.changed(r.Context())
	s.log.Info("backup restored", "safetyBackup", safety, "configRestored", configRestored)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "safetyBackup": filepath.Base(safety), "configRestored": configRestored})
}

// saveUpload streams the multipart field "file" to path without buffering
// it in memory or /tmp.
func saveUpload(r *http.Request, w http.ResponseWriter, path string) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRestoreBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("invalid upload: " + err.Error())
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return badRequest("no file uploaded")
		}
		if err != nil {
			return badRequest("invalid upload: " + err.Error())
		}
		if part.FormName() != "file" {
			continue
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, part)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

const keepSafetyBackups = 5

func (s *Server) safetyBackup(ctx context.Context) (string, error) {
	dir := filepath.Join(s.dataDir, "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "before-restore-"+time.Now().Format("20060102-150405")+".zip")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	err = s.writeBackup(ctx, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "before-restore-*.zip"))
	slices.Sort(old)
	for len(old) > keepSafetyBackups {
		os.Remove(old[0])
		old = old[1:]
	}
	return path, nil
}

func (s *Server) swapMedia(newDir string) error {
	if _, err := os.Stat(newDir); os.IsNotExist(err) {
		if err := os.MkdirAll(newDir, 0o755); err != nil {
			return err
		}
	}
	old := s.mediaDir + ".old"
	os.RemoveAll(old)
	if err := os.Rename(s.mediaDir, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(newDir, s.mediaDir); err != nil {
		os.Rename(old, s.mediaDir)
		return err
	}
	return os.RemoveAll(old)
}
