package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAnEditInTheWayOfANewFolderStaysAndIsNamed(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/review/notes"), "Original.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/skills/review/notes"), "Beta's draft.\n")

	// Alpha turns the file into a folder, and the owner accepts that first.
	a.must(os.Remove(a.path(".claude/skills/review/notes")))
	write(t, a.path(".claude/skills/review/notes/overview"), "A folder now.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	report := b.sync()
	if got := b.read(".claude/skills/review/notes"); got != "Beta's draft.\n" {
		t.Fatalf("beta's unaccepted edit was replaced: %q", got)
	}
	if !strings.Contains(strings.Join(report.Problems, " "), "skills/review/notes") {
		t.Fatalf("beta should name the file in the way, got %v", report.Problems)
	}
}

func TestAnEditToASkillDeletedElsewhereKeepsTheWholeSkill(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/skills/review/notes.md"), "Made offline.\n")

	a.must(os.RemoveAll(filepath.Join(a.Folder(), "skills", "review")))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	b.sync()
	id := ChangeID(b.MachineID(), "skills/review")
	b.must(b.Accept([]string{id}, map[string]string{id: b.changes()[id].Version}))
	if out := run(t, w.remote, "git", "ls-tree", "-r", "--name-only", "main", "--", "skills/review"); !strings.Contains(out, "SKILL.md") {
		t.Fatalf("accepting beta's edit should bring back a whole skill, got %q", out)
	}
}

// The next three start from an edit the library took from beta while beta was off. Beta
// follows the library for that edit, and the checks above still hold for the rest.
func TestAFollowedEditDoesNotOverwriteAnotherEdit(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/review/notes/guide"), "Guide.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.must(os.RemoveAll(b.path(".claude/skills/review/notes")))
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	write(t, a.path(".claude/skills/review/notes/guide"), "Guide again.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	write(t, filepath.Join(b.Folder(), "skills", "review", "notes"), "Beta's notes.\n")
	b.sync()
	if got := b.read(".claude/skills/review/notes"); got != "Beta's notes.\n" {
		t.Fatalf("beta's edit was replaced: %q", got)
	}
}

func TestAFollowedDeletionLeavesANewFileInItsPlace(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/review/notes/guide"), "Guide.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.must(os.RemoveAll(b.path(".claude/skills/review/notes")))
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))

	write(t, filepath.Join(b.Folder(), "skills", "review", "notes"), "Beta's notes.\n")
	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("beta couldn't follow the library: %v", report.Problems)
	}
	if got := b.read(".claude/skills/review/notes"); got != "Beta's notes.\n" {
		t.Fatalf("beta's edit was removed: %q", got)
	}
}

func TestAFollowedEditInADeletedSkillStaysWithTheSkill(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"From beta.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	write(t, b.path(".claude/skills/review/notes.md"), "Made offline.\n")
	a.must(os.RemoveAll(filepath.Join(a.Folder(), "skills", "review")))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	b.sync()
	if _, err := os.Stat(filepath.Join(b.Folder(), "skills", "review", "SKILL.md")); err != nil {
		t.Fatalf("beta's edited skill lost its SKILL.md: %v", err)
	}
}

func TestAFollowedFileThatBecameAFolderArrives(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/skills/review/notes"), "From beta.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	a.must(os.Remove(a.path(".claude/skills/review/notes")))
	write(t, a.path(".claude/skills/review/notes/overview"), "A folder now.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("beta couldn't follow the library: %v", report.Problems)
	}
	if got := b.read(".claude/skills/review/notes/overview"); got != "A folder now.\n" {
		t.Fatalf("beta didn't get the folder: %q", got)
	}
}

func TestAutoModeDoesNotTakeAnEditMadeBeforeTheLibraryMoved(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.env.Quiet = time.Minute
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nFrom beta, offline.\n")
	old := b.env.Now().Add(-time.Hour)
	b.must(os.Chtimes(b.path(".claude/CLAUDE.md"), old, old))

	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nFrom alpha.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))

	// Switching the mode moves beta's clone forward before beta ever synced its edit.
	b.must(b.SetMode("auto"))
	if got := run(t, w.remote, "git", "show", "main:instructions/default.md"); !strings.Contains(got, "From alpha.") {
		t.Fatalf("auto mode replaced the newer accepted version with beta's older edit: %q", got)
	}
}

// A skill added here was never taken from this machine, so an unrelated acceptance that
// happens to hold one of its files doesn't make that file follow the library.
func TestASkillAddedHereKeepsAFileTheLibraryHasFromElsewhere(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":  []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/helper.py": []byte("print('shared')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":  []byte("---\nname: pdf\ndescription: From beta.\n---\n"),
		"pdf/helper.py": []byte("print('shared')\n"),
	}))
	write(t, b.path(".claude/CLAUDE.md"), "Beta's instructions.\n")
	b.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	write(t, filepath.Join(a.Folder(), "skills", "pdf", "helper.py"), "print('alpha')\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))

	b.sync()
	got, err := os.ReadFile(filepath.Join(b.Folder(), "skills", "pdf", "helper.py"))
	if err != nil || string(got) != "print('shared')\n" {
		t.Fatalf("beta's own pdf skill took alpha's helper: %q %v", got, err)
	}
}

func TestADeletedSkillDoesNotPickUpNewFilesWhileOffline(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.must(os.RemoveAll(filepath.Join(b.Folder(), "skills", "review")))

	write(t, a.path(".claude/skills/review/notes.md"), "New notes.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	b.sync()
	id := ChangeID(b.MachineID(), "skills/review")
	change := b.changes()[id]
	if !change.Stale || !strings.HasPrefix(change.Version, "deleted:") {
		t.Fatalf("the whole deletion should wait for review: %+v", change)
	}
	b.must(b.Discard([]string{id}, nil))
	if b.read(".claude/skills/review/notes.md") != "New notes.\n" || b.read(".claude/skills/review/SKILL.md") != skill {
		t.Fatal("discard should restore the whole current skill")
	}
}
