package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestDiscardRequiresEveryPendingChild(t *testing.T) {
	a, b := newWorld(t).pair()
	const parent = defaultRules
	const child = parent + "/notes.md"
	a.must(os.Remove(a.libraryPath(parent)))
	a.edit(child, "Keep staged.\n")
	a.git("add", "-A", "--", parent)
	a.edit(child, "Keep working.\n")
	a.sync()
	b.sync()

	id := a.changeID(parent)
	for _, m := range []*machine{a, b} {
		testutil.ErrorContains(t, m.Discard([]string{id}, nil), child)
	}

	// An older sender could queue the parent alone.
	version, _, _ := strings.Cut(b.changes()[id].Version, ":")
	ref := requestsRef(a.MachineID())
	sent, err := b.pushRequests(ref, "", []request{{Action: "discard", Item: parent, Version: version}})
	testutil.Require(t, sent && err == nil, "couldn't queue parent discard: %v", err)
	if report := a.sync(); !strings.Contains(strings.Join(report.Problems, " "), child) {
		t.Fatalf("expected the queued discard to name the missing child: %+v", report)
	}
	testutil.Slice(t, a.readRequests(a.MachineID()), nil)
	testutil.Equal(t, a.git("show", ":"+child), "Keep staged.")
	data, err := os.ReadFile(a.libraryPath(child))
	a.must(err)
	testutil.Require(t, string(data) == "Keep working.\n", "unselected working copy = %q", data)

	// Once the child exists only in Git's index it has no row to select.
	a.must(os.Remove(a.libraryPath(child)))
	a.must(os.Remove(a.libraryPath(parent)))
	a.sync()
	testutil.ErrorContains(t, a.Discard([]string{id}, nil), "unstage "+child)
	testutil.Equal(t, a.git("show", ":"+child), "Keep staged.")
}

// Discarding an edit to a library skill leaves its installed packages where they are, so
// the backup holds only the skill's own files. An owner's ignore rule that exposes the
// packages to git clean doesn't remove them either.
func TestDiscardingASkillEditLeavesItsPackagesOutOfTheBackup(t *testing.T) {
	a := newWorld(t).library()
	skillDir := a.libraryPath(reviewDir)
	write(t, filepath.Join(skillDir, "node_modules", "pkg", "index.js"), "module.exports = 1\n")
	write(t, filepath.Join(skillDir, ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	write(t, filepath.Join(skillDir, "SKILL.md"), skill+"\nRead the tests too.\n")
	a.edit(".gitignore", "!node_modules/\n!.venv/\n")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(skillDir, "__pycache__")); err != nil {
		t.Skipf("this system can't create links: %v", err)
	}
	a.sync()
	a.discard(a.changeID(reviewDir))

	saved := a.backupFiles()
	for path := range saved {
		if strings.Contains(path, "node_modules") || strings.Contains(path, ".venv") || strings.Contains(path, "__pycache__") {
			t.Fatalf("the backup holds the skill's packages: %s", path)
		}
	}
	if saved["discarded-edits/skills/review/SKILL.md"] != skill+"\nRead the tests too.\n" {
		t.Fatalf("the backup should hold the discarded edit, got %v", saved)
	}
	testutil.Equal(t, a.read(".claude/skills/review/node_modules/pkg/index.js"), "module.exports = 1\n")
	testutil.Equal(t, a.read(".claude/skills/review/.venv/pyvenv.cfg"), "home = /usr/bin\n")
	if _, err := os.Lstat(filepath.Join(skillDir, "__pycache__")); err != nil {
		t.Fatalf("a link named like clutter should still be there: %v", err)
	}
}

// Where the library has a file and the owner made a folder, putting the file back removes
// the folder, so its packages are saved with it.
func TestDiscardingAFolderOverALibraryFileSavesItsPackages(t *testing.T) {
	a := newWorld(t).library()
	skillDir := a.libraryPath(reviewDir)
	write(t, filepath.Join(skillDir, "notes.md"), "notes\n")
	a.syncAndAccept(reviewDir)
	testutil.NoError(t, os.Remove(filepath.Join(skillDir, "notes.md")))
	write(t, filepath.Join(skillDir, "notes.md", "draft.md"), "draft\n")
	write(t, filepath.Join(skillDir, "notes.md", "node_modules", "pkg", "index.js"), "module.exports = 1\n")
	a.sync()
	a.discard(a.changeID(reviewDir))

	testutil.Equal(t, a.backupOf("discarded-edits/skills/review/notes.md/node_modules/pkg/index.js"), "module.exports = 1\n")
	testutil.Equal(t, a.read(".claude/skills/review/notes.md"), "notes\n")
}
