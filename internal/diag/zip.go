package diag

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Command is a shell-free command whose output goes into the diagnostics.
type Command struct {
	Name string // file name in the zip
	Args []string
}

// Commands collect what helps most after a failed gig: the app, kiosk and
// network logs of this and the previous boot, kernel messages (USB
// disconnects, under-voltage), and the network state.
var Commands = []Command{
	{"journal-gigprompt.txt", []string{"journalctl", "--no-pager", "-o", "short-iso", "-n", "5000", "-u", "gigprompt"}},
	{"journal-kiosk.txt", []string{"journalctl", "--no-pager", "-o", "short-iso", "-n", "2000", "-u", "gigprompt-kiosk"}},
	{"journal-network.txt", []string{"journalctl", "--no-pager", "-o", "short-iso", "-n", "2000", "-u", "NetworkManager"}},
	{"journal-previous-boot.txt", []string{"journalctl", "--no-pager", "-o", "short-iso", "-n", "3000", "-b", "-1"}},
	{"kernel.txt", []string{"journalctl", "--no-pager", "-o", "short-iso", "-k", "-b", "0", "-n", "2000"}},
	{"boots.txt", []string{"journalctl", "--no-pager", "--list-boots"}},
	{"throttled.txt", []string{"vcgencmd", "get_throttled"}},
	{"network.txt", []string{"ip", "addr"}},
	{"wifi.txt", []string{"nmcli", "device", "status"}},
	{"disks.txt", []string{"df", "-h"}},
	{"usb.txt", []string{"lsusb"}},
	{"os-release.txt", []string{"cat", "/etc/os-release"}},
}

// Diagnostics writes a zip with the given files (zip name -> path; a
// missing file is noted, not fatal), the output of Commands, and extra
// in-memory entries.
func Diagnostics(ctx context.Context, w io.Writer, files map[string]string, extra map[string][]byte) error {
	zw := zip.NewWriter(w)
	var notes []string
	for name, p := range files {
		if err := addFile(zw, name, p); err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", name, err))
		}
	}
	for _, c := range Commands {
		out := runCommand(ctx, c.Args)
		if err := addBytes(zw, "system/"+c.Name, out); err != nil {
			return err
		}
	}
	for name, b := range extra {
		if err := addBytes(zw, name, b); err != nil {
			return err
		}
	}
	if len(notes) > 0 {
		if err := addBytes(zw, "missing.txt", []byte(strings.Join(notes, "\n")+"\n")); err != nil {
			return err
		}
	}
	return zw.Close()
}

func runCommand(ctx context.Context, args []string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	header := "$ " + strings.Join(args, " ") + "\n"
	if err != nil {
		header += "# error: " + err.Error() + "\n"
	}
	return append([]byte(header), out...)
}

func addFile(zw *zip.Writer, name, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	dst, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, f)
	return err
}

func addBytes(zw *zip.Writer, name string, b []byte) error {
	dst, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = dst.Write(b)
	return err
}

// AddDir adds every regular file under dir to the zip below prefix.
func AddDir(zw *zip.Writer, prefix, dir string) error {
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		return addFile(zw, path.Join(prefix, filepath.ToSlash(rel)), p)
	})
}

// AddFile adds one file to the zip.
func AddFile(zw *zip.Writer, name, p string) error { return addFile(zw, name, p) }

// Extract unpacks a zip into dir, accepting only entries for which allow
// returns true and refusing paths that would escape dir. It returns the
// number of files written.
func Extract(r *zip.Reader, dir string, maxBytes int64, allow func(name string) bool) (int, error) {
	var written int64
	n := 0
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Clean(f.Name)
		if strings.HasPrefix(name, "../") || name == ".." || path.IsAbs(name) || strings.Contains(name, "\\") {
			return n, fmt.Errorf("unsafe path %q in zip", f.Name)
		}
		if !allow(name) {
			return n, fmt.Errorf("unexpected file %q in backup", f.Name)
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return n, err
		}
		src, err := f.Open()
		if err != nil {
			return n, err
		}
		out, err := os.Create(dst)
		if err != nil {
			src.Close()
			return n, err
		}
		c, err := io.Copy(out, io.LimitReader(src, maxBytes-written+1))
		src.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return n, err
		}
		written += c
		if written > maxBytes {
			return n, fmt.Errorf("backup is larger than %d MB", maxBytes>>20)
		}
		n++
	}
	return n, nil
}
