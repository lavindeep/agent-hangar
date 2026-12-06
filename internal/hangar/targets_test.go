package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/place"
)

func TestLinksToADotfilesFolderAreNamedAndLeftAlone(t *testing.T) {
	w := newWorld(t)
	home := filepath.Join(w.root, "stow", "home")
	dotfiles := filepath.Join(home, "dotfiles")
	write(t, filepath.Join(dotfiles, "instructions.md"), "Owner instructions.\n")
	write(t, filepath.Join(dotfiles, "review", "SKILL.md"), skill)
	write(t, filepath.Join(dotfiles, "reviewer.md"), "Owner subagent.\n")
	write(t, filepath.Join(dotfiles, "notes.md"), skill)
	if err := os.MkdirAll(filepath.Join(dotfiles, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dotfiles, "notes.md"), filepath.Join(dotfiles, "notes", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		".claude/CLAUDE.md":          "instructions.md",
		".claude/skills/review":      "review",
		".claude/skills/notes":       "notes",
		".claude/agents/reviewer.md": "reviewer.md",
	}
	for link, target := range links {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dotfiles, target), filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	m := w.machine("stow", nil)
	report := m.sync()
	if len(report.Problems) != 0 {
		t.Errorf("links the owner keeps on purpose aren't problems, so agent sessions shouldn't hear of them: %q", report.Problems)
	}
	for link, target := range links {
		if !slices.Contains(report.LeftAlone, "~/"+link+" links to "+filepath.Join(dotfiles, target)) {
			t.Errorf("%s was skipped without a word: %q", link, report.LeftAlone)
		}
		if got := place.LinkTarget(m.path(link)); got != filepath.Join(dotfiles, target) {
			t.Errorf("%s isn't the owner's link anymore: it points to %q", link, got)
		}
	}
}

func TestAKeptSkillMovedIntoADotfilesFolderIsListedOnlyAsKept(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/skills/mine/SKILL.md": skill})
	b.must(b.KeepLocal([]string{ChangeID(b.MachineID(), "skills/mine")}, nil))
	dotfiles := filepath.Join(w.root, "beta", "dotfiles", "mine")
	if err := os.MkdirAll(filepath.Dir(dotfiles), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(b.path(".claude/skills/mine"), dotfiles); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, b.path(".claude/skills/mine")); err != nil {
		t.Fatal(err)
	}
	if report := b.sync(); len(report.LeftAlone) != 0 {
		t.Errorf("a kept skill should be listed once, as kept, not also as left alone: %q", report.LeftAlone)
	}
	for _, machine := range b.Overview().Machines {
		if machine.Self && !slices.Contains(machine.Kept, "skills/mine") {
			t.Errorf("the skill isn't listed as kept anymore: %q", machine.Kept)
		}
	}
	if got := place.LinkTarget(b.path(".claude/skills/mine")); got != dotfiles {
		t.Errorf("the kept skill isn't the owner's link anymore: it points to %q", got)
	}
}
