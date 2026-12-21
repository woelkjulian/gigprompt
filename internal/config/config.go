// Package config loads config.toml from the data directory, which lives on
// the data stick, so settings survive swapping the SD card or the Pi.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/BurntSushi/toml"

	"teleprompter/internal/footswitch"
)

type Config struct {
	Footswitch footswitch.Config `toml:"footswitch"`
}

// Default is written on first start so the file can be edited by hand.
const Default = `# Prompter settings. Restart the prompter service after editing.

[footswitch]
# Only use input devices whose name contains this text ("" = any device that
# sends one of the keys below). The status page shows the connected names.
device = ""
# How long a pedal must be held for its "hold" action, in milliseconds.
hold_ms = 800
# Take the keys exclusively, so the display browser doesn't see them too.
grab = true

# Actions: next, prev, next_song, song_start, font_up, font_down.
# "hold" is optional; without it "tap" fires immediately on press.
# Most two-pedal USB switches send PageDown/PageUp or the arrow keys. For a
# third pedal, add its key here, for example:
#   [[footswitch.keys]]
#   key = "KEY_B"
#   tap = "next_song"

[[footswitch.keys]]
key = "KEY_PAGEDOWN"
tap = "next"
hold = "next_song"

[[footswitch.keys]]
key = "KEY_PAGEUP"
tap = "prev"
hold = "song_start"

[[footswitch.keys]]
key = "KEY_RIGHT"
tap = "next"
hold = "next_song"

[[footswitch.keys]]
key = "KEY_LEFT"
tap = "prev"
hold = "song_start"
`

// Load reads path, creating it with Default if it doesn't exist.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(path, []byte(Default), 0o644); err != nil {
			return Config{}, err
		}
		data = []byte(Default)
	} else if err != nil {
		return Config{}, err
	}
	var c Config
	md, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return Config{}, fmt.Errorf("%s: unknown setting %q", path, undecoded[0].String())
	}
	return c, nil
}
