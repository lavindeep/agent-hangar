package hangar

import (
	"archive/zip"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func (m *machine) backupFiles() map[string]string {
	m.t.Helper()
	archive, err := zip.OpenReader(m.placer.Backup)
	m.must(err)
	defer archive.Close()
	saved := make(map[string]string)
	for _, file := range archive.File {
		if _, exists := saved[file.Name]; exists {
			m.t.Fatalf("duplicate backup path %s", file.Name)
		}
		reader, err := file.Open()
		m.must(err)
		data, err := io.ReadAll(reader)
		reader.Close()
		m.must(err)
		saved[file.Name] = string(data)
	}
	return saved
}

func (m *machine) backupOf(rel string) string {
	m.t.Helper()
	text, ok := m.backupFiles()[rel]
	if !ok {
		m.t.Fatalf("%s isn't in %s's backup", rel, m.Name())
	}
	return text
}

func (m *machine) backupHolds(what string) bool {
	m.t.Helper()
	for _, data := range m.backupFiles() {
		if strings.Contains(data, what) {
			return true
		}
	}
	return false
}

func TestBackupsFromTwoFoldersOutsideHomeKeepSeparateNames(t *testing.T) {
	w := newWorld(t)
	b := w.claude("beta")
	for _, name := range []string{"one", "two"} {
		dir := filepath.Join(w.root, "elsewhere", name)
		write(t, filepath.Join(dir, "settings.json"), `{"model": "`+name+`"}`)
		if _, err := b.AddTarget("claude", dir, "claude "+name); err != nil {
			t.Fatal(err)
		}
	}
	b.env.Exe = "/opt/hangar"
	b.sync()

	testutil.Require(t, b.backupHolds(`"one"`) && b.backupHolds(`"two"`), "both folders' settings.json should be in the backup")
}

func TestEachDiscardedEditKeepsItsOwnBackup(t *testing.T) {
	a := newWorld(t).library()
	id := a.changeID(defaultRules)
	for _, edit := range []string{"- first edit\n", "- second edit\n"} {
		a.write(claudeRules, "Be brief.\n"+edit)
		a.sync()
		a.discard(id)
	}
	saved := a.backupFiles()
	if saved["discarded-edits/instructions/default.md"] != "Be brief.\n- first edit\n" || saved["discarded-edits/instructions/default (2).md"] != "Be brief.\n- second edit\n" {
		t.Fatalf("both discarded edits should be in the backup, got %q", saved)
	}
}
