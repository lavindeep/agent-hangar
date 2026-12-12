package service

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

var isProcessInJob = syscall.NewLazyDLL("kernel32.dll").NewProc("IsProcessInJob")

// startNow starts exe serve with no window. The Run entry's conhost --headless quits at once
// when a program, not the login, starts it. Breaking away from the job keeps the program
// running after the terminal or agent shell that ran setup closes, since some end every
// program they started. A job that doesn't allow that refuses the flag, or, further up the
// chain of jobs, keeps the program in. Then the program may stop when that shell closes.
// kept reports whether the program left every job.
func startNow(exe string) (kept bool, err error) {
	const noWindow, breakaway = 0x08000000, 0x01000000
	cmd := exec.Command(exe, "serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow | breakaway}
	err = cmd.Start()
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		cmd = exec.Command(exe, "serve")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow}
		err = cmd.Start()
	}
	if err != nil {
		return false, err
	}
	kept = cmd.SysProcAttr.CreationFlags&breakaway != 0 && !inJob(cmd.Process.Pid)
	return kept, cmd.Process.Release()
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
