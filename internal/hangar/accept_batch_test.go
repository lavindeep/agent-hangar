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

func TestSharingRulesNeedTheirOwnReview(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.libraryPath("skills/review/SKILL.md"), skill+"Draft.\n")
	m, err := a.readManifest(a.head())
	a.must(err)
	a.must(m.SetOnly("skill", "review", []string{"tool:claude"}))
	write(t, a.libraryPath(manifest.File), string(m.Encode()))
	a.sync()
	head := a.head()
	var ids []string
	versions := map[string]string{}
	for id, change := range a.changes() {
		ids = append(ids, id)
		versions[id] = change.Version
	}
	if err := a.AcceptAt(head, ids, versions, false); err == nil || !strings.Contains(err.Error(), manifest.File) || a.head() != head {
		t.Fatalf("the rule can change the skill's recipients, expected the whole batch to be refused, got %v", err)
	}
}

// A manifest edit and a new instructions file can both assign a tool, so a selection with
// both is refused whole, in either order.
func TestAManifestEditAndANewInstructionsFileAreRefusedTogether(t *testing.T) {
	for _, manifestFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("manifest first ", manifestFirst), func(t *testing.T) { refusedTogether(t, manifestFirst) })
	}
}

func refusedTogether(t *testing.T, manifestFirst bool) {
	w := newWorld(t)
	a := w.machine("linuxbox", map[string]string{".claude/CLAUDE.md": "# My rules\n"})
	path := filepath.Join(a.Folder(), manifest.File)
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(current)+"\n[skills.review]\nonly = [\"tool:claude\"]\n")
	a.sync()
	before := run(t, w.remote, "git", "rev-parse", "main")
	edit, found := ChangeID(a.MachineID(), manifest.File), ChangeID(a.MachineID(), "instructions/default.md")
	ids := []string{found, edit}
	if manifestFirst {
		ids = []string{edit, found}
	}
	if err := a.Accept(ids, nil); err == nil || !strings.Contains(err.Error(), "Nothing in this selection was accepted") {
		t.Fatalf("want the selection refused, got %v", err)
	}
	if after := run(t, w.remote, "git", "rev-parse", "main"); after != before {
		t.Fatal("part of the selection was accepted")
	}
}

// Two machines' own versions of one instructions file each become a separate file.
func TestTwoMachinesOwnInstructionsCanBothBeAddedAsSeparateFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Beta's rules.\n"})
	c := w.machine("gamma", map[string]string{".claude/CLAUDE.md": "Gamma's rules.\n"})
	a.sync()
	fromBeta, fromGamma := ChangeID(b.MachineID(), "instructions/default.md"), ChangeID(c.MachineID(), "instructions/default.md")
	a.must(a.AcceptSeparate([]string{fromBeta, fromGamma, fromBeta}, nil))
	files := run(t, w.remote, "git", "ls-tree", "--name-only", "main", "instructions/")
	if files != "instructions/beta-claude.md\ninstructions/default.md\ninstructions/gamma-claude.md" {
		t.Fatalf("both machines' files should be in the library:\n%s", files)
	}
}
