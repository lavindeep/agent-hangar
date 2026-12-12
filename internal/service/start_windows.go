package service

import (
	"encoding/binary"
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

var queryJob = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryInformationJobObject")

// startNow starts exe serve with no window. The Run entry's conhost --headless quits at once
// when a program, not the login, starts it. Breaking away from the job keeps the program
// running after the terminal or agent shell that ran setup closes, since some end every
// program they started. A job that doesn't allow that refuses the flag, and then the program
// stays only if the job doesn't end its programs. kept reports whether it stays.
func startNow(exe string) (kept bool, err error) {
	const noWindow, breakaway = 0x08000000, 0x01000000
	start := func(flags uint32) error {
		cmd := exec.Command(exe, "serve")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}
	err = start(noWindow | breakaway)
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return !killsOnClose(), start(noWindow)
	}
	return err == nil, err
}

// killsOnClose reports whether this process's job ends every program in it when it closes,
// assuming it does when the job can't be read.
func killsOnClose() bool {
	const basicLimits, killOnClose = 2, 0x2000
	var limits [64]byte // JOBOBJECT_BASIC_LIMIT_INFORMATION on 64-bit Windows; LimitFlags is at 16
	ok, _, _ := queryJob.Call(0, basicLimits, uintptr(unsafe.Pointer(&limits[0])), uintptr(len(limits)), 0)
	return ok == 0 || binary.LittleEndian.Uint32(limits[16:20])&killOnClose != 0
}
