package hangar

import (
	"os"
	"runtime"
	"testing"
)

func TestTheDiffShowsExecutableFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	script := a.path(".claude/skills/review/run.sh")
	write(t, script, "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	diff, err := a.ChangeDiff(id, "")
	if err != nil || len(diff.Files) != 1 || diff.Files[0].Status != "added" || diff.Files[0].Mode != "+x" {
		t.Fatalf("the diff should show that the new script is executable: %+v %v", diff, err)
	}
	a.must(a.Accept([]string{id}, nil))
	if err := os.Chmod(script, 0o644); err != nil {
		t.Fatal(err)
	}
	a.sync()
	diff, err = a.ChangeDiff(id, "")
	if err != nil || len(diff.Files) != 1 || diff.Files[0].Mode != "-x" || diff.Files[0].Patch != "" {
		t.Fatalf("the diff should show only that run.sh stops being executable: %+v %v", diff, err)
	}
}
