package hangar

import (
	"archive/zip"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupsFromTwoFoldersOutsideHomeKeepSeparateNames(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	for _, name := range []string{"one", "two"} {
		dir := filepath.Join(w.root, "elsewhere", name)
		write(t, filepath.Join(dir, "settings.json"), `{"model": "`+name+`"}`)
		if _, err := b.AddTarget("claude", dir, "claude "+name); err != nil {
			t.Fatal(err)
		}
	}
	b.env.Exe = "/opt/hangar"
	b.sync()

	archive, err := zip.OpenReader(filepath.Join(b.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var saved []string
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		saved = append(saved, string(data))
	}
	all := strings.Join(saved, "\n")
	if !strings.Contains(all, `"one"`) || !strings.Contains(all, `"two"`) {
		t.Fatalf("both folders' settings.json should be in the backup, got %q", saved)
	}
}
