package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func titles(set Set) []string {
	out := []string{}
	for _, it := range set.Items {
		out = append(out, it.Title)
	}
	return out
}

func TestReopenKeepsDataAndSkipsMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := must(Open(path))
	must(s.CreateSong(context.Background(), Song{Title: "A"}))
	s.Close()

	s = must(Open(path))
	defer s.Close()
	songs := must(s.ListSongs(context.Background()))
	if len(songs) != 1 || songs[0].Title != "A" {
		t.Errorf("songs after reopen: %+v", songs)
	}
}

func TestSongs(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	b := must(s.CreateSong(ctx, Song{Title: "beta", Body: "x", Tags: []string{"Anna"}, MediaDir: "b", PDFPages: 2}))
	must(s.CreateSong(ctx, Song{Title: "Alpha"}))

	scale := 1.5
	b.Title, b.Body, b.Tags, b.ShowPDF, b.FontScale, b.MediaDir = "Beta", "y", nil, true, &scale, "ignored"
	got := must(s.UpdateSong(ctx, b))
	if got.Title != "Beta" || got.Body != "y" || len(got.Tags) != 0 || !got.ShowPDF || *got.FontScale != 1.5 || got.MediaDir != "b" || got.PDFPages != 2 {
		t.Errorf("updated song: %+v", got)
	}

	list := must(s.ListSongs(ctx))
	if len(list) != 2 || list[0].Title != "Alpha" || list[1].Title != "Beta" {
		t.Errorf("list not sorted case-insensitively: %+v", list)
	}

	deleted := must(s.DeleteSong(ctx, b.ID))
	if deleted.MediaDir != "b" {
		t.Errorf("deleted song should report its media dir: %+v", deleted)
	}
	if _, err := s.GetSong(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSong after delete: %v", err)
	}
	if _, err := s.UpdateSong(ctx, Song{ID: 999, Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateSong missing: %v", err)
	}
}

func TestSingersUpsertByNameIgnoringCase(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	a := must(s.SaveSinger(ctx, "Anna", "#f00"))
	a2 := must(s.SaveSinger(ctx, "anna", "#0f0"))
	if a.ID != a2.ID || a2.Color != "#0f0" || a2.Name != "Anna" {
		t.Errorf("upsert: %+v then %+v", a, a2)
	}
	if err := s.DeleteSinger(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ListSingers(ctx)); len(got) != 0 {
		t.Errorf("singers after delete: %+v", got)
	}
}

// program builds "Gig" with two sets: Set 1 = [A, B, C], Set 2 = [D].
func program(t *testing.T, s *Store) (Program, map[string]int64) {
	t.Helper()
	ctx := context.Background()
	songs := map[string]int64{}
	for _, name := range []string{"A", "B", "C", "D"} {
		songs[name] = must(s.CreateSong(ctx, Song{Title: name})).ID
	}
	p := must(s.CreateProgram(ctx, "Gig", 2))
	if err := s.AddItems(ctx, p.Sets[0].ID, []int64{songs["A"], songs["B"], songs["C"]}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddItems(ctx, p.Sets[1].ID, []int64{songs["D"]}); err != nil {
		t.Fatal(err)
	}
	return must(s.GetProgram(ctx, p.ID)), songs
}

func TestProgramStructure(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	p, songs := program(t, s)

	if p.Sets[0].Name != "Set 1" || p.Sets[1].Name != "Set 2" {
		t.Errorf("set names: %+v", p.Sets)
	}
	if got := titles(p.Sets[0]); !reflect.DeepEqual(got, []string{"A", "B", "C"}) {
		t.Errorf("set 1: %v", got)
	}

	// The same song may appear twice; it gets its own item.
	if err := s.AddItems(ctx, p.Sets[1].ID, []int64{songs["A"]}); err != nil {
		t.Fatal(err)
	}
	extra := must(s.AddSet(ctx, p.ID, "Encore"))
	p = must(s.GetProgram(ctx, p.ID))
	if got := titles(p.Sets[1]); !reflect.DeepEqual(got, []string{"D", "A"}) {
		t.Errorf("set 2: %v", got)
	}
	if len(p.Sets) != 3 || p.Sets[2].ID != extra.ID || len(p.Sets[2].Items) != 0 {
		t.Errorf("empty encore set missing: %+v", p.Sets)
	}
	if got := len(p.PlayOrder()); got != 5 {
		t.Errorf("play order length %d", got)
	}

	if err := s.MoveSet(ctx, extra.ID, 0); err != nil {
		t.Fatal(err)
	}
	p = must(s.GetProgram(ctx, p.ID))
	if p.Sets[0].Name != "Encore" || p.Sets[1].Name != "Set 1" {
		t.Errorf("after MoveSet: %+v", p.Sets)
	}

	if err := s.AddItems(ctx, p.Sets[0].ID, []int64{999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("adding unknown song: %v", err)
	}
	if _, err := s.AddSet(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("adding set to unknown program: %v", err)
	}
}

func TestMoveItem(t *testing.T) {
	ctx := context.Background()

	t.Run("within a set", func(t *testing.T) {
		s := openTest(t)
		p, _ := program(t, s)
		c := p.Sets[0].Items[2]
		if err := s.MoveItem(ctx, c.ID, p.Sets[0].ID, 0); err != nil {
			t.Fatal(err)
		}
		p = must(s.GetProgram(ctx, p.ID))
		if got := titles(p.Sets[0]); !reflect.DeepEqual(got, []string{"C", "A", "B"}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("between sets closes the gap in the source", func(t *testing.T) {
		s := openTest(t)
		p, _ := program(t, s)
		b := p.Sets[0].Items[1]
		if err := s.MoveItem(ctx, b.ID, p.Sets[1].ID, 1); err != nil {
			t.Fatal(err)
		}
		// A later move into the source must land where expected, which only
		// works if the source was renumbered.
		d := p.Sets[1].Items[0]
		if err := s.MoveItem(ctx, d.ID, p.Sets[0].ID, 1); err != nil {
			t.Fatal(err)
		}
		p = must(s.GetProgram(ctx, p.ID))
		if got := titles(p.Sets[0]); !reflect.DeepEqual(got, []string{"A", "D", "C"}) {
			t.Errorf("set 1: %v", got)
		}
		if got := titles(p.Sets[1]); !reflect.DeepEqual(got, []string{"B"}) {
			t.Errorf("set 2: %v", got)
		}
	})

	t.Run("index beyond the end appends, item id is kept", func(t *testing.T) {
		s := openTest(t)
		p, _ := program(t, s)
		a := p.Sets[0].Items[0]
		if err := s.MoveItem(ctx, a.ID, p.Sets[1].ID, 99); err != nil {
			t.Fatal(err)
		}
		p = must(s.GetProgram(ctx, p.ID))
		if last := p.Sets[1].Items[1]; last.ID != a.ID || last.Title != "A" {
			t.Errorf("got %+v", p.Sets[1].Items)
		}
	})

	t.Run("into another program is refused", func(t *testing.T) {
		s := openTest(t)
		p, _ := program(t, s)
		other := must(s.CreateProgram(ctx, "Other", 1))
		if err := s.MoveItem(ctx, p.Sets[0].Items[0].ID, other.Sets[0].ID, 0); err == nil {
			t.Error("expected error")
		}
	})

	t.Run("unknown item or set", func(t *testing.T) {
		s := openTest(t)
		p, _ := program(t, s)
		if err := s.MoveItem(ctx, 999, p.Sets[0].ID, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown item: %v", err)
		}
		if err := s.MoveItem(ctx, p.Sets[0].Items[0].ID, 999, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown set: %v", err)
		}
	})
}

func TestDeletesCascade(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	p, songs := program(t, s)

	must(s.DeleteSong(ctx, songs["B"]))
	p = must(s.GetProgram(ctx, p.ID))
	if got := titles(p.Sets[0]); !reflect.DeepEqual(got, []string{"A", "C"}) {
		t.Errorf("after deleting song B: %v", got)
	}

	if err := s.DeleteSet(ctx, p.Sets[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveItem(ctx, p.Sets[1].Items[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("item of deleted set still exists: %v", err)
	}

	if err := s.SaveDisplay(ctx, Display{ProgramID: p.ID, ItemID: 1, Pages: 2, FontScale: 1.2, Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProgram(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	d := must(s.GetDisplay(ctx))
	if d.ProgramID != 0 || d.FontScale != 1.2 {
		t.Errorf("display after deleting its program: %+v", d)
	}
}

func TestDisplayRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	d := must(s.GetDisplay(ctx))
	if d != (Display{Pages: 1, FontScale: 1, Theme: "dark"}) {
		t.Errorf("initial display: %+v", d)
	}
	p := must(s.CreateProgram(ctx, "Gig", 1))
	want := Display{ProgramID: p.ID, ItemID: 7, Page: -1, LastIndex: 3, Pages: 4, FontScale: 1.3, Theme: "light"}
	if err := s.SaveDisplay(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GetDisplay(ctx)); got != want {
		t.Errorf("got %+v want %+v", got, want)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	src := openTest(t)
	p, _ := program(t, src)
	must(src.SaveSinger(ctx, "Anna", "#ff0000"))
	if err := src.SaveDisplay(ctx, Display{ProgramID: p.ID, ItemID: p.Sets[0].Items[1].ID, Page: 2, Pages: 3, FontScale: 1.4, Theme: "light"}); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snap.db")
	if err := src.Snapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}

	dst := openTest(t)
	must(dst.CreateSong(ctx, Song{Title: "replaced"}))
	if err := dst.RestoreFrom(ctx, snap); err != nil {
		t.Fatal(err)
	}

	wantSongs := must(src.ListSongs(ctx))
	if got := must(dst.ListSongs(ctx)); !reflect.DeepEqual(got, wantSongs) {
		t.Errorf("songs\n got  %+v\n want %+v", got, wantSongs)
	}
	if got := must(dst.GetProgram(ctx, p.ID)); !reflect.DeepEqual(got, p) {
		t.Errorf("program\n got  %+v\n want %+v", got, p)
	}
	if got := must(dst.ListSingers(ctx)); len(got) != 1 || got[0].Name != "Anna" {
		t.Errorf("singers: %+v", got)
	}
	if got, want := must(dst.GetDisplay(ctx)), must(src.GetDisplay(ctx)); got != want {
		t.Errorf("display %+v want %+v", got, want)
	}
	// The store is still usable after detaching.
	must(dst.CreateSong(ctx, Song{Title: "after"}))
}

func TestRestoreFromGarbageKeepsData(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	must(s.CreateSong(ctx, Song{Title: "keep"}))
	bad := filepath.Join(t.TempDir(), "bad.db")
	os.WriteFile(bad, []byte("this is not sqlite, but long enough to look like a header....................................................................."), 0o644)
	if err := s.RestoreFrom(ctx, bad); err == nil {
		t.Fatal("expected error")
	}
	if got := must(s.ListSongs(ctx)); len(got) != 1 || got[0].Title != "keep" {
		t.Errorf("data changed: %+v", got)
	}
}
