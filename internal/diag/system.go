// Package diag collects system health for the status page and builds the
// diagnostics and backup zips.
package diag

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Throttle describes `vcgencmd get_throttled`. Under-voltage from a weak
// power supply is the most common cause of a Pi misbehaving on stage.
type Throttle struct {
	Raw  string   `json:"raw"`
	Now  []string `json:"now"`
	Past []string `json:"past"`
}

var throttleBits = []struct {
	bit  uint
	text string
}{
	{0, "under-voltage"},
	{1, "CPU frequency capped"},
	{2, "throttled"},
	{3, "temperature limit"},
}

// ParseThrottled reads output like "throttled=0x50005".
func ParseThrottled(out string) (Throttle, error) {
	v := strings.TrimSpace(out)
	v = strings.TrimPrefix(v, "throttled=")
	n, err := strconv.ParseUint(strings.TrimPrefix(v, "0x"), 16, 32)
	if err != nil {
		return Throttle{}, fmt.Errorf("unexpected vcgencmd output %q", out)
	}
	t := Throttle{Raw: v, Now: []string{}, Past: []string{}}
	for _, b := range throttleBits {
		if n&(1<<b.bit) != 0 {
			t.Now = append(t.Now, b.text)
		}
		if n&(1<<(b.bit+16)) != 0 {
			t.Past = append(t.Past, b.text)
		}
	}
	return t, nil
}

// ReadThrottled returns nil when not running on a Raspberry Pi.
func ReadThrottled(ctx context.Context) (*Throttle, error) {
	if _, err := exec.LookPath("vcgencmd"); err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "vcgencmd", "get_throttled").Output()
	if err != nil {
		return nil, err
	}
	t, err := ParseThrottled(string(out))
	return &t, err
}

// CPUTemp returns the SoC temperature in °C, or false off-Pi.
func CPUTemp() (float64, bool) {
	b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp")
	if err != nil {
		return 0, false
	}
	milli, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, false
	}
	return float64(milli) / 1000, true
}

// Model is the Pi model from the device tree, or the OS name elsewhere.
func Model() string {
	if b, err := os.ReadFile("/proc/device-tree/model"); err == nil {
		return strings.TrimRight(string(b), "\x00\n")
	}
	return "unknown"
}

// DiskFree returns free and total bytes of the filesystem holding path.
func DiskFree(path string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize)
	return st.Bavail * bs, st.Blocks * bs, nil
}

// RootIsOverlay reports whether "/" is the read-only overlay, in which case
// everything written outside the data stick is lost at power-off.
func RootIsOverlay() bool {
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[1] == "/" && f[2] == "overlay" {
			return true
		}
	}
	return false
}

// SeparateDevice reports whether path is on another filesystem than "/",
// i.e. whether the data dir really is on the data stick.
func SeparateDevice(path string) (bool, error) {
	a, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	b, err := os.Stat("/")
	if err != nil {
		return false, err
	}
	return a.Sys().(*syscall.Stat_t).Dev != b.Sys().(*syscall.Stat_t).Dev, nil
}
