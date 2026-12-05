package gitx

import (
	"os/exec"
	"syscall"
)

// The background program has no console, so without this every git it starts flashes a window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
