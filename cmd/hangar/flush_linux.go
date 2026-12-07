//go:build linux && !mips && !mipsle && !mips64 && !mips64le && !ppc64 && !ppc64le

package main

import "syscall"

// flushInput discards terminal input no one has read yet: TCFLSH with TCIFLUSH, which the
// syscall package doesn't name on every architecture.
func flushInput() {
	const tcflsh, tciflush = 0x540B, 0
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, uintptr(syscall.Stdin), tcflsh, tciflush)
}
