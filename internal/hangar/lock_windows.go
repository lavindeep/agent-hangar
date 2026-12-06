package hangar

import (
	"os"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

// lockFile takes the file's exclusive lock, or returns errLockHeld at once when another
// open file holds it.
func lockFile(file *os.File) error {
	const exclusiveAndFailImmediately = 0x2 | 0x1
	const errorLockViolation = syscall.Errno(33)
	var overlapped syscall.Overlapped
	ok, _, err := lockFileEx.Call(file.Fd(), exclusiveAndFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	switch {
	case ok != 0:
		return nil
	case err == errorLockViolation:
		return errLockHeld
	}
	return err
}
