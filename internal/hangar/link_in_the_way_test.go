package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/place"
)

func TestALinkInTheWayOfALibraryItemIsToldToTheOwnerNotToAgents(t *testing.T) {
	w := newWorld(t)
	w.library()
	home := filepath.Join(w.root, "beta", "home")
	dotfiles := filepath.Join(home, "dotfiles", "review")
	write(t, filepath.Join(dotfiles, "SKILL.md"), "Review the owner's way.\n")
	link := filepath.Join(home, ".claude", "skills", "review")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, link); err != nil {
		t.Fatal(err)
	}
	b := w.machine("beta", nil)
	report := b.sync()
	want := "~/.claude/skills/review links to " + dotfiles + ", so Agent Hangar didn't put the library's skills/review there. The tool reads the linked version until you remove that link."
	if !slices.Contains(report.Problems, want) {
		t.Errorf("the owner should still hear about the link: %q", report.Problems)
	}
	if !slices.Contains(report.OwnerOnly, want) {
		t.Errorf("agent sessions shouldn't repeat what only the owner can fix: %q", report.OwnerOnly)
	}
	if got := place.LinkTarget(b.path(".claude/skills/review")); got != dotfiles {
		t.Errorf("the owner's link should stay as it was, but it points to %q", got)
	}
}
