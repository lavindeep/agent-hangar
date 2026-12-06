package hangar

import (
	"runtime"
	"strings"
	"testing"
)

func TestADroppedScriptStaysRunnable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows files have no executable bit for git to record")
	}
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md":       []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/scripts/run.sh": []byte("#!/bin/sh\necho run\n"),
		"tool/notes.md":       []byte("# Notes\n"),
	}))

	// Only the file that starts with #! is runnable.
	lines := strings.Split(strings.TrimSpace(run(t, a.Folder(), "git", "ls-tree", "-r", pendingRef(a.MachineID()), "--", "skills/tool")), "\n")
	if len(lines) != 3 {
		t.Fatalf("the waiting skill should hold 3 files, got %q", lines)
	}
	for _, line := range lines {
		if strings.HasSuffix(line, "scripts/run.sh") != strings.HasPrefix(line, "100755") {
			t.Errorf("wrong mode: %s", line)
		}
	}
}
