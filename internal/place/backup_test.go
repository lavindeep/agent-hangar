package place

import (
	"archive/zip"
	"io"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSavedPathsOutsideHomeKeepTheirWholePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows paths can't hold a colon")
	}
	p := placer(t)
	outside := t.TempDir()
	for _, dir := range []string{"team:a", "teama"} {
		path := write(t, filepath.Join(outside, dir, "settings.json"), dir)
		testutil.NoError(t, p.Save(path))
	}
	archive, err := zip.OpenReader(p.Backup)
	testutil.NoError(t, err)
	defer archive.Close()
	for _, dir := range []string{"team:a", "teama"} {
		name := "outside-home" + filepath.ToSlash(filepath.Join(outside, dir, "settings.json"))
		reader, err := archive.Open(name)
		testutil.Require(t, err == nil, "%s isn't in the backup: %v", name, err)
		data, _ := io.ReadAll(reader)
		reader.Close()
		testutil.Require(t, string(data) == dir, "%s holds %q", name, data)
	}
}

// A settings write that keeps failing saves the same file before every try. One copy of
// those bytes is enough, so backup.zip doesn't grow with each sync.
func TestTheSameBytesAreBackedUpOnce(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"), `{"a": 1}`)
	count := func() int {
		archive, err := zip.OpenReader(p.Backup)
		testutil.NoError(t, err)
		defer archive.Close()
		return len(archive.File)
	}
	for range 3 {
		testutil.NoError(t, p.Save(path))
	}
	testutil.Equal(t, count(), 1)
	write(t, path, `{"a": 2}`)
	testutil.NoError(t, p.Save(path))
	testutil.Equal(t, count(), 2)
}
