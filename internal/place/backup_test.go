package place

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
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

// Saving links in one write gives the archive that saving them in turn gives.
func TestLinksSavedTogetherMatchLinksSavedInTurn(t *testing.T) {
	requireSymlinks(t)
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
			reader.Close()
			fmt.Fprintf(&out, "%s %s %q\n", file.Name, file.Mode(), data)
		}
		return out.String()
	}
	outside := t.TempDir()
	save := func(clash, inTurn bool) string {
		p := placer(t)
		var links []string
		link := func(path, text string) string {
			source := filepath.Join(p.Library, "skills", fmt.Sprint(len(links)))
			write(t, filepath.Join(source, "SKILL.md"), text)
			script := write(t, filepath.Join(source, "bin", "run.sh"), "echo "+text)
			testutil.NoError(t, os.Chmod(script, 0o755))
			testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
			os.Remove(path)
			testutil.NoError(t, os.Symlink(source, path))
			links = append(links, path)
			return source
		}
		same := link(filepath.Join(p.Home, "same"), "already saved")
		testutil.NoError(t, p.SaveAs(same, "same"))
		testutil.NoError(t, p.SaveAs(same, "taken"))
		link(filepath.Join(p.Home, "taken"), "newer")
		link(filepath.Join(p.Home, "one"), "twin")
		link(filepath.Join(p.Home, "two"), "twin")
		if clash {
			// The first two want one name. The last wants the number that "taken" gets.
			other := filepath.Join(outside, "skill")
			link(other, "outside")
			link(filepath.Join(p.Home, filepath.FromSlash(p.backupName(other))), "inside")
			links = append(links, links[2])
			link(filepath.Join(p.Home, "taken (2)"), "numbered")
		}
		if inTurn {
			for _, link := range links {
				_, err := p.SaveLinked([]string{link})
				testutil.NoError(t, err)
			}
		} else {
			testutil.Equal(t, p.saveTogether(links), !clash)
			_, err := p.SaveLinked(links)
			testutil.NoError(t, err)
		}
		return entries(p)
	}
	for _, clash := range []bool{false, true} {
		testutil.Equal(t, save(clash, false), save(clash, true))
	}
}
