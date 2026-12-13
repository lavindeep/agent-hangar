package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestALinkInASkillNeverLeavesItsMachine(t *testing.T) {
	a := newWorld(t).library()
	outside := filepath.Join(t.TempDir(), "notes.txt")
	write(t, outside, "on alpha only\n")
	a.must(os.Symlink(outside, a.libraryPath("skills/review/notes.txt")))
	a.sync()

	testutil.Require(t, a.rev(pendingRef(a.MachineID())+":skills/review/notes.txt") == "", "the link was uploaded with the waiting changes")
	testutil.Require(t, a.Accept([]string{a.changeID(reviewDir)}, nil) != nil, "a skill holding a link was accepted")
}

func TestALinkInTheWayOfALibraryItemIsToldToTheOwnerNotToAgents(t *testing.T) {
	w := newWorld(t).seedLibrary()
	home := filepath.Join(w.root, "beta", "home")
	dotfiles := filepath.Join(home, "dotfiles", "review")
	write(t, filepath.Join(dotfiles, "SKILL.md"), "Review the owner's way.\n")
	link := filepath.Join(home, ".claude", "skills", "review")
	testutil.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	testutil.NoError(t, os.Symlink(dotfiles, link))
	b := w.machine("beta", nil)
	report := b.sync()
	want := "~/.claude/skills/review links to " + dotfiles + ", so Agent Hangar didn't put the library's skills/review there. Remove that link to let Agent Hangar put it there."
	testutil.Check(t, slices.Contains(report.Problems, want), "the owner should still hear about the link: %q", report.Problems)
	testutil.Check(t, slices.Contains(report.OwnerOnly, want), "agent sessions shouldn't repeat what only the owner can fix: %q", report.OwnerOnly)
	testutil.CheckEqual(t, place.LinkTarget(b.path(".claude/skills/review")), dotfiles)
}

// A tool can reach a library file through a link of the owner's. It reads that library item,
// named by where the link leads, and it isn't a file of the tool's own.
func TestAToolReadingTheLibraryThroughAnotherLinkCountsTheItemItReaches(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "lint", map[string][]byte{"lint/SKILL.md": []byte("---\nname: lint\ndescription: Lint.\n---\n")}))
	a.accept(a.changeID("skills/lint"))
	library, err := os.Readlink(a.path(claudeRules))
	testutil.NoError(t, err)
	library = filepath.Dir(filepath.Dir(library))
	relink := func(rel, alias, to string) {
		t.Helper()
		os.RemoveAll(a.path(rel))
		a.must(os.MkdirAll(filepath.Dir(a.path(rel)), 0o755))
		a.must(os.MkdirAll(filepath.Dir(a.path(alias)), 0o755))
		a.must(os.Symlink(filepath.Join(library, to), a.path(alias)))
		a.must(os.Symlink(a.path(alias), a.path(rel)))
	}
	relink(claudeRules, "aliases/CLAUDE.md", defaultRules)
	relink(".claude/skills/review", "aliases/review", reviewDir)
	// Subagents that lead to a skill's file, or to a file in a folder under agents/, aren't
	// library subagents, so they are Claude Code's own.
	relink(".claude/agents/reader.md", "aliases/reader.md", reviewEntry)
	write(t, filepath.Join(library, "agents", "templates", "writer.md"), "---\nname: writer\ndescription: Write.\n---\n")
	relink(".claude/agents/writer.md", "aliases/writer.md", "agents/templates/writer.md")
	// Codex's skills folder is the owner's, and its review entry leads to the library's lint.
	os.RemoveAll(a.path(".codex/skills"))
	a.must(os.MkdirAll(a.path("codex-skills"), 0o755))
	a.must(os.Symlink(filepath.Join(library, "skills", "lint"), a.path("codex-skills/review")))
	a.must(os.Symlink(a.path("codex-skills"), a.path(".codex/skills")))
	a.sync()

	targets := map[string]api.Target{}
	for _, machine := range a.Overview().Machines {
		for _, target := range machine.Targets {
			targets[target.Name] = target
		}
	}
	claude, codex := targets["Claude Code"], targets["Codex"]
	if claude.Instructions == nil || *claude.Instructions != "default.md" || !slices.Equal(claude.Skills, []string{"lint", "review"}) ||
		len(claude.Agents) > 0 || !slices.Equal(claude.Own, []string{"agents/reader.md", "agents/writer.md"}) {
		t.Errorf("Claude Code reads default.md, lint and review from the library and two subagents of its own, got %v %v %v own %v",
			claude.Instructions, claude.Skills, claude.Agents, claude.Own)
	}
	if !slices.Equal(codex.Skills, []string{"lint"}) || len(codex.Own) > 0 {
		t.Errorf("Codex reads the library's lint through its review entry, got %v own %v", codex.Skills, codex.Own)
	}
}
