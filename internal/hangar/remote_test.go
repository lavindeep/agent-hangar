package hangar

import (
	"path/filepath"
	"testing"
)

func TestADecisionAnotherMachineCantCarryOutIsRefusedWhereItIsMade(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	// The library has notes and plan folders with no SKILL.md file, which beta doesn't count as skills.
	clone := t.TempDir()
	run(t, clone, "git", "clone", "--quiet", w.remote, ".")
	write(t, filepath.Join(clone, "skills", "notes", "README.md"), "Notes.\n")
	write(t, filepath.Join(clone, "skills", "plan", "SKILL.md", "example.md"), "Example.\n")
	run(t, clone, "git", "add", "--", "skills")
	run(t, clone, "git", "-c", "user.name=Alpha", "-c", "user.email=alpha@example.net", "commit", "--quiet", "-m", "Add notes")
	run(t, clone, "git", "push", "--quiet", "origin", "main")
	b := w.machine("beta", map[string]string{
		".claude/skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy.\n---\n",
		".claude/skills/notes/SKILL.md":  "---\nname: notes\ndescription: Notes.\n---\n",
		".claude/skills/plan/SKILL.md":   "---\nname: plan\ndescription: Plan.\n---\n",
	})
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"From beta.\n")
	b.sync()
	a.sync()
	if err := a.KeepLocal([]string{ChangeID(b.MachineID(), "skills/review")}, nil); err == nil {
		t.Fatal("alpha sent a keep for an edit, which beta can't carry out")
	}
	if err := a.Discard([]string{ChangeID(b.MachineID(), "skills/deploy")}, nil); err == nil {
		t.Fatal("alpha sent a discard for a skill the library doesn't have, which beta can't carry out")
	}
	for _, name := range []string{"notes", "plan"} {
		if err := a.Discard([]string{ChangeID(b.MachineID(), "skills/"+name)}, nil); err == nil {
			t.Fatalf("alpha sent a discard for %s, a folder with no SKILL.md file, which beta doesn't count as a skill", name)
		}
	}
	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("beta got decisions it can't carry out: %v", report.Problems)
	}
}
