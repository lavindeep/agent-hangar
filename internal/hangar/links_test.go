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

func TestAnExecutableInstructionsFileWithTheLibrarysContentIsLinked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows files have no executable bit")
	}
	w := newWorld(t)
	w.library()
	home := filepath.Join(w.root, "beta", "home")
	write(t, filepath.Join(home, ".claude/CLAUDE.md"), "Be brief.\n")
	if err := os.Chmod(filepath.Join(home, ".claude/CLAUDE.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := w.machine("beta", nil)
	if !b.isLink(".claude/CLAUDE.md") || len(b.changes()) != 0 {
		t.Fatalf("the library can't hold the executable bit of an instructions file, so it shouldn't wait, got %+v", b.changes())
	}
}
