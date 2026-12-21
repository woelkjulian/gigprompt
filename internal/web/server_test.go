package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gigprompt/internal/lyrics"
	"gigprompt/internal/navigator"
	"gigprompt/internal/store"
	"gigprompt/internal/testpdf"
)

type env struct {
	t   *testing.T
	srv *Server
	ts  *httptest.Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := New(st, lyrics.Poppler{}, dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &env{t: t, srv: srv, ts: ts}
}

// call sends a JSON request, expects status want and decodes into out.
func (e *env) call(method, path string, body any, want int, out any) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, r)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			e.t.Fatalf("%s %s: decode %s: %v", method, path, raw, err)
		}
	}
}

func (e *env) display() displayView {
	e.t.Helper()
	var v displayView
	e.call("GET", "/api/display", nil, 200, &v)
	return v
}

func (e *env) action(a navigator.Action) displayView {
	e.t.Helper()
	e.call("POST", "/api/display/action", map[string]any{"action": a}, 200, nil)
	return e.display()
}

// layout reports what the box display would after laying out the current song.
func (e *env) layout(pages, page int, anchors ...int) displayView {
	e.t.Helper()
	v := e.display()
	e.call("POST", "/api/display/layout", map[string]any{"itemId": v.ItemID, "pages": pages, "page": page, "anchors": anchors}, 200, nil)
	return e.display()
}

func (e *env) song(title, body string) store.Song {
	e.t.Helper()
	var s store.Song
	e.call("POST", "/api/songs", map[string]any{"title": title, "body": body}, 201, &s)
	return s
}

// gig creates a program "Gig" with Set 1 = [A, B] and Set 2 = [C].
func (e *env) gig() (store.Program, map[string]store.Song) {
	e.t.Helper()
	songs := map[string]store.Song{}
	for _, n := range []string{"A", "B", "C"} {
		songs[n] = e.song(n, "lyrics of "+n)
	}
	var p store.Program
	e.call("POST", "/api/programs", map[string]any{"name": "Gig", "sets": 2}, 201, &p)
	e.call("POST", fmt.Sprintf("/api/sets/%d/items", p.Sets[0].ID), map[string]any{"songIds": []int64{songs["A"].ID, songs["B"].ID}}, 200, nil)
	e.call("POST", fmt.Sprintf("/api/sets/%d/items", p.Sets[1].ID), map[string]any{"songIds": []int64{songs["C"].ID}}, 200, nil)
	e.call("GET", fmt.Sprintf("/api/programs/%d", p.ID), nil, 200, &p)
	return p, songs
}

func title(v displayView) string {
	if v.Song == nil {
		return ""
	}
	return v.Song.Title
}

func TestUploadPDFs(t *testing.T) {
	e := newEnv(t)
	var p store.Program
	e.call("POST", "/api/programs", map[string]any{"name": "Gig", "sets": 1}, 201, &p)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("setId", fmt.Sprint(p.Sets[0].ID))
	for _, f := range []struct {
		name string
		data []byte
	}{
		{"Yesterday.pdf", testpdf.Build("", []string{"Yesterday", "all my troubles"}, []string{"page two"})},
		{"Scan.pdf", testpdf.Build("", []string{})},
		{"notes.txt", []byte("hello")},
	} {
		w, _ := mw.CreateFormFile("files", f.name)
		w.Write(f.data)
	}
	mw.Close()
	resp, err := http.Post(e.ts.URL+"/api/songs/upload", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	var res uploadResult
	json.NewDecoder(resp.Body).Decode(&res)
	resp.Body.Close()

	if len(res.Songs) != 2 || len(res.Errors) != 1 || res.Errors[0].File != "notes.txt" {
		t.Fatalf("upload result: %+v", res)
	}
	text, scan := res.Songs[0], res.Songs[1]
	if text.Title != "Yesterday" || text.Body != "all my troubles\n\npage two" || text.ShowPDF || text.PDFPages != 2 {
		t.Errorf("text song: %+v", text)
	}
	if scan.Title != "Scan" || !scan.ShowPDF || scan.PDFPages != 1 {
		t.Errorf("scanned song: %+v", scan)
	}

	e.call("GET", fmt.Sprintf("/api/programs/%d", p.ID), nil, 200, &p)
	if items := p.Sets[0].Items; len(items) != 2 || items[0].SongID != text.ID || items[1].SongID != scan.ID {
		t.Errorf("uploaded songs not appended to set in order: %+v", items)
	}

	img, err := http.Get(fmt.Sprintf("%s/api/songs/%d/pages/2", e.ts.URL, text.ID))
	if err != nil {
		t.Fatal(err)
	}
	img.Body.Close()
	if img.StatusCode != 200 || img.Header.Get("Content-Type") != "image/png" {
		t.Errorf("page image: %d %s", img.StatusCode, img.Header.Get("Content-Type"))
	}
	e.call("GET", fmt.Sprintf("/api/songs/%d/pages/3", text.ID), nil, 404, nil)

	// Deleting the song removes its media.
	e.call("DELETE", fmt.Sprintf("/api/songs/%d", text.ID), nil, 200, nil)
	e.call("GET", fmt.Sprintf("/api/songs/%d/pages/1", text.ID), nil, 404, nil)
	matches, _ := filepath.Glob(filepath.Join(e.srv.mediaDir, "*"))
	if len(matches) != 1 {
		t.Errorf("media dirs after delete: %v", matches)
	}
}

func TestNavigationThroughSets(t *testing.T) {
	e := newEnv(t)
	p, _ := e.gig()

	v := e.display()
	if v.ProgramID != p.ID || title(v) != "A" || v.SetName != "Set 1" || v.SetPos != 1 || v.SetSize != 2 || v.Next != "B" || v.Total != 3 {
		t.Fatalf("first program should become active on its first song: %+v", v)
	}

	e.layout(2, 0, 0, 5) // A has two pages
	if v = e.action(navigator.Next); title(v) != "A" || v.Page != 1 || v.AnchorLine != 5 {
		t.Errorf("next within A: %+v", v)
	}
	if v = e.action(navigator.Next); title(v) != "B" || v.Page != 0 {
		t.Errorf("next to B: %+v", v)
	}
	if v = e.action(navigator.Next); title(v) != "C" || v.SetName != "Set 2" || v.Next != "" {
		t.Errorf("next crosses into Set 2: %+v", v)
	}
	if v = e.action(navigator.Next); title(v) != "C" {
		t.Errorf("next at the end stays: %+v", v)
	}

	// Back into B lands on its last page once the box has laid it out.
	e.action(navigator.Prev)
	if v = e.action(navigator.Prev); title(v) != "A" || v.Page != navigator.LastPage || v.AnchorLine != -1 {
		t.Errorf("prev into A asks for its last page: %+v", v)
	}
	if v = e.layout(3, 2, 0, 4, 8); v.Page != 2 || v.Pages != 3 || v.AnchorLine != 8 {
		t.Errorf("layout resolves last page: %+v", v)
	}

	e.call("POST", "/api/display/action", map[string]any{"action": "explode"}, 400, nil)
}

func TestStaleLayoutIsIgnored(t *testing.T) {
	e := newEnv(t)
	e.gig()
	a := e.display()
	e.action(navigator.Next) // to B
	e.call("POST", "/api/display/layout", map[string]any{"itemId": a.ItemID, "pages": 5, "page": 3}, 200, nil)
	if v := e.display(); title(v) != "B" || v.Pages != 1 || v.Page != 0 {
		t.Errorf("stale layout for A changed B: %+v", v)
	}
}

func TestEditsWhilePlaying(t *testing.T) {
	e := newEnv(t)
	p, songs := e.gig()
	e.action(navigator.Next) // on B, index 1

	// Dragging B to the end of Set 2 keeps showing B.
	b := p.Sets[0].Items[1]
	e.call("POST", fmt.Sprintf("/api/items/%d/move", b.ID), map[string]any{"setId": p.Sets[1].ID, "index": 5}, 200, nil)
	if v := e.display(); title(v) != "B" || v.SetName != "Set 2" || v.Index != 2 {
		t.Errorf("after moving current item: %+v", v)
	}

	// Deleting the current song moves to the song now at its place.
	e.call("POST", fmt.Sprintf("/api/items/%d/move", b.ID), map[string]any{"setId": p.Sets[0].ID, "index": 1}, 200, nil)
	e.call("DELETE", fmt.Sprintf("/api/songs/%d", songs["B"].ID), nil, 200, nil)
	if v := e.display(); title(v) != "C" {
		t.Errorf("after deleting current song: %+v", v)
	}

	// Moving to another program's set is refused.
	var other store.Program
	e.call("POST", "/api/programs", map[string]any{"name": "Other", "sets": 1}, 201, &other)
	e.call("POST", fmt.Sprintf("/api/items/%d/move", p.Sets[0].Items[0].ID), map[string]any{"setId": other.Sets[0].ID, "index": 0}, 400, nil)

	// Activating the empty program shows nothing; deleting it falls back.
	e.call("POST", fmt.Sprintf("/api/programs/%d/activate", other.ID), nil, 200, nil)
	if v := e.display(); v.ProgramID != other.ID || v.Song != nil || v.Index != -1 {
		t.Errorf("empty program: %+v", v)
	}
	e.call("DELETE", fmt.Sprintf("/api/programs/%d", other.ID), nil, 200, nil)
	if v := e.display(); v.ProgramID != p.ID || title(v) != "A" {
		t.Errorf("after deleting active program: %+v", v)
	}
}

func TestGotoAndFont(t *testing.T) {
	e := newEnv(t)
	p, songs := e.gig()
	c := p.Sets[1].Items[0]
	e.call("POST", "/api/display/goto", map[string]any{"itemId": c.ID}, 200, nil)
	if v := e.display(); title(v) != "C" || v.Index != 2 {
		t.Errorf("goto: %+v", v)
	}
	e.call("POST", "/api/display/goto", map[string]any{"itemId": 999}, 404, nil)

	var f map[string]float64
	e.call("POST", "/api/display/font", map[string]any{"delta": 0.1}, 200, &f)
	if f["fontScale"] != 1.1 {
		t.Errorf("font +0.1: %v", f)
	}
	e.call("POST", "/api/display/font", map[string]any{"delta": 10}, 200, &f)
	if f["fontScale"] != maxFontScale {
		t.Errorf("font clamped: %v", f)
	}
	e.call("POST", "/api/display/font", map[string]any{"scale": 1.2}, 200, nil)

	// A per-song scale multiplies the global one.
	scale := 1.5
	e.call("PUT", fmt.Sprintf("/api/songs/%d", songs["C"].ID), map[string]any{"title": "C", "body": "@Anna\nhi", "fontScale": scale}, 200, nil)
	v := e.display()
	if v.GlobalFontScale != 1.2 || v.FontScale != 1.8 {
		t.Errorf("effective font: %+v", v)
	}
	if len(v.Song.Lines) != 1 || v.Song.Lines[0].Singers[0] != "Anna" {
		t.Errorf("lines not parsed: %+v", v.Song.Lines)
	}
}

func TestValidation(t *testing.T) {
	e := newEnv(t)
	e.call("POST", "/api/songs", map[string]any{"title": "  "}, 400, nil)
	e.call("POST", "/api/songs", map[string]any{"title": "x", "fontScale": 9}, 400, nil)
	e.call("POST", "/api/singers", map[string]any{"name": "Anna Maria", "color": "#ff0000"}, 400, nil)
	e.call("POST", "/api/singers", map[string]any{"name": "Anna", "color": "red"}, 400, nil)
	e.call("POST", "/api/programs", map[string]any{"name": ""}, 400, nil)
	e.call("PUT", "/api/songs/999", map[string]any{"title": "x"}, 404, nil)
	e.call("DELETE", "/api/sets/abc", nil, 400, nil)
}

func TestEventsNotifyOnChange(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.ts.URL+"/events?role=follower", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	nextData := func() string {
		for lines.Scan() {
			if d, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				return d
			}
		}
		t.Fatalf("stream ended: %v", lines.Err())
		return ""
	}

	if d := nextData(); d != "0" {
		t.Errorf("initial event: %q", d)
	}
	if got := e.srv.Hub().Clients()["follower"]; got != 1 {
		t.Errorf("follower clients: %d", got)
	}
	e.song("A", "")
	if d := nextData(); d != "1" {
		t.Errorf("event after change: %q", d)
	}
}

func TestUnchangedListIsNotResent(t *testing.T) {
	e := newEnv(t)
	e.song("A", "")
	get := func(etag string) *http.Response {
		req, _ := http.NewRequest("GET", e.ts.URL+"/api/songs", nil)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	first := get("")
	etag := first.Header.Get("ETag")
	if first.StatusCode != 200 || etag == "" {
		t.Fatalf("first: %d etag %q", first.StatusCode, etag)
	}
	if got := get(etag).StatusCode; got != http.StatusNotModified {
		t.Errorf("unchanged: %d", got)
	}
	e.song("B", "")
	if got := get(etag).StatusCode; got != 200 {
		t.Errorf("after change: %d", got)
	}
}

func TestTabletLeadsLayoutOnlyWithoutStageScreen(t *testing.T) {
	e := newEnv(t)
	e.gig()
	report := func(role string, pages int) {
		v := e.display()
		e.call("POST", "/api/display/layout", map[string]any{"itemId": v.ItemID, "pages": pages, "page": 0, "role": role}, 200, nil)
	}

	if v := e.display(); v.BoxConnected {
		t.Fatal("no box connected yet")
	}
	report("follower", 3)
	if v := e.action(navigator.Next); title(v) != "A" || v.Page != 1 {
		t.Errorf("without a stage screen, a tablet's layout should count: %+v", v)
	}

	ch, _ := e.srv.hub.subscribe("box")
	defer e.srv.hub.unsubscribe(ch)
	e.call("POST", "/api/display/goto", map[string]any{"itemId": e.display().ItemID}, 200, nil)
	report("follower", 5)
	if v := e.display(); !v.BoxConnected || v.Pages != 1 {
		t.Errorf("with a stage screen, tablet reports must be ignored: %+v", v)
	}
	report("box", 2)
	if v := e.display(); v.Pages != 2 {
		t.Errorf("box report: %+v", v)
	}
}

func TestTheme(t *testing.T) {
	e := newEnv(t)
	if v := e.display(); v.Theme != "dark" {
		t.Errorf("default theme %q", v.Theme)
	}
	e.call("POST", "/api/display/theme", map[string]any{"theme": "light"}, 200, nil)
	if v := e.display(); v.Theme != "light" {
		t.Errorf("after switch %q", v.Theme)
	}
	e.call("POST", "/api/display/theme", map[string]any{"theme": "pink"}, 400, nil)
}

func TestPagesReferenceOnlyServedAssets(t *testing.T) {
	e := newEnv(t)
	assetRe := regexp.MustCompile(`(?:href|src)="(/static/[^"]+)"`)
	for _, page := range []string{"/", "/display", "/status"} {
		html := string(e.download(page))
		assets := assetRe.FindAllStringSubmatch(html, -1)
		if len(assets) < 3 {
			t.Errorf("%s: expected at least stylesheet, script and icon, found %v", page, assets)
		}
		for _, a := range assets {
			resp, err := http.Get(e.ts.URL + a[1])
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Errorf("%s references %s: status %d", page, a[1], resp.StatusCode)
			}
		}
	}
}
