package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/manifest"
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
	b := w.machine("beta", map[string]string{".claude/placeholder": ""})
	a.sync()
	var ids []string
	for id, change := range a.changes() {
		ids = append(ids, id)
		toBeta := slices.Contains(change.Reaches, b.MachineID())
		if change.Item == "instructions/linuxbox-codex.md" && toBeta {
			t.Fatal("the Codex file stays with Codex, so it doesn't reach beta")
		}
		if change.Item == "instructions/default.md" && !toBeta {
			t.Fatal("default.md becomes the default, so it reaches beta")
		}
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

// A selection with a manifest edit and a new instructions file keeps both, in either order:
// the edit the owner read, and the default the new file sets.
func TestAManifestEditAndANewInstructionsFileBothLand(t *testing.T) {
	for _, manifestFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("manifest first ", manifestFirst), func(t *testing.T) { bothLand(t, manifestFirst) })
	}
}

func bothLand(t *testing.T, manifestFirst bool) {
	w := newWorld(t)
	a := w.machine("linuxbox", map[string]string{".claude/CLAUDE.md": "# My rules\n"})
	path := filepath.Join(a.Folder(), manifest.File)
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(current)+"\n[skills.review]\nonly = [\"tool:claude\"]\n")
	a.sync()
	edit, found := ChangeID(a.MachineID(), manifest.File), ChangeID(a.MachineID(), "instructions/default.md")
	ids := []string{found, edit}
	if manifestFirst {
		ids = []string{edit, found}
	}
	a.must(a.Accept(ids, nil))
	got := run(t, w.remote, "git", "show", "main:"+manifest.File)
	if !strings.Contains(got, "tool:claude") || !strings.Contains(got, "default.md") {
		t.Fatalf("the library's manifest lost part of the selection:\n%s", got)
	}
}
