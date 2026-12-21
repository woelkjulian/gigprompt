package footswitch

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/holoplot/go-evdev"
)

type fakeTimers struct {
	pending []func()
	stopped int
}

func (f *fakeTimers) after(_ time.Duration, fn func()) func() bool {
	i := len(f.pending)
	f.pending = append(f.pending, fn)
	return func() bool {
		f.pending[i] = nil
		f.stopped++
		return true
	}
}

// elapse fires every timer that wasn't stopped.
func (f *fakeTimers) elapse() {
	for i, fn := range f.pending {
		if fn != nil {
			f.pending[i] = nil
			fn()
		}
	}
}

func newTestPresser(t *testing.T) (*presser, *fakeTimers, *[]string) {
	t.Helper()
	b, err := DefaultConfig().bindings(func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	b[evdev.KEY_B] = binding{key: "KEY_B", tap: "font_up"} // no hold action
	var fired []string
	p := newPresser(b, time.Second, func(_, action string) { fired = append(fired, action) })
	timers := &fakeTimers{}
	p.after = timers.after
	return p, timers, &fired
}

func TestTapFiresOnRelease(t *testing.T) {
	p, timers, fired := newTestPresser(t)
	p.down(evdev.KEY_PAGEDOWN)
	if len(*fired) != 0 {
		t.Fatalf("fired before release: %v", *fired)
	}
	p.up(evdev.KEY_PAGEDOWN)
	timers.elapse()
	if !reflect.DeepEqual(*fired, []string{"next"}) || timers.stopped != 1 {
		t.Errorf("fired %v, stopped %d", *fired, timers.stopped)
	}
}

func TestHoldFiresOnceWithoutRelease(t *testing.T) {
	p, timers, fired := newTestPresser(t)
	p.down(evdev.KEY_PAGEUP)
	p.down(evdev.KEY_PAGEUP) // a second down without up is ignored
	timers.elapse()
	if !reflect.DeepEqual(*fired, []string{"song_start"}) {
		t.Fatalf("after hold: %v", *fired)
	}
	p.up(evdev.KEY_PAGEUP)
	if !reflect.DeepEqual(*fired, []string{"song_start"}) {
		t.Errorf("release after hold also fired: %v", *fired)
	}
}

func TestKeyWithoutHoldFiresOnPress(t *testing.T) {
	p, _, fired := newTestPresser(t)
	p.down(evdev.KEY_B)
	p.up(evdev.KEY_B)
	if !reflect.DeepEqual(*fired, []string{"font_up"}) {
		t.Errorf("fired %v", *fired)
	}
}

func TestTwoPedalsIndependently(t *testing.T) {
	p, timers, fired := newTestPresser(t)
	p.down(evdev.KEY_PAGEDOWN)
	p.down(evdev.KEY_PAGEUP)
	p.up(evdev.KEY_PAGEUP)
	timers.elapse() // only PAGEDOWN still pending
	p.up(evdev.KEY_PAGEDOWN)
	if !reflect.DeepEqual(*fired, []string{"prev", "next_song"}) {
		t.Errorf("fired %v", *fired)
	}
}

func TestUnboundKeysAreIgnored(t *testing.T) {
	p, timers, fired := newTestPresser(t)
	p.down(evdev.KEY_A)
	p.up(evdev.KEY_A)
	timers.elapse()
	if len(*fired) != 0 {
		t.Errorf("fired %v", *fired)
	}
}

func TestConfigValidation(t *testing.T) {
	valid := func(a string) bool { return a == "next" || a == "prev" }
	tests := []struct {
		keys []KeySpec
		want string
	}{
		{[]KeySpec{{Key: "KEY_NOPE", Tap: "next"}}, "unknown key"},
		{[]KeySpec{{Key: "KEY_A", Tap: "dance"}}, "unknown action"},
		{[]KeySpec{{Key: "KEY_A", Tap: "next", Hold: "dance"}}, "unknown action"},
		{[]KeySpec{{Key: "KEY_A", Hold: "next"}}, "needs a tap action"},
	}
	for _, tt := range tests {
		_, err := Config{Keys: tt.keys}.bindings(valid)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: got %v, want %q", tt.keys, err, tt.want)
		}
	}
	if _, err := (Config{Keys: []KeySpec{{Key: "KEY_A", Tap: "next", Hold: "prev"}}}).bindings(valid); err != nil {
		t.Errorf("valid config: %v", err)
	}
}
