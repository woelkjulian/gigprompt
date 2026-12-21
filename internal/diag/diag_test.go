package diag

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseThrottled(t *testing.T) {
	tests := []struct {
		in        string
		now, past []string
	}{
		{"throttled=0x0\n", []string{}, []string{}},
		{"throttled=0x50005", []string{"under-voltage", "throttled"}, []string{"under-voltage", "throttled"}},
		{"throttled=0x80000", []string{}, []string{"temperature limit"}},
	}
	for _, tt := range tests {
		got, err := ParseThrottled(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Now, tt.now) || !reflect.DeepEqual(got.Past, tt.past) {
			t.Errorf("%q: got %+v", tt.in, got)
		}
	}
	if _, err := ParseThrottled("garbage"); err == nil {
		t.Error("expected error")
	}
}

func zipOf(t *testing.T, files map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(content))
	}
	zw.Close()
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExtract(t *testing.T) {
	all := func(string) bool { return true }

	dir := t.TempDir()
	n, err := Extract(zipOf(t, map[string]string{"a.txt": "A", "songs/x/b.txt": "B"}), dir, 1<<20, all)
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "songs", "x", "b.txt")); string(b) != "B" {
		t.Errorf("content %q", b)
	}

	for name, files := range map[string]map[string]string{
		"zip slip":   {"../evil.txt": "x"},
		"absolute":   {"/etc/evil": "x"},
		"not wanted": {"other.txt": "x"},
	} {
		_, err := Extract(zipOf(t, files), t.TempDir(), 1<<20, func(n string) bool { return n != "other.txt" })
		if err == nil {
			t.Errorf("%s: expected error", name)
		}
	}

	_, err = Extract(zipOf(t, map[string]string{"big": strings.Repeat("x", 2000)}), t.TempDir(), 1000, all)
	if err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("size limit: %v", err)
	}
}

func TestDiagnosticsNotesMissingFiles(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "app.log")
	os.WriteFile(log, []byte("hello"), 0o644)
	var buf bytes.Buffer
	err := Diagnostics(t.Context(), &buf, map[string]string{"logs/app.log": log, "config.toml": filepath.Join(dir, "nope")},
		map[string][]byte{"status.json": []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	names := map[string]bool{}
	for _, f := range r.File {
		names[f.Name] = true
	}
	for _, want := range []string{"logs/app.log", "status.json", "missing.txt", "system/journal-gigprompt.txt"} {
		if !names[want] {
			t.Errorf("missing %s in %v", want, names)
		}
	}
}
