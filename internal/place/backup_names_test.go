package place

import (
	"archive/zip"
	"io"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSavedPathsOutsideHomeKeepTheirWholePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows paths can't hold a colon")
	}
	p := placer(t)
	outside := t.TempDir()
	for _, dir := range []string{"team:a", "teama"} {
		path := write(t, filepath.Join(outside, dir, "settings.json"), dir)
		if err := p.Save(path); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := zip.OpenReader(p.Backup)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, dir := range []string{"team:a", "teama"} {
		name := "outside-home" + filepath.ToSlash(filepath.Join(outside, dir, "settings.json"))
		reader, err := archive.Open(name)
		if err != nil {
			t.Fatalf("%s isn't in the backup: %v", name, err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		if string(data) != dir {
			t.Fatalf("%s holds %q", name, data)
		}
	}
}
