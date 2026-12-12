package update

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

// FileRenameInfoEx with POSIX semantics replaces the running image in one
// operation. If the volume doesn't support that, the original stays in place.
func replace(staged, exe string) error {
	staged, exe = longPath(staged), longPath(exe)
	name, err := syscall.UTF16PtrFromString(staged)
	if err != nil {
		return err
	}
	const deleteAccess = 0x10000
	f, err := syscall.CreateFile(name, deleteAccess, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(f)
	path, err := syscall.UTF16FromString(exe)
	if err != nil {
		return err
	}
	const fileRenameInfoEx, replaceExisting, posix = 22, 1, 2
	type renameInfo struct {
		flags  uint32
		root   syscall.Handle
		length uint32
		name   [1]uint16
	}
	size := unsafe.Sizeof(renameInfo{}) + uintptr(2*len(path))
	buffer := make([]byte, size)
	info := (*renameInfo)(unsafe.Pointer(&buffer[0]))
	info.flags = replaceExisting | posix
	info.length = uint32(2 * (len(path) - 1))
	copy(unsafe.Slice(&info.name[0], len(path)), path)
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetFileInformationByHandle")
	ok, _, err := set.Call(uintptr(f), fileRenameInfoEx, uintptr(unsafe.Pointer(info)), size)
	if ok == 0 {
		return &os.LinkError{Op: "update", Old: staged, New: exe, Err: err}
	}
	return nil
}

func Restart(exe, port string) error {
	cmd := exec.Command(longPath(exe), "serve", "--port", port)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Windows has no directory fsync. Both files were flushed before the swap.
func syncDir(string) error { return nil }

func longPath(path string) string {
	if strings.HasPrefix(path, `\\?\`) || len(path) < 240 {
		return path
	}
	if rest, ok := strings.CutPrefix(path, `\\`); ok {
		return `\\?\UNC\` + rest
	}
	return `\\?\` + path
}
