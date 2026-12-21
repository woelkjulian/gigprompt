// Package footswitch turns key presses from USB footswitches into actions.
//
// USB footswitches identify as keyboards. They are read from evdev rather
// than through the kiosk browser so they keep working when the browser loses
// focus, and grabbed so the browser doesn't also see the keys.
package footswitch

import (
	"fmt"
	"sync"
	"time"

	"github.com/holoplot/go-evdev"
)

type Config struct {
	// Device limits input to devices whose name contains this text. Empty
	// means any device that has one of the configured keys.
	Device string `toml:"device"`
	// HoldMS is how long a pedal must be held for its hold action.
	HoldMS int       `toml:"hold_ms"`
	Grab   bool      `toml:"grab"`
	Keys   []KeySpec `toml:"keys"`
}

// KeySpec binds one key, e.g. KEY_PAGEDOWN, to actions. Hold is optional;
// without it the tap action fires on press, with no delay.
type KeySpec struct {
	Key  string `toml:"key"`
	Tap  string `toml:"tap"`
	Hold string `toml:"hold"`
}

// DefaultConfig fits common two-pedal USB switches, which send PageUp and
// PageDown (or the arrow keys) out of the box.
func DefaultConfig() Config {
	return Config{
		HoldMS: 800,
		Grab:   true,
		Keys: []KeySpec{
			{Key: "KEY_PAGEDOWN", Tap: "next", Hold: "next_song"},
			{Key: "KEY_PAGEUP", Tap: "prev", Hold: "song_start"},
			{Key: "KEY_RIGHT", Tap: "next", Hold: "next_song"},
			{Key: "KEY_LEFT", Tap: "prev", Hold: "song_start"},
		},
	}
}

type binding struct {
	key       string
	tap, hold string
}

// Bindings resolves key names to evdev codes. valid reports whether an
// action name is known to the caller.
func (c Config) bindings(valid func(string) bool) (map[evdev.EvCode]binding, error) {
	codes := map[string]evdev.EvCode{}
	for code, name := range evdev.KEYToString {
		codes[name] = code
	}
	out := map[evdev.EvCode]binding{}
	for _, k := range c.Keys {
		code, ok := codes[k.Key]
		if !ok {
			return nil, fmt.Errorf("footswitch: unknown key %q (use names like KEY_PAGEDOWN)", k.Key)
		}
		for _, a := range []string{k.Tap, k.Hold} {
			if a != "" && !valid(a) {
				return nil, fmt.Errorf("footswitch: unknown action %q for %s", a, k.Key)
			}
		}
		if k.Tap == "" {
			return nil, fmt.Errorf("footswitch: %s needs a tap action", k.Key)
		}
		out[code] = binding{key: k.Key, tap: k.Tap, hold: k.Hold}
	}
	return out, nil
}

// presser decides between tap and hold. A hold fires as soon as the
// threshold is reached, so the singer feels the switch react without
// letting go.
type presser struct {
	mu       sync.Mutex
	bindings map[evdev.EvCode]binding
	hold     time.Duration
	fire     func(key, action string)
	after    func(time.Duration, func()) func() bool
	pending  map[evdev.EvCode]*press
}

type press struct {
	stop func() bool
	held bool
}

func newPresser(b map[evdev.EvCode]binding, hold time.Duration, fire func(key, action string)) *presser {
	return &presser{
		bindings: b,
		hold:     hold,
		fire:     fire,
		after: func(d time.Duration, f func()) func() bool {
			return time.AfterFunc(d, f).Stop
		},
		pending: map[evdev.EvCode]*press{},
	}
}

func (p *presser) down(code evdev.EvCode) {
	b, ok := p.bindings[code]
	if !ok {
		return
	}
	if b.hold == "" {
		p.fire(b.key, b.tap)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending[code] != nil {
		return
	}
	pr := &press{}
	p.pending[code] = pr
	pr.stop = p.after(p.hold, func() {
		p.mu.Lock()
		fire := p.pending[code] == pr && !pr.held
		pr.held = true
		p.mu.Unlock()
		if fire {
			p.fire(b.key, b.hold)
		}
	})
}

func (p *presser) up(code evdev.EvCode) {
	b, ok := p.bindings[code]
	if !ok || b.hold == "" {
		return
	}
	p.mu.Lock()
	pr := p.pending[code]
	delete(p.pending, code)
	tap := pr != nil && !pr.held
	if tap {
		pr.stop()
	}
	p.mu.Unlock()
	if tap {
		p.fire(b.key, b.tap)
	}
}

// Status is what the status page shows about the footswitch.
type Status struct {
	Devices    []string  `json:"devices"`
	LastKey    string    `json:"lastKey,omitempty"`
	LastAction string    `json:"lastAction,omitempty"`
	LastPress  time.Time `json:"lastPress,omitempty"`
	Error      string    `json:"error,omitempty"`
}
