package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAnImportWaitsEvenWhenGitIgnoresItsSourceRecord(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	// A personal ignore rule on this machine, which no import can remove.
	exclude := filepath.Join(a.Folder(), ".git", "info", "exclude")
	a.must(os.MkdirAll(filepath.Dir(exclude), 0o755))
	a.must(os.WriteFile(exclude, []byte(".hangar-source.json\n"), 0o644))
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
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

	// Once a person accepts it, a later edit is an ordinary edit.
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	write(t, filepath.Join(a.Folder(), "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDF files.\n---\n")
	a.sync()
	edit, waiting := a.changes()[ChangeID(a.MachineID(), "skills/pdf")]
	if !waiting {
		t.Fatal("the edit should wait out the quiet period")
	}
	for _, check := range edit.Checks {
		if check.Name == "import" {
			t.Fatal("an edit to an accepted import still waits as an import")
		}
	}
}
