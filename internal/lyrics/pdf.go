package lyrics

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Extracted is the result of importing a PDF.
type Extracted struct {
	Title string
	Body  string
	// HasText is false for scanned PDFs without a text layer; the song is then
	// shown as the original PDF.
	HasText bool
}

// PDF turns an uploaded PDF into song text and page images.
type PDF interface {
	Extract(ctx context.Context, pdfPath, originalName string) (Extracted, error)
	Render(ctx context.Context, pdfPath, dir string) (int, error)
}

// Poppler extracts text with poppler-utils (pdftotext, pdfinfo).
type Poppler struct{}

func (Poppler) Extract(ctx context.Context, pdfPath, originalName string) (Extracted, error) {
	out, err := run(ctx, "pdftotext", "-layout", "-enc", "UTF-8", pdfPath, "-")
	if err != nil {
		return Extracted{}, err
	}
	info, err := run(ctx, "pdfinfo", "-enc", "UTF-8", pdfPath)
	if err != nil {
		return Extracted{}, err
	}
	title := cleanMetaTitle(metaField(info, "Title"))
	if title == "" {
		title = titleFromFilename(originalName)
	}
	body := CleanText(out)
	body = dropLeadingTitle(body, title)
	return Extracted{Title: title, Body: body, HasText: strings.TrimSpace(body) != ""}, nil
}

// Render writes every page of the PDF as dir/page-<n>.png (n from 1) and
// returns the page count. These images are the fallback when the extracted
// text is unusable.
func (Poppler) Render(ctx context.Context, pdfPath, dir string) (int, error) {
	if _, err := run(ctx, "pdftoppm", "-png", "-scale-to", "1600", pdfPath, filepath.Join(dir, "raw")); err != nil {
		return 0, err
	}
	// pdftoppm zero-pads the page number depending on the page count.
	raw, err := filepath.Glob(filepath.Join(dir, "raw-*.png"))
	if err != nil {
		return 0, err
	}
	for _, f := range raw {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "raw-"), ".png"))
		if err != nil {
			return 0, fmt.Errorf("unexpected pdftoppm output %s", f)
		}
		if err := os.Rename(f, PageImage(dir, n)); err != nil {
			return 0, err
		}
	}
	return len(raw), nil
}

// PageImage is the path of page n (from 1) rendered by Render.
func PageImage(dir string, n int) string {
	return filepath.Join(dir, fmt.Sprintf("page-%d.png", n))
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

var multiSpace = regexp.MustCompile(`[ \t]{3,}`)

// CleanText normalises pdftotext -layout output: page breaks become stanza
// breaks, layout indentation and wide gaps are removed, and runs of blank
// lines are collapsed to one.
func CleanText(s string) string {
	s = normalizeNewlines(strings.ReplaceAll(s, "\f", "\n\n"))
	var lines []string
	blank := true
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(multiSpace.ReplaceAllString(l, "  "))
		if l == "" {
			if !blank {
				lines = append(lines, "")
			}
			blank = true
			continue
		}
		lines = append(lines, l)
		blank = false
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func metaField(info, field string) string {
	for _, l := range strings.Split(info, "\n") {
		if v, ok := strings.CutPrefix(l, field+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var wordPrefix = regexp.MustCompile(`(?i)^microsoft (word|powerpoint) - `)

// cleanMetaTitle drops titles that are really just a source file name, which
// is what many exporters write into the metadata.
func cleanMetaTitle(t string) string {
	t = strings.TrimSpace(wordPrefix.ReplaceAllString(t, ""))
	switch strings.ToLower(filepath.Ext(t)) {
	case ".doc", ".docx", ".odt", ".pages", ".pdf", ".txt", ".rtf":
		return ""
	}
	if strings.EqualFold(t, "untitled") {
		return ""
	}
	return t
}

func titleFromFilename(name string) string {
	base := filepath.Base(name)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	return strings.TrimSpace(strings.NewReplacer("_", " ").Replace(base))
}

// dropLeadingTitle removes the first line when it repeats the title, since
// the display shows the title in its header anyway.
func dropLeadingTitle(body, title string) string {
	first, rest, _ := strings.Cut(body, "\n")
	if title != "" && strings.EqualFold(strings.TrimSpace(first), title) {
		return strings.TrimSpace(rest)
	}
	return body
}
