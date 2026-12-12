package hangar

import (
	"testing"

	"github.com/lavindeep/agent-hangar/internal/manifest"
)

// History says who decided, and names machines the way the owner knows them, not by the
// git author or a machine id.
func TestHistorySaysWhoDecidedAndNamesTheMachine(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nSkip the tests.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	a.must(a.AssignOnly("skill", "review", []string{"machine:" + b.MachineID()}))
	history := a.Overview().History
	if history[1].By != "you" {
		t.Fatalf("the acceptance reads by %q", history[1].By)
	}
	if history[0].Subject != "Limit review to beta" {
		t.Fatalf("the limit reads %q", history[0].Subject)
	}
}

func TestHistoryLinksAnUndoAndShowsTheRuleItRemoved(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.AssignInstructions("tool", "claude", "default.md"))
	add := a.Overview().History[0].Commit
	diff, err := a.HistoryDiff(add)
	a.must(err)
	if rule := diff.Instructions; rule == nil || rule.Target != "tool:claude" || rule.Before != nil || rule.After == nil || *rule.After != "default.md" {
		t.Fatalf("added rule = %+v", rule)
	}
	a.must(a.Rollback(add))
	undo := a.Overview().History[0]
	diff, err = a.HistoryDiff(undo.Commit)
	a.must(err)
	if rule := diff.Instructions; rule == nil || rule.Target != "tool:claude" || rule.After != nil || rule.Before == nil || *rule.Before != "default.md" {
		t.Fatalf("removed rule = %+v", rule)
	}
	a.must(a.Rollback(undo.Commit))
	h := a.Overview().History
	if h[0].RollbackOf != undo.Commit || h[1].RollbackOf != add || !h[1].RolledBack || h[2].RolledBack {
		t.Fatalf("history after redo = %+v", h[:3])
	}
}

func TestHistoryShowsRulesTogetherAndResolvesTheTargetAtThatCommit(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	id := a.MachineID() + "/claude.work"
	a.must(a.editManifest("Set instructions with an exception", func(m *manifest.Manifest, _ accepted) error {
		m.Instructions.Tool = map[string]string{"claude": "default.md"}
		m.Instructions.Target = map[string]string{id: "default.md"}
		return nil
	}))
	commit := a.head()
	a.must(a.AssignInstructions("target", id, ""))
	diff, err := a.HistoryDiff(commit)
	a.must(err)
	if diff.Instructions == nil || diff.Instructions.Target != "tool:claude" || len(diff.AdditionalRules) != 1 {
		t.Fatalf("missing rule or exception: %+v", diff)
	}
	rule := diff.AdditionalRules[0]
	if rule.Target != "target:"+id || rule.Before != nil || rule.After == nil || *rule.After != "default.md" || rule.Inherited == nil || *rule.Inherited != "default.md" {
		t.Fatalf("added exception = %+v", rule)
	}
}

func TestHistoryUsesTheInheritedFileOnlyWhenTheRulesAgree(t *testing.T) {
	m := manifest.New()
	m.Instructions.Default = "default.md"
	m.Instructions.Tool = map[string]string{"claude": "work.md"}
	m.Instructions.Machine = map[string]string{"beta": "home.md"}
	before := m
	before.Instructions.Target = map[string]string{"alpha/claude.work": "other.md", "beta/claude": "other.md"}
	rules := changedRules(before.Encode(), m.Encode())
	if len(rules) != 2 || rules[0].After != nil || rules[0].Inherited == nil || *rules[0].Inherited != "work.md" || rules[1].Inherited != nil {
		t.Fatalf("removed exceptions = %+v", rules)
	}
}

func TestHistoryKeepsTheWholePatchWhenRulesAndModeChange(t *testing.T) {
	before := manifest.New()
	before.Instructions.Default = "default.md"
	after := before
	after.Instructions.Default = "work.md"
	if len(changedRules(before.Encode(), after.Encode())) != 1 {
		t.Fatal("missing the single rule change")
	}
	after.Mode = manifest.ModeAuto
	if rules := changedRules(before.Encode(), after.Encode()); len(rules) != 0 {
		t.Fatalf("summarizing only these rules would hide the mode change: %+v", rules)
	}
}
