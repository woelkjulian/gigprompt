// Command samplepdfs writes made-up lyric PDFs for trying out the prompter:
// enough songs for four sets, short and multi-page ones, singer markers,
// a scan without text and an exporter-style metadata title.
//
//	go run ./tools/samplepdfs testdata/sample-pdfs
package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"

	"teleprompter/internal/testpdf"
)

// linesPerPage fits testpdf's 14pt Helvetica on A4.
const linesPerPage = 38

type sample struct {
	file string
	meta string // PDF metadata title; "" leaves it out
	// verses and lines per verse of generated lyrics
	verses, lines int
	chorus        bool
	singers       []string // rotate @markers per verse when set
	scan          bool     // no text layer
}

var samples = []sample{
	// Set-sized batch of ordinary songs, various lengths.
	{file: "Paper Lanterns.pdf", meta: "Paper Lanterns", verses: 3, lines: 4, chorus: true},
	{file: "Midnight Ferry.pdf", meta: "Midnight Ferry", verses: 4, lines: 4, chorus: true},
	{file: "Copper Sky.pdf", meta: "Copper Sky", verses: 2, lines: 4},
	{file: "Slow Train to Nowhere.pdf", meta: "Slow Train to Nowhere", verses: 6, lines: 6, chorus: true},
	{file: "Glass Harbour.pdf", meta: "Glass Harbour", verses: 3, lines: 4, chorus: true},
	{file: "Velvet Static.pdf", meta: "Velvet Static", verses: 5, lines: 4, chorus: true},
	{file: "Northern Lights Again.pdf", meta: "Northern Lights Again", verses: 4, lines: 6},
	{file: "Little Wooden Boat.pdf", meta: "Little Wooden Boat", verses: 2, lines: 4, chorus: true},
	{file: "Summer in Reverse.pdf", meta: "Summer in Reverse", verses: 3, lines: 4, chorus: true},
	{file: "Thunder Road Diner.pdf", meta: "Thunder Road Diner", verses: 4, lines: 4, chorus: true},
	{file: "Ashes and Honey.pdf", meta: "Ashes and Honey", verses: 3, lines: 6, chorus: true},
	{file: "Kites Over Concrete.pdf", meta: "Kites Over Concrete", verses: 2, lines: 4},

	// Long songs: several screen pages, and more than one PDF page.
	{file: "The Long Goodbye Medley.pdf", meta: "The Long Goodbye Medley", verses: 10, lines: 6, chorus: true},
	{file: "Epic of the Lighthouse Keeper.pdf", meta: "Epic of the Lighthouse Keeper", verses: 14, lines: 8},

	// Singer colours: lines start with @Name markers. Add singers Anna and
	// Ben (and optionally Chris) in More → Singers to see the colours.
	{file: "Two Voices.pdf", meta: "Two Voices", verses: 4, lines: 4, chorus: true, singers: []string{"Anna", "Ben"}},
	{file: "Round the Fire.pdf", meta: "Round the Fire", verses: 6, lines: 4, chorus: true, singers: []string{"Anna", "Ben", "Chris"}},

	// Import edge cases.
	{file: "Exported_From_Word.pdf", meta: "Microsoft Word - final_v3.docx", verses: 3, lines: 4, chorus: true},
	{file: "Scanned Song.pdf", scan: true},
}

var (
	openers = []string{"I remember", "We were walking", "You told me", "Somewhere out there", "Every morning",
		"Underneath", "Nobody knew", "All the way down", "Hold on to", "Late at night", "Back when", "If you could see"}
	middles = []string{"the river running", "a broken compass", "the neon flicker", "the open highway", "a paper crown",
		"the silver morning", "the empty station", "a borrowed jacket", "the summer rain", "the radio static",
		"a thousand candles", "the harbour lights"}
	endings = []string{"through the night", "all over again", "like it used to", "into the blue", "without a word",
		"till the morning", "on the other side", "where the roads end", "and we sang along", "one more time",
		"as the city sleeps", "under falling stars"}
)

func line(r *rand.Rand) string {
	return fmt.Sprintf("%s %s %s", openers[r.IntN(len(openers))], middles[r.IntN(len(middles))], endings[r.IntN(len(endings))])
}

func lyrics(s sample, r *rand.Rand) []string {
	out := []string{s.meta, ""} // title on top, like a typical lyric sheet
	chorus := []string{"(Chorus)"}
	for range 4 {
		chorus = append(chorus, line(r))
	}
	for v := range s.verses {
		if len(s.singers) > 0 {
			if v%2 == 1 && len(s.singers) > 1 {
				out = append(out, "@"+s.singers[v%len(s.singers)]+"+"+s.singers[(v+1)%len(s.singers)])
			} else {
				out = append(out, "@"+s.singers[v%len(s.singers)])
			}
		}
		out = append(out, fmt.Sprintf("(Verse %d)", v+1))
		for range s.lines {
			out = append(out, line(r))
		}
		out = append(out, "")
		if s.chorus {
			if len(s.singers) > 0 {
				out = append(out, "@all")
			}
			out = append(out, chorus...)
			out = append(out, "")
		}
	}
	return out
}

func pages(lines []string) [][]string {
	var out [][]string
	for len(lines) > linesPerPage {
		// Break at the last blank line that still fits, so verses stay whole.
		cut := linesPerPage
		for i := linesPerPage; i > linesPerPage/2; i-- {
			if lines[i] == "" {
				cut = i + 1
				break
			}
		}
		out = append(out, lines[:cut])
		lines = lines[cut:]
	}
	return append(out, lines)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: samplepdfs <dir>")
		os.Exit(2)
	}
	dir := os.Args[1]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for i, s := range samples {
		// Seeded per song, so regenerating gives the same files.
		r := rand.New(rand.NewPCG(uint64(i+1), 42))
		var data []byte
		if s.scan {
			data = testpdf.Build("", []string{})
		} else {
			data = testpdf.Build(s.meta, pages(lyrics(s, r))...)
		}
		if err := os.WriteFile(filepath.Join(dir, s.file), data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	fmt.Printf("wrote %d PDFs to %s\n", len(samples), strings.TrimSuffix(dir, "/"))
}
