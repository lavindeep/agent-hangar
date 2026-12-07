package place

import (
	"archive/zip"
	"path/filepath"
	"testing"
)

// A settings write that keeps failing saves the same file before every try. One copy of
// those bytes is enough, so backup.zip doesn't grow with each sync.
func TestTheSameBytesAreBackedUpOnce(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"), `{"a": 1}`)
	count := func() int {
		archive, err := zip.OpenReader(p.Backup)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		return len(archive.File)
	}
	for range 3 {
		if err := p.Save(path); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(); got != 1 {
		t.Fatalf("three saves of the same bytes left %d copies", got)
	}
	write(t, path, `{"a": 2}`)
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != 2 {
		t.Fatalf("a changed file should get its own copy, got %d copies", got)
	}
}
