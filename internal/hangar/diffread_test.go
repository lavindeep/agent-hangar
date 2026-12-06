package hangar

import (
	"os"
	"strings"
	"testing"
)

func TestReadingThisMachinesDiffChangesNothingOnDisk(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Then run the tests.\n")
	a.sync()
	a.must(os.Remove(a.path(".codex/AGENTS.md")))

	diff, err := a.ChangeDiff(ChangeID(a.MachineID(), "skills/review"), "")
	if err != nil || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "+Then run the tests.") {
		t.Fatalf("alpha should see its own edit: %v %+v", err, diff)
	}
	if _, err := os.Lstat(a.path(".codex/AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("reading a diff put back a link, which only a sync may do")
	}
}
