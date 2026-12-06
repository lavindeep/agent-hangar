package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ignoreRecords adds a personal ignore rule for source records, which no import can remove.
func (m *machine) ignoreRecords() {
	m.t.Helper()
	exclude := filepath.Join(m.Folder(), ".git", "info", "exclude")
	m.must(os.MkdirAll(filepath.Dir(exclude), 0o755))
	m.must(os.WriteFile(exclude, []byte(".hangar-source.json\n"), 0o644))
}

func TestAnImportWaitsEvenWhenGitIgnoresItsSourceRecord(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	a.ignoreRecords()
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})

	if _, err := a.ImportLink(repo + "#skills/pdf"); err != nil {
		t.Fatal(err)
	}
	// Auto mode's wait starts when a change is first seen, so the clock moves past it.
	later := a.env.Now().Add(a.env.Quiet + time.Second)
	a.env.Now = func() time.Time { return later }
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

func TestADiscardedImportCanBeTriedAgainWhenGitIgnoresItsSourceRecord(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.ignoreRecords()
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})

	if _, err := a.ImportLink(repo + "#skills/pdf"); err != nil {
		t.Fatal(err)
	}
	a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	if _, err := a.ImportLink(repo + "#skills/pdf"); err != nil {
		t.Fatalf("importing again after a discard: %v", err)
	}
}
