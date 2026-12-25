package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSyncStartsNoMoreGitForMoreWaitingChanges(t *testing.T) {
	w := newSerialWorld(t)
	a := w.library()
	b := w.claude("beta")
	wait := func(from, to int) {
		for i := from; i < to; i++ {
			for _, file := range []string{"SKILL.md", "notes.md", "ref/more.md"}[:2+i%2] {
				a.edit(fmt.Sprintf("skills/new-%d/%s", i, file), skill+file)
				b.write(fmt.Sprintf(".claude/skills/own-%d/%s", i, file), skill+file)
			}
		}
	}
	count := func(m *machine, waiting int) int {
		testutil.CheckEqual(t, m.sync().Waiting, waiting)
		log := filepath.Join(t.TempDir(), "trace")
		t.Setenv("GIT_TRACE2_EVENT", log)
		m.sync()
		os.Unsetenv("GIT_TRACE2_EVENT")
		data, err := os.ReadFile(log)
		m.must(err)
		return strings.Count(string(data), `"event":"start"`)
	}
	wait(0, 2)
	edits, found := count(a, 2), count(b, 2)
	wait(2, 8)
	testutil.CheckEqual(t, count(a, 8), edits)
	testutil.CheckEqual(t, count(b, 8), found)
	testutil.Require(t, edits > 0 && found > 0, "the trace is empty")
}

func TestAnObjectGitCantReadHoldsOnlyItsItem(t *testing.T) {
	a := newWorld(t).library()
	var long strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&long, "Line %d, %x\n", i, i*i*7919)
	}
	for _, name := range []string{"first", "junk", "second", "short", "third"} {
		a.write(".claude/skills/"+name+"/SKILL.md", skill)
		a.write(".claude/skills/"+name+"/notes.md", name+"\n"+long.String())
	}
	a.sync()
	// Git trusts an object it already has, so the next snapshot names these again.
	for _, name := range []string{"junk", "short"} {
		id := a.git("rev-parse", a.rev(pendingRef(a.MachineID()))+":skills/"+name+"/notes.md")
		path := a.libraryPath(".git/objects/" + id[:2] + "/" + id[2:])
		data, err := os.ReadFile(path)
		a.must(err)
		a.must(os.Chmod(path, 0o644))
		if data = data[:len(data)/2]; name == "junk" {
			data = []byte("junk")
		}
		a.must(os.WriteFile(path, data, 0o644))
	}
	a.sync()
	for _, name := range []string{"first", "junk", "second", "short", "third"} {
		change := a.changes()[a.changeID("skills/"+name)]
		broken := name == "junk" || name == "short"
		testutil.Check(t, change.Held == broken, "%s: held is %v, checks %+v", name, change.Held, change.Checks)
		if broken {
			testutil.Contains(t, change.Checks[0].Detail, "couldn't be checked for secrets")
		}
	}

	items := []string{"skills/first", "skills/second"}
	_, reasons := a.secretsIn(a.head(), "missing", items)
	testutil.CheckEqual(t, len(reasons), len(items))
}

func TestAFileThatChangesAfterItWasReadIsStoredAsRead(t *testing.T) {
	a := newWorld(t).library()
	dir := t.TempDir()
	var files []foundFile
	for _, name := range []string{"same", "changed", "gone", "folder", "last"} {
		source := filepath.Join(dir, name)
		write(t, source, name)
		files = append(files, foundFile{path: name, source: source, content: []byte(name)})
	}
	write(t, filepath.Join(dir, "changed"), "Newer.")
	a.must(os.Remove(filepath.Join(dir, "gone")))
	a.must(os.Remove(filepath.Join(dir, "folder")))
	a.must(os.Mkdir(filepath.Join(dir, "folder"), 0o755))
	ids, err := a.storeFiles(files)
	a.must(err)
	testutil.CheckEqual(t, len(ids), len(files))
	for i, id := range ids {
		testutil.CheckEqual(t, a.git("cat-file", "blob", id), files[i].path)
	}
}
