package hangar

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAnEditInTheWayOfANewFolderStaysAndIsNamed(t *testing.T) {
	w, a := testLibrary(t)
	a.write(".claude/skills/review/notes", "Original.\n")
	a.syncAndAccept(reviewDir)
	b := w.claude("beta")
	b.write(".claude/skills/review/notes", "Beta's draft.\n")

	// Alpha turns the file into a folder, and the owner accepts that first.
	a.must(os.Remove(a.path(".claude/skills/review/notes")))
	a.write(".claude/skills/review/notes/overview", "A folder now.\n")
	a.syncAndAccept(reviewDir)

	report := b.sync()
	testutil.Equal(t, b.read(".claude/skills/review/notes"), "Beta's draft.\n")
	if !strings.Contains(strings.Join(report.Problems, " "), "skills/review/notes") {
		t.Fatalf("beta should name the file in the way, got %v", report.Problems)
	}
}

func TestAnEditToASkillDeletedElsewhereKeepsTheWholeSkill(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.write(".claude/skills/review/notes.md", "Made offline.\n")

	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.syncAndAccept(reviewDir)

	b.sync()
	id := b.changeID(reviewDir)
	b.acceptListed(id)
	testutil.Contains(t, w.git("ls-tree", "-r", "--name-only", "main", "--", reviewDir), "SKILL.md")
}

// Alpha accepts beta's deletion while beta is offline.
func followedDeletion(t *testing.T) (*machine, *machine) {
	t.Helper()
	w, a := testLibrary(t)
	a.write(".claude/skills/review/notes/guide", "Guide.\n")
	a.syncAndAccept(reviewDir)
	b := w.claude("beta")
	b.must(os.RemoveAll(b.path(".claude/skills/review/notes")))
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))
	return a, b
}

func TestAFollowedEditDoesNotOverwriteAnotherEdit(t *testing.T) {
	a, b := followedDeletion(t)
	a.write(".claude/skills/review/notes/guide", "Guide again.\n")
	a.syncAndAccept(reviewDir)

	b.edit("skills/review/notes", "Beta's notes.\n")
	b.sync()
	testutil.Equal(t, b.read(".claude/skills/review/notes"), "Beta's notes.\n")
}

func TestAFollowedDeletionLeavesANewFileInItsPlace(t *testing.T) {
	_, b := followedDeletion(t)

	b.edit("skills/review/notes", "Beta's notes.\n")
	b.cleanSync()
	testutil.Equal(t, b.read(".claude/skills/review/notes"), "Beta's notes.\n")
}

func TestAFollowedEditInADeletedSkillStaysWithTheSkill(t *testing.T) {
	a, b := newWorld(t).pair()
	b.write(claudeEntry, skill+"From beta.\n")
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))
	b.write(".claude/skills/review/notes.md", "Made offline.\n")
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.syncAndAccept(reviewDir)

	b.sync()
	if _, err := os.Stat(b.libraryPath(reviewEntry)); err != nil {
		t.Fatalf("beta's edited skill lost its SKILL.md: %v", err)
	}
}

func TestAFollowedFileThatBecameAFolderArrives(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.write(".claude/skills/review/notes", "From beta.\n")
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))
	a.must(os.Remove(a.path(".claude/skills/review/notes")))
	a.write(".claude/skills/review/notes/overview", "A folder now.\n")
	a.syncAndAccept(reviewDir)

	b.cleanSync()
	testutil.Equal(t, b.read(".claude/skills/review/notes/overview"), "A folder now.\n")
}

func TestAutoModeDoesNotTakeAnEditMadeBeforeTheLibraryMoved(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.env.Quiet = time.Minute
	b.write(claudeRules, "Be brief.\nFrom beta, offline.\n")
	old := b.env.Now().Add(-time.Hour)
	b.must(os.Chtimes(b.path(claudeRules), old, old))

	a.write(claudeRules, "Be brief.\nFrom alpha.\n")
	a.syncAndAccept(defaultRules)

	// Switching the mode moves beta's clone forward before beta ever synced its edit.
	b.must(b.SetMode("auto"))
	testutil.Contains(t, w.git("show", "main:instructions/default.md"), "From alpha.")
}

// A skill added here was never taken from this machine, so an unrelated acceptance that
// happens to hold one of its files doesn't make that file follow the library.
func TestASkillAddedHereKeepsAFileTheLibraryHasFromElsewhere(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":  []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/helper.py": []byte("print('shared')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":  []byte("---\nname: pdf\ndescription: From beta.\n---\n"),
		"pdf/helper.py": []byte("print('shared')\n"),
	}))
	b.write(claudeRules, "Beta's instructions.\n")
	b.sync()
	a.accept(a.changeID("skills/pdf"))
	a.accept(b.changeID(defaultRules))
	a.edit("skills/pdf/helper.py", "print('alpha')\n")
	a.syncAndAccept("skills/pdf")

	b.sync()
	got, err := os.ReadFile(b.libraryPath("skills/pdf/helper.py"))
	testutil.Require(t, err == nil && string(got) == "print('shared')\n", "beta's own pdf skill took alpha's helper: %q %v", got, err)
}

func TestADeletedSkillDoesNotPickUpNewFilesWhileOffline(t *testing.T) {
	a, b := newWorld(t).pair()
	b.must(os.RemoveAll(b.libraryPath(reviewDir)))

	a.write(".claude/skills/review/notes.md", "New notes.\n")
	a.syncAndAccept(reviewDir)

	b.sync()
	id := b.changeID(reviewDir)
	change := b.changes()[id]
	testutil.Require(t, change.Stale && strings.HasPrefix(change.Version, "deleted:"), "the whole deletion should wait for review: %+v", change)
	b.discard(id)
	if b.read(".claude/skills/review/notes.md") != "New notes.\n" || b.read(claudeEntry) != skill {
		t.Fatal("discard should restore the whole current skill")
	}
}
