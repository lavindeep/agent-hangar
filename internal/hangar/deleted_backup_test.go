package hangar

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func (m *machine) backedUp() []string {
	m.t.Helper()
	archive, err := zip.OpenReader(filepath.Join(m.env.Dir, "backup.zip"))
	if os.IsNotExist(err) {
		return nil
	}
	m.must(err)
	defer archive.Close()
	var names []string
	for _, file := range archive.File {
		if strings.HasSuffix(file.Name, "/SKILL.md") {
			names = append(names, file.Name)
		}
	}
	slices.Sort(names)
	return names
}

// An update that deletes many skills keeps a copy of each. When one can't be read, the
// error names it, the copies before it stay in backup.zip, and no skill goes until a later sync.
func TestAnUpdateThatDeletesSkillsSavesThemAllBeforeItMovesAny(t *testing.T) {
	requireExecBit(t)
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	w := newWorld(t)
	w.seedLibrary()
	seed := t.TempDir()
	run(t, seed, "git", "clone", "--quiet", w.remote, ".")
	push := func() {
		run(t, seed, "git", "add", "--all")
		run(t, seed, "git", "-c", "user.name=Alpha", "-c", "user.email=alpha@example.net", "commit", "--quiet", "-m", "Update")
		run(t, seed, "git", "push", "--quiet", "origin", "HEAD:main")
	}
	entry := func(i int) string { return fmt.Sprintf("skills/skill-%d/SKILL.md", i) }
	for i := range 5 {
		write(t, filepath.Join(seed, entry(i)), strings.ReplaceAll(skill, "review", fmt.Sprintf("skill-%d", i)))
	}
	push()
	b := w.claudeAndCodex("beta")
	for i := range 5 {
		testutil.NoError(t, os.RemoveAll(filepath.Join(seed, filepath.Dir(entry(i)))))
	}
	push()

	// Git doesn't look in this folder, so only the backup finds the file it can't read.
	locked := b.libraryPath("skills/skill-2/__pycache__/x.pyc")
	write(t, locked, "x")
	b.must(os.Chmod(locked, 0))
	before := b.head()
	report, err := b.Sync()
	message := fmt.Sprint(err, report.Problems)
	testutil.Require(t, strings.Contains(message, "skills/skill-2, and ~/.c") && strings.Contains(message, "/skills/skill-2 couldn't be backed up"), "the error doesn't name the skill: %s", message)
	testutil.Equal(t, b.head(), before)
	want := []string{}
	for _, tool := range []string{".claude", ".codex"} {
		for i := range 5 {
			if i < 2 {
				want = append(want, tool+"/"+entry(i))
			}
			testutil.Require(t, b.isLink(fmt.Sprintf("%s/skills/skill-%d", tool, i)), "%s lost skill-%d", tool, i)
		}
	}
	testutil.Equal(t, strings.Join(b.backedUp(), "\n"), strings.Join(want, "\n"))

	b.must(os.Chmod(locked, 0o644))
	// The first write of the archive takes over this file. A second write would replace it.
	partial := filepath.Join(b.env.Dir, "backup.zip.tmp")
	write(t, partial, "")
	first, err := os.Stat(partial)
	b.must(err)
	b.cleanSync()
	last, err := os.Stat(filepath.Join(b.env.Dir, "backup.zip"))
	b.must(err)
	testutil.Require(t, os.SameFile(first, last), "the update wrote backup.zip more than once")
	want = want[:0]
	for _, tool := range []string{".claude", ".codex"} {
		for i := range 5 {
			want = append(want, tool+"/"+entry(i))
			testutil.Require(t, !b.isLink(fmt.Sprintf("%s/skills/skill-%d", tool, i)), "%s still has skill-%d", tool, i)
		}
	}
	testutil.Equal(t, strings.Join(b.backedUp(), "\n"), strings.Join(want, "\n"))
}
