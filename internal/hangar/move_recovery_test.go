package hangar

import (
	"os"
	"path/filepath"
	"testing"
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
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			acceptEdit(a, skill+"Alpha's update.\n")
			if tc.stale {
				stopMove(t, b)
			} else {
				stopAt(t, b, "refs/heads/main")
			}
			const file = ".claude/skills/review/SKILL.md"
			write(t, b.path(file), tc.draft)
			b.sync()
			if got := b.read(file); got != tc.draft {
				t.Fatalf("resume replaced beta's edit with %q", got)
			}
			change, ok := b.changes()[ChangeID(b.MachineID(), "skills/review")]
			if !ok || change.Stale != tc.stale {
				t.Fatalf("want beta's edit to wait with stale=%t, got %+v", tc.stale, change)
			}
		})
	}
}

func TestResumedDeletionKeepsASkillEditedDuringTheStop(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const item = "skills/review"
	a.must(os.RemoveAll(a.libraryPath(item)))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	stopMove(t, b)
	write(t, b.path(".claude/skills/review/notes.md"), "Beta's notes.\n")
	b.sync()
	if got, err := os.ReadFile(b.libraryPath(item + "/notes.md")); err != nil || string(got) != "Beta's notes.\n" {
		t.Fatalf("beta lost its notes: %q, %v", got, err)
	}
	if got, err := os.ReadFile(b.libraryPath(item + "/SKILL.md")); err != nil || string(got) != skill {
		t.Fatalf("beta's notes should wait with the whole skill: %q, %v", got, err)
	}
}

func TestResumedMoveReplacesAnEmptyFolderAfterItsLastFileMoved(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const notes = "skills/review/notes"
	write(t, a.libraryPath(notes+"/guide"), "Guide.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	a.must(os.RemoveAll(a.libraryPath(notes)))
	write(t, a.libraryPath(notes), "One file.\n")
	acceptEdit(a, skill)
	stopMove(t, b)

	// Stop after the first rename, before finishMove removes the empty folder.
	b.must(os.Rename(b.libraryPath(notes+"/guide"), filepath.Join(b.stagePath(), "0")))
	b.sync()
	if got := b.read(".claude/" + notes); got != "One file.\n" {
		t.Fatalf("beta should get the file, got %q", got)
	}
}

func TestResumedDeletionRestoresThePartAlreadyMoved(t *testing.T) {
	for _, tc := range []struct {
		name, body, notes string
	}{
		{"edit remaining file", skill, "Beta's notes.\n"},
		{"recreate moved file", skill + "Beta's draft.\n", "Guide.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			const item = "skills/review"
			write(t, a.libraryPath(item+"/notes"), "Guide.\n")
			acceptEdit(a, skill)
			b := w.machine("beta", map[string]string{".claude/x": ""})
			a.must(os.RemoveAll(a.libraryPath(item)))
			a.sync()
			a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
			stopMove(t, b)
			b.must(os.Rename(b.libraryPath(item+"/SKILL.md"), filepath.Join(b.stagePath(), "0")))
			if tc.body != skill {
				write(t, b.libraryPath(item+"/SKILL.md"), tc.body)
			} else {
				write(t, b.libraryPath(item+"/notes"), tc.notes)
			}
			stopAt(t, b, "refs/heads/main")
			b.sync()
			if got, err := os.ReadFile(b.libraryPath(item + "/SKILL.md")); err != nil || string(got) != tc.body {
				t.Fatalf("beta lost the start of the skill: %q, %v", got, err)
			}
			if got, err := os.ReadFile(b.libraryPath(item + "/notes")); err != nil || string(got) != tc.notes {
				t.Fatalf("beta lost its edit: %q, %v", got, err)
			}
			if change := b.changes()[ChangeID(b.MachineID(), item)]; !change.Stale {
				t.Fatalf("the edited skill should wait as stale, got %+v", change)
			}
		})
	}
}

func TestResumedMoveKeepsTheOldVersionStagedAfterCheckout(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Alpha's update.\n")
	const file = "skills/review/SKILL.md"
	old := b.rev("HEAD:" + file)
	stopAt(t, b, "refs/heads/main")
	write(t, b.libraryPath(file), skill)
	run(t, b.Folder(), "git", "add", file)
	write(t, b.libraryPath(file), skill+"Beta's draft.\n")
	b.sync()
	if b.rev(":"+file) != old || b.read(".claude/"+file) != skill+"Beta's draft.\n" {
		t.Fatal("beta should keep both the staged original and the working draft")
	}
}
