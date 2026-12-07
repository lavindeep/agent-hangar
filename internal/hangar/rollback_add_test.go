package hangar

import (
	"os"
	"testing"
)

// Rolling back the add of a machine's own skill takes it out of every tool that linked it.
// Each machine that linked it saves a copy to backup.zip first, the one that rolled it back too.
func TestRollingBackAnAddLeavesACopyInBackup(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	extra := "---\nname: extra\ndescription: Same text.\n---\n"
	b := w.machine("beta", map[string]string{".claude/skills/extra/SKILL.md": extra})
	c := w.machine("gamma", map[string]string{".claude/skills/extra/SKILL.md": extra})

	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/extra")}, nil))
	b.sync()
	c.sync()
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	c.sync()

	for _, m := range []*machine{a, b, c} {
		if _, err := os.Lstat(m.path(".claude/skills/extra")); err == nil {
			t.Fatalf("%s still has the rolled back skill", m.Name())
		}
		if got := m.backupOf(".claude/skills/extra/SKILL.md"); got != extra {
			t.Fatalf("%s's backup of extra: %q", m.Name(), got)
		}
	}
}
