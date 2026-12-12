package hangar

import (
	"os"
	"path/filepath"
	"slices"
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

// relink moves rel on m into a dotfiles folder and links it back, as a dotfiles tool does.
func relink(t *testing.T, m *machine, dotfiles, rel string) string {
	t.Helper()
	moved := filepath.Join(dotfiles, filepath.Base(rel))
	if err := os.MkdirAll(dotfiles, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(m.path(rel), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, m.path(rel)); err != nil {
		t.Fatal(err)
	}
	return moved
}

func TestKeptItemsMovedIntoADotfilesFolderAreListedOnlyAsKept(t *testing.T) {
	w := newWorld(t)
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Mine.\n", ".claude/skills/mine/SKILL.md": skill})
	kept := []string{"instructions/default.md", "skills/mine"}
	b.must(b.KeepLocal([]string{ChangeID(b.MachineID(), kept[0]), ChangeID(b.MachineID(), kept[1])}, nil))
	dotfiles := filepath.Join(w.root, "beta", "dotfiles")
	moved := map[string]string{}
	for _, rel := range []string{".claude/CLAUDE.md", ".claude/skills/mine"} {
		moved[rel] = relink(t, b, dotfiles, rel)
	}
	if report := b.sync(); len(report.LeftAlone) != 0 {
		t.Errorf("a kept item should be listed once, as kept, not also as left alone: %q", report.LeftAlone)
	}
	for _, machine := range b.Overview().Machines {
		if machine.Self && !slices.Equal(machine.Kept, kept) {
			t.Errorf("kept items changed: %q", machine.Kept)
		}
	}
	for rel, target := range moved {
		if got := place.LinkTarget(b.path(rel)); got != target {
			t.Errorf("%s isn't the owner's link anymore: it points to %q", rel, got)
		}
	}
}

func TestLinksToWhatAgentHangarSkipsAsAFileAreNotListed(t *testing.T) {
	w := newWorld(t)
	home, dotfiles := filepath.Join(w.root, "beta", "home"), filepath.Join(w.root, "beta", "dotfiles")
	write(t, filepath.Join(dotfiles, "blank.md"), "  \n")
	write(t, filepath.Join(dotfiles, "reviewer.md", "notes.txt"), "A folder, not a subagent.\n")
	for link, target := range map[string]string{".claude/CLAUDE.md": "blank.md", ".claude/agents/reviewer.md": "reviewer.md"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dotfiles, target), filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	if report := w.machine("beta", nil).sync(); len(report.LeftAlone) != 0 {
		t.Errorf("Agent Hangar skips blank instructions and a folder named like a subagent as real files too, so their links shouldn't be listed: %q", report.LeftAlone)
	}
}

func TestKeptInstructionsBehindALinkKeepTheirNameBesideAnotherToolsCopy(t *testing.T) {
	w := newWorld(t)
	b := w.machine("beta", map[string]string{".codex/AGENTS.md": "Mine.\n", ".claude/x": ""})
	b.must(b.KeepLocal([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	relink(t, b, filepath.Join(w.root, "beta", "dotfiles"), ".codex/AGENTS.md")
	write(t, b.path(".claude/CLAUDE.md"), "Mine.\n")
	for _, link := range b.sync().LeftAlone {
		if strings.HasPrefix(link, "~/.codex/AGENTS.md ") {
			t.Errorf("Codex's kept instructions are listed as left alone: %q", link)
		}
	}
}

func TestFolderAtFilePathDoesNotOfferADeletion(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "agents/rev.md"
	id := ChangeID(a.MachineID(), item)
	write(t, a.libraryPath(item), "Review once.\n")
	a.sync()
	a.must(a.Accept([]string{id}, nil))

	// An older client could offer a folder containing only clutter as an empty tree.
	b := w.machine("beta", map[string]string{".claude/" + item + "/.DS_Store": "local", ".claude/CLAUDE.md/notes.md": "notes"})
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("treated a folder as a replacement file: %+v", changes)
	}
	if b.read(".claude/"+item+"/.DS_Store") != "local" || b.read(".claude/CLAUDE.md/notes.md") != "notes" {
		t.Fatal("changed a folder in the tool")
	}
	if len(b.sync().Problems) != 2 {
		t.Fatal("both folders should be named on the machine")
	}
	write(t, a.libraryPath(item), "Review twice.\n")
	a.sync()
	if c := a.changes()[id]; c.ID == "" || slices.Contains(c.Reaches, b.MachineID()) {
		t.Fatalf("promised an edit to a blocked tool: %+v", c)
	}
	if a.rev("HEAD:"+item) == "" {
		t.Fatal("lost the library copy")
	}
}

func TestOlderFoundReportCannotRemoveAnAgent(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "agents/rev.md"
	write(t, a.libraryPath(item), "Read the diff.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.must(os.Remove(b.libraryPath(item)))
	b.sync()
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Version = 1
	old.Pending[0].Origin = "found"
	l := b.readLocal()
	b.must(b.report(survey{State: old, Snapshot: old.Snapshot}, &l))
	a.sync()
	id := ChangeID(b.MachineID(), item)
	head := a.head()
	if _, ok := a.changes()[id]; ok {
		t.Error("offered a deletion as a found file")
	}
	if err := a.Accept([]string{id}, nil); err == nil || head != a.head() {
		t.Fatalf("allowed an old found-file report to delete the shared file: %v", err)
	}
}
