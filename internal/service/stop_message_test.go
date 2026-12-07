package service

import (
	"runtime"
	"strings"
	"testing"
)

func TestAFailedStopOnLinuxSaysWhatToDoNext(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd user services are Linux only")
	}
	home := t.TempDir()
	fake(t, "systemctl", "echo 'Failed to connect to bus: No medium found' >&2; exit 1")
	if err := writeFile(unitPath(home), "installed"); err != nil {
		t.Fatal(err)
	}
	err := Uninstall(home)
	if err == nil {
		t.Fatal("Uninstall reported success though the service is still running")
	}
	for _, want := range []string{"Failed to connect to bus", "systemctl --user disable --now hangar.service", "run this command again"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error doesn't say %q: %v", want, err)
		}
	}
}
