package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// sourceRepo commits files to a new local repository that a test can import from.
func (w *world) sourceRepo(files map[string]string) string {
	w.t.Helper()
	dir := filepath.Join(w.t.TempDir(), "source")
	for path, content := range files {
		write(w.t, filepath.Join(dir, filepath.FromSlash(path)), content)
	}
	run(w.t, dir, "git", "init", "--quiet", "--initial-branch=main")
	run(w.t, dir, "git", "add", "-A")
	run(w.t, dir, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add skills")
	return dir
}

// age makes every file under root old enough to pass auto mode's quiet period.
func (m *machine) age(root string) {
	m.t.Helper()
	old := m.env.Now().Add(-time.Hour)
	m.must(filepath.Walk(root, func(path string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(path, old, old)
	}))
}

func TestAnImportedSkillWaitsEvenWhenItHidesItsSource(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":   "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/pdf/.gitignore": ".hangar-source.json\n",
	})

	if _, err := a.ImportLink(repo + "#skills/pdf"); err != nil {
		t.Fatal(err)
	}
	a.age(filepath.Join(a.Folder(), "skills", "pdf"))
	a.sync()
	if a.rev("origin/main:skills/pdf") != "" {
		t.Fatal("auto mode accepted an imported skill without a person")
	}
	if _, waiting := a.changes()[ChangeID(a.MachineID(), "skills/pdf")]; !waiting {
		t.Fatal("the imported skill should wait for a person")
	}
}

func TestAFailedImportLeavesNothingBehind(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	// A folder named like the source record makes the copy fail partway.
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":                 "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/pdf/.hangar-source.json/note": "in the way\n",
	})

	if _, err := a.ImportLink(repo + "#skills/pdf"); err == nil {
		t.Fatal("the import should have failed")
	}
	if _, err := os.Lstat(filepath.Join(a.Folder(), "skills", "pdf")); !os.IsNotExist(err) {
		t.Fatalf("a failed import left files in the library clone: %v", err)
	}
}

func TestADroppedSkillCantHideFilesFromReview(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md":    []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/.gitignore":  []byte("dist/\n"),
		"tool/dist/cli.js": []byte("console.log(1)\n"),
	}))

	if a.rev(pendingRef(a.MachineID())+":skills/tool/dist/cli.js") == "" {
		t.Fatal("a file the dropped skill's .gitignore names was hidden from review")
	}
}
