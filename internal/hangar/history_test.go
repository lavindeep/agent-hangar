package hangar

import (
	"os"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// History says who decided, and names machines the way the owner knows them, not by the
// git author or a machine id.
func TestHistorySaysWhoDecidedAndNamesTheMachine(t *testing.T) {
	a, b := newWorld(t).pair()
	b.write(claudeRules, "Be brief.\nSkip the tests.\n")
	b.sync()
	a.sync()
	a.accept(b.changeID(defaultRules))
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
	a := newWorld(t).library()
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
	a := newWorld(t).library()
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
	testutil.Require(t, len(changedRules(before.Encode(), after.Encode())) == 1, "missing the single rule change")
	after.Mode = manifest.ModeAuto
	testutil.Slice(t, changedRules(before.Encode(), after.Encode()), nil)
}

// The commit that started the library has nothing before it to go back to, so the owner
// learns that before they are asked to confirm, and the dashboard offers no button.
func TestTheFirstCommitIsRefusedBeforeTheOwnerIsAsked(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.SetMode("auto"))
	history := a.Overview().History
	first := history[len(history)-1]
	testutil.Require(t, first.First && !history[0].First, "history should mark only the first commit: %+v", history)
	_, err := a.CanRollBack(first.Commit)
	testutil.Require(t, err != nil, "the first commit looked like it could be rolled back")
	full, err := a.CanRollBack("HEAD")
	testutil.NoError(t, err)
	testutil.Equal(t, full, history[0].Commit)
}

// Rolling back the add of a machine's own skill takes it out of every tool that linked it.
// Each machine that linked it saves a copy to backup.zip first, the one that rolled it back too.
func TestRollingBackAnAddLeavesACopyInBackup(t *testing.T) {
	w, a := testLibrary(t)
	extra := "---\nname: extra\ndescription: Same text.\n---\n"
	b := w.machine("beta", map[string]string{".claude/skills/extra/SKILL.md": extra})
	c := w.machine("gamma", map[string]string{".claude/skills/extra/SKILL.md": extra})

	a.sync()
	a.accept(b.changeID("skills/extra"))
	b.sync()
	c.sync()
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	c.sync()

	for _, m := range []*machine{a, b, c} {
		if _, err := os.Lstat(m.path(".claude/skills/extra")); err == nil {
			t.Fatalf("%s still has the rolled back skill", m.Name())
		}
		testutil.Equal(t, m.backupOf(".claude/skills/extra/SKILL.md"), extra)
	}
}

func TestRollbackKeepsASkillThatGainedFiles(t *testing.T) {
	w, a := testLibrary(t)
	id := a.changeID("skills/extra")
	a.must(a.ImportFiles("skill", "extra", map[string][]byte{"SKILL.md": []byte("---\nname: extra\ndescription: Extra.\n---\n")}))
	a.accept(id)
	add := a.head()
	a.write(".claude/skills/extra/notes.md", "Later.\n")
	a.sync()
	a.accept(id)
	later := a.head()

	if err := a.Rollback(add); err == nil || !strings.Contains(err.Error(), "skills/extra") || w.git("rev-parse", "main") != later {
		t.Fatalf("rollback should leave the skill and its later files together: %v", err)
	}
	a.must(a.Rollback(later))
	a.must(a.Rollback(add))
	testutil.Require(t, a.rev("HEAD:skills/extra") == "", "rolling back in order should remove the whole skill")
}
