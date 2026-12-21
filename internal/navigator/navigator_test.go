package navigator

import "testing"

func TestApply(t *testing.T) {
	items := []int64{10, 20, 30}
	tests := []struct {
		name      string
		pos       Pos
		lastIndex int
		pages     int
		action    Action
		want      Pos
		wantIdx   int
	}{
		{"next page within song", Pos{10, 0}, 0, 3, Next, Pos{10, 1}, 0},
		{"next on last page goes to next song", Pos{10, 2}, 0, 3, Next, Pos{20, 0}, 1},
		{"next with unknown page count goes to next song", Pos{10, 0}, 0, 0, Next, Pos{20, 0}, 1},
		{"next at end of program stays", Pos{30, 1}, 2, 2, Next, Pos{30, 1}, 2},
		{"prev page within song", Pos{20, 2}, 1, 3, Prev, Pos{20, 1}, 1},
		{"prev on first page goes to last page of previous song", Pos{20, 0}, 1, 3, Prev, Pos{10, LastPage}, 0},
		{"prev at start of program stays", Pos{10, 0}, 0, 3, Prev, Pos{10, 0}, 0},
		{"prev from unresolved last page", Pos{10, LastPage}, 0, 3, Prev, Pos{10, 1}, 0},
		{"next from unresolved last page", Pos{10, LastPage}, 0, 3, Next, Pos{20, 0}, 1},
		{"stale page beyond count is clamped", Pos{10, 7}, 0, 2, Prev, Pos{10, 0}, 0},
		{"next song skips remaining pages", Pos{10, 0}, 0, 5, NextSong, Pos{20, 0}, 1},
		{"next song at end stays", Pos{30, 1}, 2, 3, NextSong, Pos{30, 1}, 2},
		{"song start from middle", Pos{20, 2}, 1, 3, SongStart, Pos{20, 0}, 1},
		{"song start on first page goes to previous song", Pos{20, 0}, 1, 3, SongStart, Pos{10, 0}, 0},
		{"removed item falls back to item at last index", Pos{99, 2}, 1, 3, Next, Pos{20, 1}, 1},
		{"removed last item clamps to new end", Pos{99, 0}, 5, 1, Prev, Pos{20, LastPage}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, idx := Apply(items, tt.pos, tt.lastIndex, tt.pages, tt.action)
			if got != tt.want || idx != tt.wantIdx {
				t.Errorf("got %+v@%d, want %+v@%d", got, idx, tt.want, tt.wantIdx)
			}
		})
	}
}

func TestApplyEmptyProgram(t *testing.T) {
	got, idx := Apply(nil, Pos{10, 1}, 0, 1, Next)
	if got != (Pos{}) || idx != -1 {
		t.Errorf("got %+v@%d", got, idx)
	}
}

func TestResolveKeepsPositionAfterReorder(t *testing.T) {
	got, idx := Resolve([]int64{30, 10, 20}, Pos{20, 1}, 1)
	if got != (Pos{20, 1}) || idx != 2 {
		t.Errorf("got %+v@%d", got, idx)
	}
}
