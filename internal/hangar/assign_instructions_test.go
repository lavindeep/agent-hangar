package hangar

import (
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestInstructionRuleAndAllItsChoicesPublishTogether(t *testing.T) {
	w, a := testLibrary(t)
	seed, err := a.commitOn(a.head(), "Add another file", a.owner(), func(ix *index) error {
		return ix.put("instructions/work.md", []byte("At work.\n"), false)
	})
	a.must(err)
	a.git("push", "origin", seed+":main")
	b := w.claude("beta")
	alpha, beta := a.MachineID()+"/claude", b.MachineID()+"/claude"
	a.write(".claude-extra/x", "")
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
		testutil.Require(t, a.head() == head && w.git("rev-parse", "main") == head, "a failed save published part of the rule")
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
	if a.read(claudeRules) != "At work.\n" || b.read(claudeRules) != "Be brief.\n" {
		t.Fatal("the machines did not apply their own choices")
	}
	testutil.Require(t, a.AssignInstructionsAt(a.head(), "target", alpha, "", nil) != nil, "removing the target rule would leave a conflict")
	a.must(a.AssignInstructionsAt(a.head(), "tool", "claude", "", nil))
	a.must(a.AssignInstructionsAt(a.head(), "target", alpha, "", nil))
	testutil.Require(t, a.read(claudeRules) == "Be brief.\n", "removing the rules should restore the machine file")
}

func TestDashboardChecksTheReviewedCommitAfterFetch(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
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
		testutil.ErrorContains(t, err, "library changed")
	}
	testutil.Require(t, w.git("rev-parse", "main") == b.head(), "a stale edit replaced the newer rule")
}
