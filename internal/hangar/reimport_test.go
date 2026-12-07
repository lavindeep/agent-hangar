package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var toolSkill = map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}

// A discard of an imported skill takes its whole folder, with what git leaves such as a
// .venv, so the skill can be imported again. The folder is in backup.zip first.
func TestADiscardedSkillCanBeImportedAgain(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	clutter := []string{".venv/pyvenv.cfg", "__pycache__/x.cpython-312.pyc"}
	for _, file := range clutter {
		write(t, filepath.Join(a.Folder(), "skills", "tool", filepath.FromSlash(file)), "cache\n")
	}
	a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	for _, file := range clutter {
		if !a.backedUp()["discarded-edits/skills/tool/"+file] {
			t.Errorf("%s should be in backup.zip before it goes", file)
		}
	}
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	if _, waits := a.changes()[ChangeID(a.MachineID(), "skills/tool")]; !waits {
		t.Errorf("the skill imported again should wait, got %+v", a.changes())
	}
}

// A discard that couldn't remove a .venv leaves the skill waiting, so it can be discarded
// again, and then imported again.
func TestADiscardThatStoppedCanBeTriedAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only folder still allows deletes on Windows")
	}
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	venv := filepath.Join(a.Folder(), "skills", "tool", ".venv")
	write(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(os.Chmod(venv, 0o500))
	t.Cleanup(func() { os.Chmod(venv, 0o700) })
	id := ChangeID(a.MachineID(), "skills/tool")
	if err := a.Discard([]string{id}, nil); err == nil {
		t.Fatal("the discard should stop while .venv can't be emptied")
	}
	a.must(os.Chmod(venv, 0o700))
	a.sync()
	a.must(a.Discard([]string{id}, nil))
	a.sync()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
}

// A rollback leaves a .venv behind, and importing the skill again says what to delete.
func TestAnImportAfterARollbackNamesTheLeftoverFolder(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	write(t, filepath.Join(a.Folder(), "skills", "tool", ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	a.sync()
	err := a.ImportFiles("skill", "tool", toolSkill)
	if err == nil || !strings.Contains(err.Error(), "still here from before") || !strings.Contains(err.Error(), filepath.Join(a.Folder(), "skills", "tool")) {
		t.Fatalf("the import should name the leftover folder, got %v", err)
	}
}

// A skills folder that links elsewhere never gets the advice to delete what it leads to.
func TestAnImportThroughALinkedSkillsFolderSaysNothingAboutDeleting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	a := newWorld(t).machine("alpha", map[string]string{})
	elsewhere := t.TempDir()
	write(t, filepath.Join(elsewhere, "tool", "notes.md"), "mine\n")
	a.must(os.MkdirAll(a.Folder(), 0o755))
	a.must(os.Symlink(elsewhere, filepath.Join(a.Folder(), "skills")))
	if err := a.ImportFiles("skill", "tool", toolSkill); err == nil || strings.Contains(err.Error(), "Delete") {
		t.Fatalf("the import should refuse without advice to delete, got %v", err)
	}
}

// A leftover .venv that is a link still counts as a leftover, as review leaves it out.
func TestAnImportAfterALinkedVenvNamesTheLeftoverFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	folder := filepath.Join(a.Folder(), "skills", "tool")
	a.must(os.Symlink(t.TempDir(), filepath.Join(folder, ".venv")))
	a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	a.must(os.MkdirAll(folder, 0o755))
	a.must(os.Symlink(t.TempDir(), filepath.Join(folder, ".venv")))
	a.sync()
	if err := a.ImportFiles("skill", "tool", toolSkill); err == nil || !strings.Contains(err.Error(), "still here from before") {
		t.Fatalf("the import should name the leftover folder, got %v", err)
	}
}
