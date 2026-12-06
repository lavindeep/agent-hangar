package hangar

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAHookRunsHangarFromAFolderWithShellCharactersInItsName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shells only")
	}
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/x": ""})
	a.env.Exe = filepath.Join(t.TempDir(), "dir\\$HOME`x`\"q", "hangar")
	write(t, a.env.Exe, "#!/bin/sh\necho ran \"$@\"\n")
	a.must(os.Chmod(a.env.Exe, 0o755))
	a.sync()
	var settings struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	a.must(json.Unmarshal([]byte(a.read(".claude/settings.json")), &settings))
	command := settings.Hooks["PreToolUse"][0].Hooks[0].Command
	out, err := exec.Command("sh", "-c", command).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ran hook guard --tool claude" {
		t.Fatalf("%s: %v %s", command, err, out)
	}
}
