//go:build !windows

package hangar

import (
	"os"
	"syscall"
)

// lockFile takes the file's exclusive lock, or fails at once when another open file holds it.
func lockFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
