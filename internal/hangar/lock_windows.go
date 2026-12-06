package hangar

import (
	"os"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

// lockFile takes the file's exclusive lock, or fails at once when another open file holds it.
func lockFile(file *os.File) error {
	const exclusiveAndFailImmediately = 0x2 | 0x1
	var overlapped syscall.Overlapped
	ok, _, err := lockFileEx.Call(file.Fd(), exclusiveAndFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if ok == 0 {
		return err
	}
	return nil
}
