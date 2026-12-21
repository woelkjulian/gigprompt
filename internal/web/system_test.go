package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"teleprompter/internal/store"
	"teleprompter/internal/testpdf"
)

func (e *env) uploadPDF(name string, pages ...[]string) store.Song {
	e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	w, _ := mw.CreateFormFile("files", name)
	w.Write(testpdf.Build("", pages...))
	mw.Close()
	resp, err := http.Post(e.ts.URL+"/api/songs/upload", mw.FormDataContentType(), &body)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var res uploadResult
	json.NewDecoder(resp.Body).Decode(&res)
	if len(res.Songs) != 1 {
		e.t.Fatalf("upload: %+v", res)
	}
	return res.Songs[0]
}

func (e *env) download(path string) []byte {
	e.t.Helper()
	resp, err := http.Get(e.ts.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		e.t.Fatalf("GET %s: %d %s", path, resp.StatusCode, b)
	}
	return b
}

func (e *env) restore(data []byte) (*http.Response, string) {
	e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	w, _ := mw.CreateFormFile("file", "backup.zip")
	w.Write(data)
	mw.Close()
	resp, err := http.Post(e.ts.URL+"/api/restore", mw.FormDataContentType(), &body)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func zipNames(t *testing.T, data []byte) map[string]bool {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range r.File {
		names[f.Name] = true
	}
	return names
}

func TestBackupRestoreRoundTrip(t *testing.T) {
	e := newEnv(t)
	song := e.uploadPDF("Hello.pdf", []string{"hello"}, []string{"again"})
	p, _ := e.gig()
	e.call("POST", "/api/singers", map[string]any{"name": "Anna", "color": "#ff0000"}, 200, nil)

	backup := e.download("/api/backup")
	names := zipNames(t, backup)
	pages, originals := 0, 0
	for n := range names {
		if strings.HasPrefix(n, "songs/") && strings.HasSuffix(n, "/page-2.png") {
			pages++
		}
		if strings.HasPrefix(n, "songs/") && strings.HasSuffix(n, "/original.pdf") {
			originals++
		}
	}
	if !names["prompter.db"] || pages != 1 || originals != 1 {
		t.Fatalf("backup content: %v", names)
	}

	// Lose everything, then restore.
	e.call("DELETE", fmt.Sprintf("/api/songs/%d", song.ID), nil, 200, nil)
	e.call("DELETE", fmt.Sprintf("/api/programs/%d", p.ID), nil, 200, nil)
	e.song("Created after backup", "")

	resp, body := e.restore(backup)
	if resp.StatusCode != 200 {
		t.Fatalf("restore: %d %s", resp.StatusCode, body)
	}
	var songs []store.Song
	e.call("GET", "/api/songs", nil, 200, &songs)
	titles := []string{}
	for _, s := range songs {
		titles = append(titles, s.Title)
	}
	if strings.Join(titles, ",") != "A,B,C,Hello" {
		t.Errorf("songs after restore: %v", titles)
	}
	e.call("GET", fmt.Sprintf("/api/songs/%d/pages/2", song.ID), nil, 200, nil)
	var got store.Program
	e.call("GET", fmt.Sprintf("/api/programs/%d", p.ID), nil, 200, &got)
	if len(got.Sets) != 2 || len(got.Sets[0].Items) != 2 {
		t.Errorf("program after restore: %+v", got)
	}
	if v := e.display(); v.ProgramID != p.ID {
		t.Errorf("display after restore: %+v", v)
	}

	safety, _ := filepath.Glob(filepath.Join(e.srv.dataDir, "backups", "before-restore-*.zip"))
	if len(safety) != 1 {
		t.Errorf("safety backups: %v", safety)
	}
}

func TestRestoreRejectsBadBackups(t *testing.T) {
	e := newEnv(t)
	e.song("Keep me", "")

	zipWith := func(files map[string]string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for n, c := range files {
			w, _ := zw.Create(n)
			w.Write([]byte(c))
		}
		zw.Close()
		return buf.Bytes()
	}
	for name, data := range map[string][]byte{
		"not a zip":     []byte("hello"),
		"no database":   zipWith(map[string]string{"config.toml": ""}),
		"zip slip":      zipWith(map[string]string{"prompter.db": "x", "../../evil": "x"}),
		"foreign file":  zipWith(map[string]string{"prompter.db": "x", "songs/abc/run.sh": "x"}),
		"broken sqlite": zipWith(map[string]string{"prompter.db": strings.Repeat("not sqlite ", 50)}),
	} {
		resp, body := e.restore(data)
		if resp.StatusCode != 400 {
			t.Errorf("%s: status %d %s", name, resp.StatusCode, body)
		}
	}
	var songs []store.Song
	e.call("GET", "/api/songs", nil, 200, &songs)
	if len(songs) != 1 || songs[0].Title != "Keep me" {
		t.Errorf("data changed by rejected restores: %+v", songs)
	}
}

func TestDiagnosticsHasNoSongData(t *testing.T) {
	e := newEnv(t)
	e.uploadPDF("Secret.pdf", []string{"secret lyrics"})
	names := zipNames(t, e.download("/api/diagnostics"))
	if !names["status.json"] || !names["config.toml"] && !names["missing.txt"] {
		t.Errorf("diagnostics content: %v", names)
	}
	for n := range names {
		if strings.HasPrefix(n, "songs/") || strings.HasSuffix(n, ".db") {
			t.Errorf("song data in diagnostics: %s", n)
		}
	}
}

func TestStatusOffPi(t *testing.T) {
	e := newEnv(t)
	var v statusView
	e.call("GET", "/api/status", nil, 200, &v)
	found := map[string]string{}
	for _, c := range v.Checks {
		found[c.Name] = c.State
	}
	if found["Stage screen"] != "bad" || v.DataTotal == 0 {
		t.Errorf("status: %+v", v)
	}
}
