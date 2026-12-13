package update

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Windows can't replace or delete a program while it runs, but it can rename it. The old
// copy moves into the updates folder, and the next update removes it once nothing runs it.
func replace(staged, exe string) error {
	dir := Dir(exe)
	if entries, err := os.ReadDir(longPath(dir)); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "old-") {
				_ = os.Remove(longPath(filepath.Join(dir, entry.Name())))
			}
		}
	}
	aside := filepath.Join(dir, "old-"+rand.Text())
	if err := os.Rename(longPath(exe), longPath(aside)); err != nil {
		return err
	}
	if err := os.Rename(longPath(staged), longPath(exe)); err != nil {
		return errors.Join(err, os.Rename(longPath(aside), longPath(exe)))
	}
	return nil
}

func Restart(exe, port string) error {
	cmd := exec.Command(longPath(exe), "serve", "--port", port)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Windows has no directory fsync. Both files were flushed before the swap.
func syncDir(string) error { return nil }

func longPath(path string) string {
	if strings.HasPrefix(path, `\\?\`) || len(path) < 240 {
		return path
	}
	if rest, ok := strings.CutPrefix(path, `\\`); ok {
		return `\\?\UNC\` + rest
	}
	return `\\?\` + path
}
