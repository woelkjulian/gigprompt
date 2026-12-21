package lyrics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"teleprompter/internal/testpdf"
)

func writePDF(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "upload.pdf")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPopplerExtract(t *testing.T) {
	ctx := context.Background()

	t.Run("text pdf with metadata title spanning two pages", func(t *testing.T) {
		p := writePDF(t, testpdf.Build("Hey Jude",
			[]string{"Hey Jude", "Hey Jude, dont make it bad", "Take a sad song"},
			[]string{"And make it better"},
		))
		got, err := Poppler{}.Extract(ctx, p, "whatever.pdf")
		if err != nil {
			t.Fatal(err)
		}
		want := Extracted{
			Title:   "Hey Jude",
			Body:    "Hey Jude, dont make it bad\nTake a sad song\n\nAnd make it better",
			HasText: true,
		}
		if got != want {
			t.Errorf("got %#v\nwant %#v", got, want)
		}
	})

	t.Run("word export title falls back to filename", func(t *testing.T) {
		p := writePDF(t, testpdf.Build("Microsoft Word - lyrics.docx", []string{"la la"}))
		got, err := Poppler{}.Extract(ctx, p, "Let_It_Be.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "Let It Be" || got.Body != "la la" {
			t.Errorf("got %#v", got)
		}
	})

	t.Run("scanned pdf has no text", func(t *testing.T) {
		p := writePDF(t, testpdf.Build("", []string{}))
		got, err := Poppler{}.Extract(ctx, p, "Scan.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if got.HasText || got.Body != "" || got.Title != "Scan" {
			t.Errorf("got %#v", got)
		}
	})

	t.Run("broken file is an error", func(t *testing.T) {
		p := writePDF(t, []byte("not a pdf"))
		if _, err := (Poppler{}).Extract(ctx, p, "x.pdf"); err == nil {
			t.Error("expected error")
		}
	})
}

func TestPopplerRender(t *testing.T) {
	pages := make([][]string, 12) // two-digit page numbers get zero-padded by pdftoppm
	for i := range pages {
		pages[i] = []string{"page"}
	}
	dir := t.TempDir()
	n, err := Poppler{}.Render(context.Background(), writePDF(t, testpdf.Build("", pages...)), dir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 12 {
		t.Errorf("rendered %d pages", n)
	}
	for _, p := range []int{1, 12} {
		img, err := os.ReadFile(PageImage(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if string(img[1:4]) != "PNG" {
			t.Errorf("page %d is not a png", p)
		}
	}
}

func TestCleanText(t *testing.T) {
	in := "      Verse one          goes here\n\n\n\n   next\f\fChorus  \n"
	want := "Verse one  goes here\n\nnext\n\nChorus"
	if got := CleanText(in); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// The sample PDFs in testdata/sample-pdfs are for trying out the app; make
// sure they keep importing as intended.
func TestSamplePDFsImport(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/sample-pdfs/*.pdf")
	if len(files) < 16 {
		t.Fatalf("expected the sample PDFs, found %d", len(files))
	}
	for _, f := range files {
		ex, err := Poppler{}.Extract(context.Background(), f, filepath.Base(f))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		switch filepath.Base(f) {
		case "Scanned Song.pdf":
			if ex.HasText {
				t.Errorf("scan has text: %q", ex.Body)
			}
		case "Exported_From_Word.pdf":
			if ex.Title != "Exported From Word" {
				t.Errorf("word export title %q", ex.Title)
			}
		case "Two Voices.pdf":
			doc := Parse(ex.Body)
			if len(doc.Lines) == 0 || len(doc.Lines[0].Singers) != 1 || doc.Lines[0].Singers[0] != "Anna" {
				t.Errorf("singer markers not picked up: %+v", doc.Lines[:3])
			}
		default:
			if !ex.HasText || strings.Count(ex.Body, "\n") < 8 || strings.HasPrefix(ex.Body, ex.Title) {
				t.Errorf("%s: title %q, body starts %q", f, ex.Title, ex.Body[:min(40, len(ex.Body))])
			}
		}
	}
}
