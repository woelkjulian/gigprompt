package footswitch

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/holoplot/go-evdev"
)

const scanInterval = 2 * time.Second

// Reader watches /dev/input for footswitches, including ones plugged in
// later or re-plugged after a cable was pulled.
type Reader struct {
	cfg      Config
	log      *slog.Logger
	bindings map[evdev.EvCode]binding
	presser  *presser

	mu      sync.Mutex
	open    map[string]string // path -> device name
	status  Status
	lastErr string
}

// New validates cfg. act runs an action; valid reports whether an action
// name exists.
func New(cfg Config, log *slog.Logger, valid func(string) bool, act func(action string)) (*Reader, error) {
	b, err := cfg.bindings(valid)
	if err != nil {
		return nil, err
	}
	r := &Reader{cfg: cfg, log: log, bindings: b, open: map[string]string{}}
	hold := time.Duration(cfg.HoldMS) * time.Millisecond
	if hold <= 0 {
		hold = 800 * time.Millisecond
	}
	r.presser = newPresser(b, hold, func(key, action string) {
		r.mu.Lock()
		r.status.LastKey, r.status.LastAction, r.status.LastPress = key, action, time.Now()
		r.mu.Unlock()
		log.Info("footswitch", "key", key, "action", action)
		act(action)
	})
	return r, nil
}

func (r *Reader) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.status
	s.Devices = []string{}
	for _, name := range r.open {
		s.Devices = append(s.Devices, name)
	}
	slices.Sort(s.Devices)
	return s
}

// Run scans for devices until ctx is done.
func (r *Reader) Run(ctx context.Context) {
	t := time.NewTicker(scanInterval)
	defer t.Stop()
	for {
		r.scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *Reader) scan(ctx context.Context) {
	paths, err := evdev.ListDevicePaths()
	r.setError(err)
	if err != nil {
		return
	}
	for _, p := range paths {
		r.mu.Lock()
		_, isOpen := r.open[p.Path]
		r.mu.Unlock()
		if isOpen || (r.cfg.Device != "" && !strings.Contains(strings.ToLower(p.Name), strings.ToLower(r.cfg.Device))) {
			continue
		}
		dev, err := evdev.Open(p.Path)
		if err != nil {
			continue
		}
		if !r.hasBoundKey(dev) {
			dev.Close()
			continue
		}
		if r.cfg.Grab {
			if err := dev.Grab(); err != nil {
				r.log.Warn("footswitch grab failed; the kiosk browser will see its keys too", "device", p.Name, "err", err)
			}
		}
		r.mu.Lock()
		r.open[p.Path] = p.Name
		r.mu.Unlock()
		r.log.Info("footswitch connected", "device", p.Name, "path", p.Path)
		go r.read(ctx, dev, p)
	}
}

func (r *Reader) setError(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if msg != "" && msg != r.lastErr {
		r.log.Warn("footswitch: cannot list input devices", "err", err)
	}
	r.lastErr = msg
	r.status.Error = msg
}

func (r *Reader) hasBoundKey(dev *evdev.InputDevice) bool {
	for _, code := range dev.CapableEvents(evdev.EV_KEY) {
		if _, ok := r.bindings[code]; ok {
			return true
		}
	}
	return false
}

func (r *Reader) read(ctx context.Context, dev *evdev.InputDevice, p evdev.InputPath) {
	stop := context.AfterFunc(ctx, func() { dev.Close() })
	defer stop()
	defer func() {
		dev.Close()
		r.mu.Lock()
		delete(r.open, p.Path)
		r.mu.Unlock()
	}()
	for {
		ev, err := dev.ReadOne()
		if err != nil {
			if ctx.Err() == nil {
				r.log.Warn("footswitch disconnected", "device", p.Name, "err", err)
			}
			return
		}
		if ev.Type != evdev.EV_KEY {
			continue
		}
		switch ev.Value {
		case 1:
			r.presser.down(ev.Code)
		case 0:
			r.presser.up(ev.Code)
		}
		// Value 2 is key repeat while held; the presser does its own timing.
	}
}
