package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// On a disk that ignores case, a machine's own Review folder is the library's review
// skill, so it is offered once, and keeping it ends the offer.
func TestAFolderNamedLikeALibrarySkillInAnotherCaseIsOfferedOnce(t *testing.T) {
	foldsCase(t)
	w := newWorld(t).seedLibrary()
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{".claude/skills/Review/SKILL.md": mine})
	id := b.changeID(reviewDir)
	if changes := b.changes(); len(changes) != 1 || changes[id].Origin != "found" {
		t.Fatalf("beta's Review folder should be offered once, as its version of skills/review: %+v", changes)
	}
	b.keep(id)
	b.sync()
	b.noChanges()
}

// On a disk that ignores case, the library's Notes and a machine's waiting notes are one
// folder. The waiting notes keeps its files until a person decides on it.

const (
	notesA = "---\nname: Notes\ndescription: alpha notes\n---\n\nAlpha text.\n"
	notesB = "---\nname: notes\ndescription: beta notes\n---\n\nBeta private steps.\n"
)

func diskFoldsCase(t *testing.T) bool {
	t.Helper()
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	_, err := os.Stat(filepath.Join(probe, "a"))
	if os.IsNotExist(err) {
		return false
	}
	testutil.NoError(t, err)
	return true
}

func foldsCase(t *testing.T) {
	t.Helper()
	if !diskFoldsCase(t) {
		t.Skip("this disk tells names apart by case")
	}
}

func distinguishesCase(t *testing.T) {
	t.Helper()
	if diskFoldsCase(t) {
		t.Skip("this disk ignores case")
	}
}

func caseTwins(t *testing.T) (a, b *machine) {
	w := newWorld(t)
	a = w.library()
	b = w.claudeAndCodex("beta")
	write(t, filepath.Join(b.Folder(), "skills", "notes", "SKILL.md"), notesB)
	b.sync()
	write(t, filepath.Join(a.Folder(), "skills", "Notes", "SKILL.md"), notesA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/Notes")}, nil))
	return a, b
}

// blocked checks that beta kept its waiting file, still offers its item, and says why it is
// behind.
func (m *machine) blocked(report Report, item, file, want string) {
	m.t.Helper()
	if got, _ := os.ReadFile(filepath.Join(m.Folder(), filepath.FromSlash(file))); string(got) != want {
		m.t.Fatalf("beta's waiting %s was written over: %q", file, got)
	}
	if change, waiting := m.changes()[ChangeID(m.MachineID(), item)]; !waiting || change.Origin != "edit" {
		m.t.Fatalf("beta's %s should still wait, got %+v", item, m.changes())
	}
	says := func(problems []string) bool {
		return slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "differs only by case") })
	}
	var shown []string
	for _, machine := range m.Overview().Machines {
		if machine.Self {
			shown = machine.Problems
		}
	}
	if !says(report.Problems) || !says(shown) {
		m.t.Fatalf("sync and the dashboard should say why beta is behind, got %v and %v", report.Problems, shown)
	}
}

func (m *machine) blockedNotes(report Report) {
	m.t.Helper()
	m.blocked(report, "skills/notes", "skills/notes/SKILL.md", notesB)
	folder := filepath.Join(m.Folder(), "skills", "notes")
	if !slices.ContainsFunc(report.Problems, func(p string) bool { return strings.Contains(p, "rename "+m.placer.Show(folder)+".") }) {
		m.t.Fatalf("beta should be told to rename its notes folder, got %v", report.Problems)
	}
	m.mustNotRead("Beta private", ".claude/skills/Notes/SKILL.md", ".codex/skills/Notes/SKILL.md")
}

func TestAWaitingSkillIsNotWrittenOverByOneInAnotherCase(t *testing.T) {
	foldsCase(t)
	for _, by := range []string{"beta", "alpha"} {
		t.Run("discarded on "+by, func(t *testing.T) {
			a, b := caseTwins(t)
			b.blockedNotes(b.sync())
			b.blockedNotes(b.sync())
			id := b.changeID("skills/notes")
			if by == "beta" {
				b.discard(id)
			} else {
				a.discard(id)
				b.sync()
			}
			testutil.Require(t, b.backupHolds("Beta private steps."), "discarding beta's notes should save it to backup.zip")
			b.cleanSync()
			testutil.Equal(t, b.read(".claude/skills/Notes/SKILL.md"), notesA)
		})
	}
}

func TestARenamedWaitingSkillLetsTheOneInAnotherCaseIn(t *testing.T) {
	foldsCase(t)
	_, b := caseTwins(t)
	b.blockedNotes(b.sync())
	skills := b.libraryPath("skills")
	b.must(os.Rename(filepath.Join(skills, "notes"), filepath.Join(skills, "my-notes")))
	b.cleanSync()
	testutil.Equal(t, b.read(".claude/skills/Notes/SKILL.md"), notesA)
	if got, _ := os.ReadFile(filepath.Join(skills, "my-notes", "SKILL.md")); string(got) != notesB {
		t.Fatalf("beta's renamed notes should keep its text, got %q", got)
	}
	b.expectPending(b.changeID("skills/my-notes"), true)
}

// A file inside a skill whose name differs only by case from one beta changed: a new file
// beside beta's, or the library renaming SKILL.md by case.
func TestAWaitingFileIsNotWrittenOverByOneInAnotherCase(t *testing.T) {
	foldsCase(t)
	for _, how := range []string{"added", "renamed"} {
		t.Run(how, func(t *testing.T) {
			w, a := testLibrary(t)
			b := w.claudeAndCodex("beta")
			file, want := "skills/review/notes.md", "Beta private steps.\n"
			if how == "renamed" {
				file, want = reviewEntry, skill+"Beta private steps.\n"
			}
			write(t, filepath.Join(b.Folder(), filepath.FromSlash(file)), want)
			b.sync()
			if how == "added" {
				a.edit("skills/review/Notes.md", "Alpha text.\n")
				a.syncAndAccept(reviewDir)
			} else {
				clone := t.TempDir()
				run(t, clone, "git", "clone", "--quiet", w.remote, ".")
				run(t, clone, "git", "mv", reviewEntry, "skills/review/skill.md")
				run(t, clone, "git", "-c", "user.name=Gamma", "-c", "user.email=gamma@example.net", "commit", "--quiet", "-m", "Rename by case")
				run(t, clone, "git", "push", "--quiet", "origin", "main")
			}
			b.blocked(b.sync(), reviewDir, file, want)
			id := b.changeID(reviewDir)
			b.discard(id)
			testutil.Require(t, b.backupHolds("Beta private steps."), "discarding beta's edit should save it to backup.zip")
			b.cleanSync()
		})
	}
}

// On a disk that ignores case, a skill link renamed only by case is still the library's
// link, so a sync keeps it.
func TestASkillLinkRenamedByCaseSurvivesASync(t *testing.T) {
	foldsCase(t)
	w := newWorld(t).seedLibrary()
	b := w.claude("beta")
	testutil.NoError(t, os.Rename(b.path(".claude/skills/review"), b.path(".claude/skills/Review")))
	b.sync()
	testutil.Require(t, b.isLink(".claude/skills/review"), "the sync removed beta's review link after it was renamed to Review")
}

func TestAddTargetRefusesAToolFolderUnderAnotherCase(t *testing.T) {
	a := newWorld(t).library()
	other := filepath.Join(a.home, ".CLAUDE")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this file system tells names apart by case")
	}
	if _, err := a.AddTarget("claude", other, "Same folder"); err == nil || !strings.Contains(err.Error(), `is already the target "Claude Code"`) {
		t.Fatalf("~/.CLAUDE is ~/.claude on this file system, so adding it should be refused as a duplicate, got %v", err)
	}
}
