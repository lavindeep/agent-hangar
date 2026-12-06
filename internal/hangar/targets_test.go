package hangar

import (
	"os"
	"path/filepath"
	"strings"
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
	links := map[string]string{
		".claude/CLAUDE.md":          "instructions.md",
		".claude/skills/review":      "review",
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
	for link, target := range links {
		named := false
		for _, problem := range report.Problems {
			named = named || strings.HasPrefix(problem, "~/"+link+" links to "+filepath.Join(dotfiles, target))
		}
		if !named {
			t.Errorf("%s was skipped without a word: %q", link, report.Problems)
		}
		if got := place.LinkTarget(m.path(link)); got != filepath.Join(dotfiles, target) {
			t.Errorf("%s isn't the owner's link anymore: it points to %q", link, got)
		}
	}
}
