package hangar

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Discarding an edit to a library skill leaves its installed packages where they are, so
// the backup holds only the skill's own files. An owner's ignore rule that exposes the
// packages to git clean doesn't remove them either.
func TestDiscardingASkillEditLeavesItsPackagesOutOfTheBackup(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	skillDir := filepath.Join(a.Folder(), "skills", "review")
	write(t, filepath.Join(skillDir, "node_modules", "pkg", "index.js"), "module.exports = 1\n")
	write(t, filepath.Join(skillDir, ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	write(t, filepath.Join(skillDir, "SKILL.md"), skill+"\nRead the tests too.\n")
	write(t, filepath.Join(a.Folder(), ".gitignore"), "!node_modules/\n!.venv/\n")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(skillDir, "__pycache__")); err != nil {
		t.Skipf("this system can't create links: %v", err)
	}
	a.sync()
	a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	archive, err := zip.OpenReader(filepath.Join(a.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	saved := map[string]string{}
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		saved[file.Name] = string(data)
		if strings.Contains(file.Name, "node_modules") || strings.Contains(file.Name, ".venv") || strings.Contains(file.Name, "__pycache__") {
			t.Fatalf("the backup holds the skill's packages: %s", file.Name)
		}
	}
	if saved["discarded-edits/skills/review/SKILL.md"] != skill+"\nRead the tests too.\n" {
		t.Fatalf("the backup should hold the discarded edit, got %v", saved)
	}
	if got := a.read(".claude/skills/review/node_modules/pkg/index.js"); got != "module.exports = 1\n" {
		t.Fatalf("the skill's packages should still be there, got %q", got)
	}
	if got := a.read(".claude/skills/review/.venv/pyvenv.cfg"); got != "home = /usr/bin\n" {
		t.Fatalf("the skill's Python environment should still be there, got %q", got)
	}
	if _, err := os.Lstat(filepath.Join(skillDir, "__pycache__")); err != nil {
		t.Fatalf("a link named like clutter should still be there: %v", err)
	}
}

// Where the library has a file and the owner made a folder, putting the file back removes
// the folder, so its packages are saved with it.
func TestDiscardingAFolderOverALibraryFileSavesItsPackages(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	skillDir := filepath.Join(a.Folder(), "skills", "review")
	write(t, filepath.Join(skillDir, "notes.md"), "notes\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	if err := os.Remove(filepath.Join(skillDir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(skillDir, "notes.md", "draft.md"), "draft\n")
	write(t, filepath.Join(skillDir, "notes.md", "node_modules", "pkg", "index.js"), "module.exports = 1\n")
	a.sync()
	a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	archive, err := zip.OpenReader(filepath.Join(a.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	reader, err := archive.Open("discarded-edits/skills/review/notes.md/node_modules/pkg/index.js")
	if err != nil {
		t.Fatalf("the packages the discard removed should be in the backup: %v", err)
	}
	reader.Close()
	if got := a.read(".claude/skills/review/notes.md"); got != "notes\n" {
		t.Fatalf("the library's file should be back, got %q", got)
	}
}
