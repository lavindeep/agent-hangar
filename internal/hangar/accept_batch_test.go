package hangar

import (
	"strings"
	"testing"
)

// The first machine has different instructions in Claude Code and Codex. Accepting every
// change at once adds all of them, and each tool keeps reading its own text.
func TestAddAllOnAFirstMachineWithTwoToolsAddsEveryFile(t *testing.T) {
	w := newWorld(t)
	claude, codex := "# My rules\nPrefer small diffs.\n", "# Codex rules\nKeep changes small.\n"
	a := w.machine("linuxbox", map[string]string{
		".claude/CLAUDE.md":              claude,
		".claude/skills/review/SKILL.md": skill,
		".codex/AGENTS.md":               codex,
	})
	var ids []string
	for id := range a.changes() {
		ids = append(ids, id)
	}
	if len(ids) != 3 {
		t.Fatalf("want three changes, got %v", ids)
	}
	a.must(a.Accept(ids, nil))
	a.sync()

	if left := a.changes(); len(left) != 0 {
		t.Fatalf("every change should be in the library: %+v", left)
	}
	if got := a.read(".claude/CLAUDE.md"); got != claude {
		t.Fatalf("Claude Code reads %q", got)
	}
	if got := a.read(".codex/AGENTS.md"); got != codex {
		t.Fatalf("Codex reads %q", got)
	}
	if !a.isLink(".claude/skills/review") || !a.isLink(".codex/AGENTS.md") {
		t.Fatal("the skill and the Codex file should come from the library now")
	}
}

// Two machines edited the same skill. Accepting both at once would put one over the other
// unseen, so nothing is accepted.
func TestABatchWithTwoChangesToOneItemAcceptsNothing(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	c := w.machine("gamma", nil)
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"From beta.\n")
	write(t, c.path(".claude/skills/review/SKILL.md"), skill+"From gamma.\n")
	b.sync()
	c.sync()
	a.sync()
	before := run(t, w.remote, "git", "rev-parse", "main")

	err := a.Accept([]string{ChangeID(b.MachineID(), "skills/review"), ChangeID(c.MachineID(), "skills/review")}, nil)
	if err == nil || !strings.Contains(err.Error(), "skills/review") {
		t.Fatalf("want a refusal naming skills/review, got %v", err)
	}
	if after := run(t, w.remote, "git", "rev-parse", "main"); after != before {
		t.Fatal("part of the batch was accepted")
	}
}
