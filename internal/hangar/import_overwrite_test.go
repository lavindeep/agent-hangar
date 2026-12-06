package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On a disk that ignores letter case, two names in a repository can name one file here, as
// a Windows short name like HANGAR~1.JSO can name the source record.
func TestAnImportedFileNeverOpensOneTheImportAlreadyWrote(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "a"), "")
	if _, err := os.Stat(filepath.Join(probe, "A")); err != nil {
		t.Skip("this disk tells letter case apart")
	}
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})
	// Committed through plumbing, because this disk can't hold both names.
	for _, name := range []string{"notes.md", "NOTES.md"} {
		blob := strings.TrimSpace(run(t, repo, "git", "hash-object", "-w", "--stdin"))
		run(t, repo, "git", "update-index", "--add", "--cacheinfo", "100644,"+blob+",skills/pdf/"+name)
	}
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Notes")

	if _, err := a.ImportLink(repo + "#skills/pdf"); err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Fatalf("an import wrote two files to one name, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(a.Folder(), "skills", "pdf")); !os.IsNotExist(err) {
		t.Fatalf("a refused import left files in the library clone: %v", err)
	}

	err := a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/notes.md": []byte("lower\n"),
		"tool/NOTES.md": []byte("upper\n"),
	})
	if err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Fatalf("a drop wrote two files to one name, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(a.Folder(), "skills", "tool")); !os.IsNotExist(err) {
		t.Fatalf("a refused drop left files in the library clone: %v", err)
	}
}
