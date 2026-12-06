//go:build !windows

package hangar

import (
	"errors"
	"os"
	"syscall"
)

// lockFile takes the file's exclusive lock, or returns errLockHeld at once when another
// open file holds it.
func lockFile(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return errLockHeld
		}
		return err
	}
}
