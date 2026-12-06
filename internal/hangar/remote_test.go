package hangar

import "testing"

func TestADecisionAnotherMachineCantCarryOutIsRefusedWhereItIsMade(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy.\n---\n"})
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"From beta.\n")
	b.sync()
	a.sync()
	if err := a.KeepLocal([]string{ChangeID(b.MachineID(), "skills/review")}, nil); err == nil {
		t.Fatal("alpha sent a keep for an edit, which beta can't carry out")
	}
	if err := a.Discard([]string{ChangeID(b.MachineID(), "skills/deploy")}, nil); err == nil {
		t.Fatal("alpha sent a discard for a skill the library doesn't have, which beta can't carry out")
	}
	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("beta got decisions it can't carry out: %v", report.Problems)
	}
}
