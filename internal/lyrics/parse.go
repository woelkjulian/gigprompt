// Package lyrics parses song bodies with singer markers and imports PDFs.
package lyrics

import (
	"regexp"
	"strings"
)

// Line is one display line. Singers is empty for the default colour.
type Line struct {
	Text    string   `json:"text"`
	Singers []string `json:"singers,omitempty"`
}

// Doc is a parsed song body.
type Doc struct {
	Title string `json:"title,omitempty"`
	Lines []Line `json:"lines"`
}

var (
	markerRe = regexp.MustCompile(`^@([\p{L}\p{N}_-]+(?:\s*\+\s*[\p{L}\p{N}_-]+)*):?$`)
	titleRe  = regexp.MustCompile(`(?i)^title:\s*(.+)$`)
)

// Parse turns a body into display lines. A line consisting only of a marker
// such as "@Anna" or "@Anna+Ben" colours the following lines until the next
// marker; "@all" resets to the default colour. A leading "Title: x" line sets
// the title and is not displayed.
func Parse(body string) Doc {
	var doc Doc
	var current []string
	seenContent := false
	for _, raw := range strings.Split(normalizeNewlines(body), "\n") {
		text := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(text)
		if !seenContent && doc.Title == "" {
			if m := titleRe.FindStringSubmatch(trimmed); m != nil {
				doc.Title = strings.TrimSpace(m[1])
				continue
			}
		}
		if m := markerRe.FindStringSubmatch(trimmed); m != nil {
			current = parseSingers(m[1])
			continue
		}
		if trimmed == "" && !seenContent {
			continue
		}
		seenContent = true
		line := Line{Text: text}
		if trimmed != "" {
			line.Singers = current
		}
		doc.Lines = append(doc.Lines, line)
	}
	for len(doc.Lines) > 0 && strings.TrimSpace(doc.Lines[len(doc.Lines)-1].Text) == "" {
		doc.Lines = doc.Lines[:len(doc.Lines)-1]
	}
	return doc
}

func parseSingers(s string) []string {
	var names []string
	for _, n := range strings.Split(s, "+") {
		n = strings.TrimSpace(n)
		if strings.EqualFold(n, "all") {
			return nil
		}
		names = append(names, n)
	}
	return names
}

func normalizeNewlines(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
}
