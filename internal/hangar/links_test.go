package hangar

import (
	"os"
	"path/filepath"
	"testing"
)

func TestALinkInASkillNeverLeavesItsMachine(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	outside := filepath.Join(t.TempDir(), "notes.txt")
	write(t, outside, "on alpha only\n")
	a.must(os.Symlink(outside, filepath.Join(a.Folder(), "skills", "review", "notes.txt")))
	a.sync()

	if a.rev(pendingRef(a.MachineID())+":skills/review/notes.txt") != "" {
		t.Fatal("the link was uploaded with the waiting changes")
	}
	if err := a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil); err == nil {
		t.Fatal("a skill holding a link was accepted")
	}
}
