package main

import (
	"syscall"
	"unsafe"
)

// flushInput discards terminal input no one has read yet: TIOCFLUSH with FREAD.
func flushInput() {
	fread := int32(1)
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, uintptr(syscall.Stdin), syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&fread)))
}
