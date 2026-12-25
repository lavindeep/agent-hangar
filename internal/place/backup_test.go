package place

import (
	"archive/zip"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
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

// One write that holds several copies gives each the name and the check for the same bytes
// that it would get if the earlier copies were already in the archive.
func TestCopiesSavedTogetherAreNamedAsIfSavedInTurn(t *testing.T) {
	skill := func(p Placer, dir, text string) string {
		path := filepath.Join(p.Library, dir)
		write(t, filepath.Join(path, "SKILL.md"), text)
		return path
	}
	entries := func(p Placer) string {
		archive, err := zip.OpenReader(p.Backup)
		testutil.NoError(t, err)
		defer archive.Close()
		var out strings.Builder
		for _, file := range archive.File {
			reader, err := file.Open()
			testutil.NoError(t, err)
			data, err := io.ReadAll(reader)
			testutil.NoError(t, err)
			fmt.Fprintf(&out, "%s %s %q\n", file.Name, file.Mode(), data)
		}
		return out.String()
	}
	save := func(together bool) string {
		p := placer(t)
		one, two, three := skill(p, "one", "one"), skill(p, "two", "two"), skill(p, "three", "three")
		testutil.NoError(t, p.SaveAs(one, "review"))
		copies := []archiveCopy{
			treeCopy(one, "review", nil), treeCopy(two, "review", nil), treeCopy(two, "review", nil),
			treeCopy(three, "review (3)", nil), treeCopy(one, "review", nil), treeCopy(three, "review", nil),
			treeCopy(one, "notes", nil), treeCopy(one, "notes", nil),
		}
		if together {
			_, err := p.saveArchive(copies...)
			testutil.NoError(t, err)
			return entries(p)
		}
		for _, item := range copies {
			_, err := p.saveArchive(item)
			testutil.NoError(t, err)
		}
		return entries(p)
	}
	testutil.Equal(t, save(true), save(false))
}
