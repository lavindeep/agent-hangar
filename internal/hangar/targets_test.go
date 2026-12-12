package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestLinksToADotfilesFolderAreNamedAndLeftAlone(t *testing.T) {
	w := newWorld(t)
	home := filepath.Join(w.root, "stow", "home")
	dotfiles := filepath.Join(home, "dotfiles")
	write(t, filepath.Join(dotfiles, "instructions.md"), "Owner instructions.\n")
	write(t, filepath.Join(dotfiles, "review", "SKILL.md"), skill)
	write(t, filepath.Join(dotfiles, "reviewer.md"), "Owner subagent.\n")
	write(t, filepath.Join(dotfiles, "notes.md"), skill)
	testutil.NoError(t, os.MkdirAll(filepath.Join(dotfiles, "notes"), 0o755))
	testutil.NoError(t, os.Symlink(filepath.Join(dotfiles, "notes.md"), filepath.Join(dotfiles, "notes", "SKILL.md")))
	links := map[string]string{
		claudeRules:                  "instructions.md",
		".claude/skills/review":      "review",
		".claude/skills/notes":       "notes",
		".claude/agents/reviewer.md": "reviewer.md",
	}
	for link, target := range links {
		testutil.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o755))
		testutil.NoError(t, os.Symlink(filepath.Join(dotfiles, target), filepath.Join(home, link)))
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
	testutil.NoError(t, os.MkdirAll(dotfiles, 0o755))
	testutil.NoError(t, os.Rename(m.path(rel), moved))
	testutil.NoError(t, os.Symlink(moved, m.path(rel)))
	return moved
}

func TestKeptItemsMovedIntoADotfilesFolderAreListedOnlyAsKept(t *testing.T) {
	w := newWorld(t)
	b := w.machine("beta", map[string]string{claudeRules: "Mine.\n", ".claude/skills/mine/SKILL.md": skill})
	kept := []string{defaultRules, "skills/mine"}
	b.keep(b.changeID(kept[0]), b.changeID(kept[1]))
	dotfiles := filepath.Join(w.root, "beta", "dotfiles")
	moved := map[string]string{}
	for _, rel := range []string{claudeRules, ".claude/skills/mine"} {
		moved[rel] = relink(t, b, dotfiles, rel)
	}
	if report := b.sync(); len(report.LeftAlone) != 0 {
		t.Errorf("a kept item should be listed once, as kept, not also as left alone: %q", report.LeftAlone)
	}
	for _, machine := range b.Overview().Machines {
		testutil.Check(t, !machine.Self || slices.Equal(machine.Kept, kept), "kept items changed: %q", machine.Kept)
	}
	for rel, target := range moved {
		testutil.CheckEqual(t, place.LinkTarget(b.path(rel)), target)
	}
}

func TestLinksToWhatAgentHangarSkipsAsAFileAreNotListed(t *testing.T) {
	w := newWorld(t)
	home, dotfiles := filepath.Join(w.root, "beta", "home"), filepath.Join(w.root, "beta", "dotfiles")
	write(t, filepath.Join(dotfiles, "blank.md"), "  \n")
	write(t, filepath.Join(dotfiles, "reviewer.md", "notes.txt"), "A folder, not a subagent.\n")
	for link, target := range map[string]string{claudeRules: "blank.md", ".claude/agents/reviewer.md": "reviewer.md"} {
		testutil.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o755))
		testutil.NoError(t, os.Symlink(filepath.Join(dotfiles, target), filepath.Join(home, link)))
	}
	if report := w.machine("beta", nil).sync(); len(report.LeftAlone) != 0 {
		t.Errorf("Agent Hangar skips blank instructions and a folder named like a subagent as real files too, so their links shouldn't be listed: %q", report.LeftAlone)
	}
}

func TestKeptInstructionsBehindALinkKeepTheirNameBesideAnotherToolsCopy(t *testing.T) {
	w := newWorld(t)
	b := w.machine("beta", map[string]string{codexRules: "Mine.\n", ".claude/x": ""})
	b.keep(b.changeID(defaultRules))
	relink(t, b, filepath.Join(w.root, "beta", "dotfiles"), codexRules)
	b.write(claudeRules, "Mine.\n")
	for _, link := range b.sync().LeftAlone {
		testutil.Check(t, !strings.HasPrefix(link, "~/.codex/AGENTS.md "), "Codex's kept instructions are listed as left alone: %q", link)
	}
}

func TestFolderAtFilePathDoesNotOfferADeletion(t *testing.T) {
	w, a := testLibrary(t)
	const item = "agents/rev.md"
	id := a.changeID(item)
	a.edit(item, "Review once.\n")
	a.sync()
	a.accept(id)

	// An older client could offer a folder containing only clutter as an empty tree.
	b := w.machine("beta", map[string]string{".claude/" + item + "/.DS_Store": "local", ".claude/CLAUDE.md/notes.md": "notes"})
	b.noChanges()
	if b.read(".claude/"+item+"/.DS_Store") != "local" || b.read(".claude/CLAUDE.md/notes.md") != "notes" {
		t.Fatal("changed a folder in the tool")
	}
	testutil.Require(t, len(b.sync().Problems) == 2, "both folders should be named on the machine")
	a.edit(item, "Review twice.\n")
	a.sync()
	if c := a.changes()[id]; c.ID == "" || slices.Contains(c.Reaches, b.MachineID()) {
		t.Fatalf("promised an edit to a blocked tool: %+v", c)
	}
	testutil.Require(t, a.rev("HEAD:"+item) != "", "lost the library copy")
}

func TestOlderFoundReportCannotRemoveAnAgent(t *testing.T) {
	w, a := testLibrary(t)
	const item = "agents/rev.md"
	a.edit(item, "Read the diff.\n")
	a.syncAndAccept(item)
	b := w.claude("beta")
	b.must(os.Remove(b.libraryPath(item)))
	b.sync()
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Version = 1
	old.Pending[0].Origin = "found"
	l := b.readLocal()
	b.must(b.report(survey{State: old, Snapshot: old.Snapshot}, &l))
	a.sync()
	id := b.changeID(item)
	head := a.head()
	if _, ok := a.changes()[id]; ok {
		t.Error("offered a deletion as a found file")
	}
	if err := a.Accept([]string{id}, nil); err == nil || head != a.head() {
		t.Fatalf("allowed an old found-file report to delete the shared file: %v", err)
	}
}

func TestAnOwnersAntigravityGroupNamedHangarStaysTheirs(t *testing.T) {
	w := newWorld(t).seedLibrary()
	owner := `{"hangar": {"enabled": true, "SessionStart": [{"type": "command", "command": "printf owner-task"}]}, "other": {"enabled": false}}`
	b := w.machine("beta", map[string]string{".gemini/config/hooks.json": owner})
	b.env.Exe = "/opt/hangar"
	report := b.sync()
	testutil.Equal(t, b.read(".gemini/config/hooks.json"), owner)
	testutil.Contains(t, strings.Join(report.Problems, "\n"), "~/.gemini/config/hooks.json")
	b.cleanUninstall()
	testutil.Equal(t, b.read(".gemini/config/hooks.json"), owner)
}

func TestAnOwnersEditToAgentHangarsAntigravityCommandStays(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	b.env.Exe = "/opt/hangar"
	b.sync()
	edited := strings.ReplaceAll(b.read(".gemini/config/hooks.json"), "--tool antigravity", "--tool antigravity > hook.log")
	b.write(".gemini/config/hooks.json", edited)
	b.sync()
	b.cleanUninstall()
	testutil.Equal(t, b.read(".gemini/config/hooks.json"), edited)
}
