package hangar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestResumedMoveUsesTheVersionTheOwnerEdited(t *testing.T) {
	for _, tc := range []struct {
		name  string
		draft string
		stale bool
	}{
		{"before checkout", skill + "Beta's draft.\n", true},
		{"restored original after checkout", skill, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := newWorld(t).pair()
			acceptEdit(a, skill+"Alpha's update.\n")
			if tc.stale {
				stopMove(t, b)
			} else {
				stopAt(t, b, "refs/heads/main")
			}
			const file = claudeEntry
			b.write(file, tc.draft)
			b.sync()
			testutil.Equal(t, b.read(file), tc.draft)
			change, ok := b.changes()[b.changeID(reviewDir)]
			testutil.Require(t, ok && change.Stale == tc.stale, "want beta's edit to wait with stale=%t, got %+v", tc.stale, change)
		})
	}
}

func TestResumedDeletionKeepsASkillEditedDuringTheStop(t *testing.T) {
	a, b := newWorld(t).pair()
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.syncAndAccept(reviewDir)
	stopMove(t, b)
	b.write(".claude/skills/review/notes.md", "Beta's notes.\n")
	b.sync()
	testutil.File(t, b.libraryPath(reviewDir+"/notes.md"), "Beta's notes.\n")
	testutil.File(t, b.libraryPath(reviewEntry), skill)
}

func TestResumedMoveReplacesAnEmptyFolderAfterItsLastFileMoved(t *testing.T) {
	w, a := testLibrary(t)
	const notes = "skills/review/notes"
	a.edit(notes+"/guide", "Guide.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	a.must(os.RemoveAll(a.libraryPath(notes)))
	a.edit(notes, "One file.\n")
	acceptEdit(a, skill)
	stopMove(t, b)

	// Stop after the first rename, before finishMove removes the empty folder.
	b.must(os.Rename(b.libraryPath(notes+"/guide"), filepath.Join(b.stagePath(), "0")))
	b.sync()
	testutil.Equal(t, b.read(".claude/"+notes), "One file.\n")
}

func TestResumedDeletionRestoresThePartAlreadyMoved(t *testing.T) {
	for _, tc := range []struct {
		name, body, notes string
	}{
		{"edit remaining file", skill, "Beta's notes.\n"},
		{"recreate moved file", skill + "Beta's draft.\n", "Guide.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, a := testLibrary(t)
			const item = reviewDir
			a.edit(item+"/notes", "Guide.\n")
			acceptEdit(a, skill)
			b := w.claude("beta")
			a.must(os.RemoveAll(a.libraryPath(item)))
			a.syncAndAccept(item)
			stopMove(t, b)
			b.must(os.Rename(b.libraryPath(item+"/SKILL.md"), filepath.Join(b.stagePath(), "0")))
			if tc.body != skill {
				b.edit(item+"/SKILL.md", tc.body)
			} else {
				b.edit(item+"/notes", tc.notes)
			}
			stopAt(t, b, "refs/heads/main")
			b.sync()
			if got, err := os.ReadFile(b.libraryPath(item + "/SKILL.md")); err != nil || string(got) != tc.body {
				t.Fatalf("beta lost the start of the skill: %q, %v", got, err)
			}
			if got, err := os.ReadFile(b.libraryPath(item + "/notes")); err != nil || string(got) != tc.notes {
				t.Fatalf("beta lost its edit: %q, %v", got, err)
			}
			if change := b.changes()[b.changeID(item)]; !change.Stale {
				t.Fatalf("the edited skill should wait as stale, got %+v", change)
			}
		})
	}
}

func TestResumedMoveKeepsTheOldVersionStagedAfterCheckout(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Alpha's update.\n")
	const file = reviewEntry
	old := b.rev("HEAD:" + file)
	stopAt(t, b, "refs/heads/main")
	b.edit(file, skill)
	b.git("add", file)
	b.edit(file, skill+"Beta's draft.\n")
	b.sync()
	if b.rev(":"+file) != old || b.read(".claude/"+file) != skill+"Beta's draft.\n" {
		t.Fatal("beta should keep both the staged original and the working draft")
	}
}
