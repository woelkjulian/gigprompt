package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"teleprompter/internal/footswitch"
)

func TestDefaultIsWrittenAndMatchesBuiltinDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Footswitch, footswitch.DefaultConfig()) {
		t.Errorf("default file decodes to\n%+v\nwant\n%+v", c.Footswitch, footswitch.DefaultConfig())
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("default not written: %v", err)
	}
}

func TestExistingFileIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	custom := "[footswitch]\nhold_ms = 500\n[[footswitch.keys]]\nkey = \"KEY_B\"\ntap = \"next\"\n"
	os.WriteFile(path, []byte(custom), 0o644)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Footswitch.HoldMS != 500 || len(c.Footswitch.Keys) != 1 || c.Footswitch.Keys[0].Key != "KEY_B" {
		t.Errorf("got %+v", c.Footswitch)
	}
	if data, _ := os.ReadFile(path); string(data) != custom {
		t.Error("existing config was overwritten")
	}
}

func TestTyposAreReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte("[footswitch]\nhold_msec = 500\n"), 0o644)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "hold_msec") {
		t.Errorf("got %v", err)
	}
}
