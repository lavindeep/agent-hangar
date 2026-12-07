package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On a disk that ignores case, a machine's own Review folder is the library's review
// skill, so it is offered once, and keeping it ends the offer.
func TestAFolderNamedLikeALibrarySkillInAnotherCaseIsOfferedOnce(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err != nil {
		t.Skip("this disk tells names apart by case")
	}
	w := newWorld(t)
	w.library()
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{".claude/skills/Review/SKILL.md": mine})
	id := ChangeID(b.MachineID(), "skills/review")
	if changes := b.changes(); len(changes) != 1 || changes[id].Origin != "found" {
		t.Fatalf("beta's Review folder should be offered once, as its version of skills/review: %+v", changes)
	}
	b.must(b.KeepLocal([]string{id}, nil))
	b.sync()
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("keeping it should end the offer: %+v", changes)
	}
}
