package hangar

import (
	"strings"
	"testing"
)

func TestInstructionRuleAndAllItsChoicesPublishTogether(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	seed, err := a.commitOn(a.head(), "Add another file", a.owner(), func(ix *index) error {
		return ix.put("instructions/work.md", []byte("At work.\n"), false)
	})
	a.must(err)
	run(t, a.Folder(), "git", "push", "origin", seed+":main")
	b := w.machine("beta", map[string]string{".claude/x": ""})
	alpha, beta := a.MachineID()+"/claude", b.MachineID()+"/claude"
	write(t, a.path(".claude-extra/x"), "")
	extra, err := a.AddTarget("claude", a.path(".claude-extra"), "Extra")
	a.must(err)
	a.must(a.AssignInstructions("target", extra, "default.md"))
	a.must(a.AssignInstructions("machine", a.MachineID(), "default.md"))
	a.must(a.AssignInstructions("machine", b.MachineID(), "default.md"))
	// Codex already conflicts on alpha. Only the two Claude targets need choices.
	a.must(a.AssignInstructions("tool", "codex", "work.md"))
	head := a.Overview().History[0].Commit
	save := func(choices map[string]string) error {
		return a.AssignInstructionsAt(head, "tool", "claude", "work.md", choices)
	}
	for _, choices := range []map[string]string{
		{alpha: "work.md"},
		{alpha: "work.md", beta: "missing.md"},
		{alpha: "work.md", beta: "default.md", extra: "work.md"},
		{alpha: "work.md", beta: "default.md", a.MachineID() + "/codex": "work.md"},
	} {
		if err := save(choices); err == nil {
			t.Fatalf("saved invalid choices %v", choices)
		}
		if a.head() != head || run(t, w.remote, "git", "rev-parse", "main") != head {
			t.Fatal("a failed save published part of the rule")
		}
	}

	a.must(save(map[string]string{alpha: "work.md", beta: "default.md"}))
	latest := a.Overview()
	if latest.History[1].Commit != head || !strings.Contains(latest.History[0].Subject, "2 exceptions") {
		t.Fatalf("expected one commit covering both choices, got %+v", latest.History[:2])
	}
	rules := latest.Library.Assignment
	if rules.Tool["claude"] != "work.md" || len(rules.Target) != 3 || rules.Target[extra] != "default.md" ||
		rules.Target[alpha] != "work.md" || rules.Target[beta] != "default.md" {
		t.Fatalf("wrong combined assignment: %+v", rules)
	}
	b.sync()
	if a.read(".claude/CLAUDE.md") != "At work.\n" || b.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("the machines did not apply their own choices")
	}
	if err := a.AssignInstructionsAt(a.head(), "target", alpha, "", nil); err == nil {
		t.Fatal("removing the target rule would leave a conflict")
	}
	a.must(a.AssignInstructionsAt(a.head(), "tool", "claude", "", nil))
	a.must(a.AssignInstructionsAt(a.head(), "target", alpha, "", nil))
	if a.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("removing the rules should restore the machine file")
	}
}

func TestDashboardChecksTheReviewedCommitAfterFetch(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	head := a.Overview().History[0].Commit
	target := a.MachineID() + "/claude"
	b.must(b.AssignInstructions("target", target, "default.md"))
	for _, err := range []error{
		a.RollbackAt(head, head),
		a.AssignOnlyAt(head, "skill", "review", []string{"tool:claude"}),
		a.AssignInstructionsAt(head, "target", target, "", nil),
		a.AssignInstructionsAt(head, "tool", "claude", "default.md", nil),
		a.AssignInstructionsAt(head, "machine", a.MachineID(), "default.md", map[string]string{target: "default.md"}),
	} {
		if err == nil || !strings.Contains(err.Error(), "library changed") {
			t.Fatalf("expected a stale edit error, got %v", err)
		}
	}
	if run(t, w.remote, "git", "rev-parse", "main") != b.head() {
		t.Fatal("a stale edit replaced the newer rule")
	}
}
