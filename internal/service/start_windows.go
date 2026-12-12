package service

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

const noWindow, breakaway, suspended = 0x08000000, 0x01000000, 0x00000004

var isProcessInJob = syscall.NewLazyDLL("kernel32.dll").NewProc("IsProcessInJob")

// outlives reports whether a program this command starts can leave every job, so it keeps
// running after the terminal or agent shell that ran this command closes. Some shells end
// every program they started. A job that doesn't allow leaving refuses the flag, or, further
// up the chain of jobs, keeps the program in. It finds out with a suspended copy that it ends.
// It returns an error when Windows can't start the program at all.
func outlives(exe string) (bool, error) {
	cmd := exec.Command(exe, "version")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow | breakaway | suspended}
	if err := cmd.Start(); errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	kept := !inJob(cmd.Process.Pid)
	// A suspended copy that can't be ended would never let Wait return.
	if cmd.Process.Kill() == nil {
		cmd.Wait()
	}
	return kept, nil
}

// startNow starts exe serve with no window and out of every job. The Run entry's conhost
// --headless quits at once when a program, not the login, starts it.
func startNow(exe string) error {
	cmd := exec.Command(exe, "serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow | breakaway}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// inJob reports whether the process is in any job, or can't be checked.
func inJob(pid int) bool {
	const queryLimitedInformation = 0x1000
	process, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid))
	if err != nil {
		return true
	}
	defer syscall.CloseHandle(process)
	var result int32
	ok, _, _ := isProcessInJob.Call(uintptr(process), 0, uintptr(unsafe.Pointer(&result)))
	return ok == 0 || result != 0
}
