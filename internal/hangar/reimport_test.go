package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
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
	a.discard(a.changeID("skills/tool"))
	saved := a.backupFiles()
	for _, file := range clutter {
		testutil.Check(t, saved["discarded-edits/skills/tool/"+file] == "cache\n", "%s should be in backup.zip before it goes", file)
	}
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	if _, waits := a.changes()[a.changeID("skills/tool")]; !waits {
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
	venv := a.libraryPath("skills/tool/.venv")
	write(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(os.Chmod(venv, 0o500))
	t.Cleanup(func() { os.Chmod(venv, 0o700) })
	if f, err := os.CreateTemp(venv, "probe"); err == nil {
		f.Close()
		t.Skip("this account can write to a read-only directory")
	} else if !os.IsPermission(err) {
		t.Fatal(err)
	}
	id := a.changeID("skills/tool")
	testutil.Require(t, a.Discard([]string{id}, nil) != nil, "the discard should stop while .venv can't be emptied")
	a.must(os.Chmod(venv, 0o700))
	a.sync()
	a.discard(id)
	a.sync()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
}

// A rollback leaves a .venv behind, and importing the skill again says what to delete.
func TestAnImportAfterARollbackNamesTheLeftoverFolder(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", toolSkill))
	a.sync()
	a.edit("skills/tool/.venv/pyvenv.cfg", "home = /usr/bin\n")
	a.accept(a.changeID("skills/tool"))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	a.sync()
	err := a.ImportFiles("skill", "tool", toolSkill)
	if err == nil || !strings.Contains(err.Error(), "still here from before") || !strings.Contains(err.Error(), a.libraryPath("skills/tool")) {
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
	a.must(os.Symlink(elsewhere, a.libraryPath("skills")))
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
	folder := a.libraryPath("skills/tool")
	a.must(os.Symlink(t.TempDir(), filepath.Join(folder, ".venv")))
	a.discard(a.changeID("skills/tool"))
	a.must(os.MkdirAll(folder, 0o755))
	a.must(os.Symlink(t.TempDir(), filepath.Join(folder, ".venv")))
	a.sync()
	testutil.ErrorContains(t, a.ImportFiles("skill", "tool", toolSkill), "still here from before")
}

// ignoreRecords adds a personal ignore rule for source records, which no import can remove.
func (m *machine) ignoreRecords() {
	m.t.Helper()
	exclude := filepath.Join(m.Folder(), ".git", "info", "exclude")
	m.must(os.MkdirAll(filepath.Dir(exclude), 0o755))
	m.must(os.WriteFile(exclude, []byte(".hangar-source.json\n"), 0o644))
}

func TestAnImportedSkillWaitsEvenWhenItHidesItsSource(t *testing.T) {
	importIgnoredSource(t, true)
}

func TestAnImportWaitsEvenWhenGitIgnoresItsSourceRecord(t *testing.T) {
	a := importIgnoredSource(t, false)
	// Once a person accepts it, a later edit is an ordinary edit.
	a.accept(a.changeID("skills/pdf"))
	a.edit("skills/pdf/SKILL.md", "---\nname: pdf\ndescription: Read PDF files.\n---\n")
	a.sync()
	edit, waiting := a.changes()[a.changeID("skills/pdf")]
	testutil.Require(t, waiting, "the edit should wait out the quiet period")
	for _, check := range edit.Checks {
		testutil.Require(t, check.Name != "import", "an edit to an accepted import still waits as an import")
	}
}

func importIgnoredSource(t *testing.T, ignoredBySkill bool) *machine {
	t.Helper()
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	files := map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n"}
	if ignoredBySkill {
		files["skills/pdf/.gitignore"] = ".hangar-source.json\n"
	} else {
		a.ignoreRecords()
	}
	a.importLink(w.sourceRepo(files) + "#skills/pdf")
	a.elapse(a.env.Quiet + time.Second)
	a.sync()
	testutil.Require(t, a.rev("origin/main:skills/pdf") == "", "auto mode accepted an imported skill without a person")
	a.expectPending(a.changeID("skills/pdf"), true)
	return a
}

func TestADiscardedImportCanBeTriedAgainWhenGitIgnoresItsSourceRecord(t *testing.T) {
	w, a := testLibrary(t)
	a.ignoreRecords()
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})

	a.importLink(repo + "#skills/pdf")
	a.discard(a.changeID("skills/pdf"))
	a.importLink(repo + "#skills/pdf")
}
