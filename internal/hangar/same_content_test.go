package hangar

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAScriptThatIsExecutableOnlyHereIsTheMachinesOwnVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows files have no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	script := "#!/bin/sh\necho OK\n"
	write(t, a.path(".claude/skills/pencil/SKILL.md"), skill)
	write(t, a.path(".claude/skills/pencil/run.sh"), script)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pencil")}, nil))

	// Beta had the same skill before it joined, with the script executable.
	home := filepath.Join(w.root, "beta", "home")
	write(t, filepath.Join(home, ".claude/skills/pencil/SKILL.md"), skill)
	write(t, filepath.Join(home, ".claude/skills/pencil/run.sh"), script)
	if err := os.Chmod(filepath.Join(home, ".claude/skills/pencil/run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := w.machine("beta", nil)
	if b.isLink(".claude/skills/pencil") {
		t.Fatal("beta's executable script was replaced by the library's plain one")
	}
	if _, offered := b.changes()[ChangeID(b.MachineID(), "skills/pencil")]; !offered {
		t.Fatalf("beta's copy should wait as its own version, got %+v", b.changes())
	}
}

func TestASkillWithAnEmptyFolderFinishesJoiningTheLibrary(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/pencil/SKILL.md"), skill)
	if err := os.Mkdir(a.path(".claude/skills/pencil/templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pencil")}, nil))
	a.sync()
	if !a.isLink(".claude/skills/pencil") || len(a.changes()) != 0 {
		t.Fatalf("the accepted skill should be a link with nothing waiting, got %+v", a.changes())
	}
	archive, err := zip.OpenReader(filepath.Join(a.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	saved := false
	for _, file := range archive.File {
		saved = saved || file.Name == ".claude/skills/pencil/templates/"
	}
	if !saved {
		t.Fatal("the empty folder git can't hold should be in the backup")
	}
}

func TestASkillThatHoldsALinkIsTheMachinesOwnVersion(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/review/notes.md"), "Notes.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	// Beta had the skill before it joined, with notes.md a link to a file of its own.
	home := filepath.Join(w.root, "beta", "home")
	write(t, filepath.Join(home, ".claude/skills/review/SKILL.md"), skill)
	write(t, filepath.Join(home, "notes.md"), "Notes.\n")
	if err := os.Symlink(filepath.Join(home, "notes.md"), filepath.Join(home, ".claude/skills/review/notes.md")); err != nil {
		t.Fatal(err)
	}
	b := w.machine("beta", nil)
	if b.isLink(".claude/skills/review") {
		t.Fatal("beta's skill, which holds a link, was replaced with no backup")
	}
	if !b.isLink(".claude/skills/review/notes.md") {
		t.Fatal("beta's link inside the skill is gone")
	}
}

func TestExecutableInstructionsWithTheLibrarysTextWaitForReview(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows files have no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	const file = ".claude/CLAUDE.md"
	path := filepath.Join(w.root, "beta", "home", file)
	write(t, path, "Be brief.\n")
	a.must(os.Chmod(path, 0o755))
	b := w.machine("beta", nil)
	id := ChangeID(b.MachineID(), "instructions/default.md")
	change := b.changes()[id]
	info, err := os.Lstat(path)
	b.must(err)
	if !info.Mode().IsRegular() || info.Mode()&0o100 == 0 || b.read(file) != "Be brief.\n" || change.Origin != "found" {
		t.Fatalf("beta should keep its executable instructions until review, got %v and %+v", info.Mode(), change)
	}
	diff, err := b.ChangeDiff(id, change.Version)
	b.must(err)
	if len(diff.Files) != 1 || diff.Files[0].Mode != "+x" || diff.Files[0].Patch != "" {
		t.Fatalf("expected only the executable bit to change: %+v", diff.Files)
	}
	a.sync()
	a.must(a.AcceptSeparate([]string{id}, nil))
	b.sync()
	info, err = os.Stat(path)
	b.must(err)
	if !b.isLink(file) || info.Mode()&0o100 == 0 || b.read(file) != "Be brief.\n" || len(b.changes()) != 0 {
		t.Fatalf("beta should link to its executable copy, got %v and %+v", info.Mode(), b.changes())
	}
	info, err = os.Stat(a.path(file))
	a.must(err)
	if info.Mode()&0o100 != 0 {
		t.Fatal("adding a separate file changed the default instructions")
	}
}
