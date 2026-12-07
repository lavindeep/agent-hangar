package hangar

import (
	"os"
	"path/filepath"
	"testing"
)

// On a disk that ignores case, a skill link renamed only by case is still the library's
// link, so a sync keeps it.
func TestASkillLinkRenamedByCaseSurvivesASync(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err != nil {
		t.Skip("this disk tells names apart by case")
	}
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	if err := os.Rename(b.path(".claude/skills/review"), b.path(".claude/skills/Review")); err != nil {
		t.Fatal(err)
	}
	b.sync()
	if !b.isLink(".claude/skills/review") {
		t.Fatalf("the sync removed beta's review link after it was renamed to Review")
	}
}
