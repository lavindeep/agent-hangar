package service

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// fake puts a script named after the service manager alone on PATH, so the test never
// reaches the real one.
func fake(t *testing.T, name, body string) {
	t.Helper()
	bin := t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755))
	t.Setenv("PATH", bin)
}

func TestUninstallKeepsTheServiceWhenItCantStopIt(t *testing.T) {
	home := t.TempDir()
	var installed string
	switch runtime.GOOS {
	case "linux":
		fake(t, "systemctl", "echo 'Failed to connect to bus: No medium found' >&2; exit 1")
		installed = unitPath(home)
	case "darwin":
		// print fails too, but not because the agent is missing.
		fake(t, "launchctl", "echo 'Boot-out failed: 5: Input/output error' >&2; exit 5")
		installed = plistPath(home)
	default:
		t.Skip("Windows stops every other hangar.exe and has no file to keep")
	}
	testutil.NoError(t, writeFile(installed, "installed"))
	err := Uninstall(home)
	testutil.Require(t, err != nil, "Uninstall reported success though the service is still running")
	if runtime.GOOS == "linux" {
		for _, want := range []string{"Failed to connect to bus", "systemctl --user disable --now hangar.service", "run this command again"} {
			testutil.Check(t, strings.Contains(err.Error(), want), "the error doesn't say %q: %v", want, err)
		}
	}
	if _, err := os.Stat(installed); err != nil {
		t.Fatal("Uninstall removed the service's file though the service is still running")
	}
}

func TestUninstallTreatsAStoppedLaunchAgentAsStopped(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launch agents are macOS only")
	}
	home := t.TempDir()
	fake(t, "launchctl", `[ "$1" = print ] && { echo 'Could not find service "dev.hangar.serve" in domain for port' >&2; exit 113; }; echo 'Boot-out failed: 3: No such process' >&2; exit 3`)
	testutil.NoError(t, writeFile(plistPath(home), "installed"))
	testutil.NoError(t, Uninstall(home))
}

func TestFailedFirstInstallDoesNotLeaveAServiceToStop(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd user services are Linux only")
	}
	for _, step := range []string{"daemon-reload", "enable"} {
		t.Run(step, func(t *testing.T) {
			home := t.TempDir()
			fake(t, "systemctl", `[ "$2" != `+step+` ]`)
			if _, _, err := Install(home, "/bin/hangar"); err == nil || Installed(home) {
				t.Fatalf("failed %s left a service to stop: %v", step, err)
			}
			testutil.NoError(t, writeFile(unitPath(home), "installed"))
			if _, _, err := Install(home, "/bin/hangar"); err == nil || !Installed(home) {
				t.Fatalf("failed %s forgot an existing service: %v", step, err)
			}
		})
	}
}
