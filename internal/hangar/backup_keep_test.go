package hangar

import (
	"archive/zip"
	"io"
	"path/filepath"
	"testing"
)

func TestEachDiscardedEditKeepsItsOwnBackup(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	id := ChangeID(a.MachineID(), "instructions/default.md")
	for _, edit := range []string{"- first edit\n", "- second edit\n"} {
		write(t, a.path(".claude/CLAUDE.md"), "Be brief.\n"+edit)
		a.sync()
		a.must(a.Discard([]string{id}, nil))
	}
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
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		saved[file.Name] = string(data)
	}
	if saved["discarded-edits/instructions/default.md"] != "Be brief.\n- first edit\n" || saved["discarded-edits/instructions/default (2).md"] != "Be brief.\n- second edit\n" {
		t.Fatalf("both discarded edits should be in the backup, got %q", saved)
	}
}
