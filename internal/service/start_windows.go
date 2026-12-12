package service

import (
	"errors"
	"os/exec"
	"syscall"
)

// startNow starts exe serve with no window. The Run entry's conhost --headless quits at once
// when a program, not the login, starts it. Breaking away from the job keeps the program
// running after the terminal or agent shell that ran setup closes, since some end every
// program they started. A job that doesn't allow that refuses the flag, and then the program
// may stop when that shell closes. kept reports whether it broke away.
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
		return false, start(noWindow)
	}
	return err == nil, err
}
