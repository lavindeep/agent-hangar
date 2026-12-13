//go:build !windows

package update

import (
	"os"
	"syscall"
)

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func replace(staged, exe string) error { return os.Rename(staged, exe) }

func longPath(path string) string { return path }

func Restart(exe, port string) error {
	return syscall.Exec(exe, []string{exe, "serve", "--port", port}, os.Environ())
}
