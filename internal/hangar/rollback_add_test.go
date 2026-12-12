package hangar

import (
	"os"
	"strings"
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

func TestRollbackKeepsASkillThatGainedFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	id := ChangeID(a.MachineID(), "skills/extra")
	a.must(a.ImportFiles("skill", "extra", map[string][]byte{"SKILL.md": []byte("---\nname: extra\ndescription: Extra.\n---\n")}))
	a.must(a.Accept([]string{id}, nil))
	add := a.head()
	write(t, a.path(".claude/skills/extra/notes.md"), "Later.\n")
	a.sync()
	a.must(a.Accept([]string{id}, nil))
	later := a.head()

	if err := a.Rollback(add); err == nil || !strings.Contains(err.Error(), "skills/extra") || run(t, w.remote, "git", "rev-parse", "main") != later {
		t.Fatalf("rollback should leave the skill and its later files together: %v", err)
	}
	a.must(a.Rollback(later))
	a.must(a.Rollback(add))
	if a.rev("HEAD:skills/extra") != "" {
		t.Fatal("rolling back in order should remove the whole skill")
	}
}
