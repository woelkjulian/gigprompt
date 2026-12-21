// Package navigator moves through a program's songs page by page.
//
// Pages are laid out by the box display, which reports how many pages the
// current song has; the navigator only works on that count.
package navigator

// LastPage asks the display to show the last page of a song whose page count
// is not known yet, used when stepping back into the previous song.
const LastPage = -1

type Pos struct {
	ItemID int64 `json:"itemId"`
	Page   int   `json:"page"`
}

type Action string

const (
	Next      Action = "next"
	Prev      Action = "prev"
	NextSong  Action = "next_song"
	SongStart Action = "song_start"
)

func (a Action) Valid() bool {
	switch a {
	case Next, Prev, NextSong, SongStart:
		return true
	}
	return false
}

// Resolve finds pos in items, the program's set items in play order. If the
// item was removed, it falls back to the item now at lastIndex, so deleting
// the current song lands on the one that took its place.
func Resolve(items []int64, pos Pos, lastIndex int) (Pos, int) {
	if len(items) == 0 {
		return Pos{}, -1
	}
	for i, id := range items {
		if id == pos.ItemID {
			return pos, i
		}
	}
	i := min(max(lastIndex, 0), len(items)-1)
	return Pos{ItemID: items[i]}, i
}

// Apply returns the position after action a. pages is the current song's page
// count as reported by the display; values below 1 count as 1.
func Apply(items []int64, pos Pos, lastIndex, pages int, a Action) (Pos, int) {
	pos, idx := Resolve(items, pos, lastIndex)
	if idx < 0 {
		return pos, idx
	}
	pages = max(pages, 1)
	page := pos.Page
	if page == LastPage || page >= pages {
		page = pages - 1
	}
	at := func(i, p int) (Pos, int) { return Pos{ItemID: items[i], Page: p}, i }

	switch a {
	case Next:
		if page+1 < pages {
			return at(idx, page+1)
		}
		if idx+1 < len(items) {
			return at(idx+1, 0)
		}
		return at(idx, page)
	case Prev:
		if page > 0 {
			return at(idx, page-1)
		}
		if idx > 0 {
			return at(idx-1, LastPage)
		}
		return at(idx, 0)
	case NextSong:
		if idx+1 < len(items) {
			return at(idx+1, 0)
		}
		return at(idx, page)
	case SongStart:
		if page == 0 && idx > 0 {
			return at(idx-1, 0)
		}
		return at(idx, 0)
	}
	return at(idx, page)
}
