package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSyncStartsNoMoreGitForMoreWaitingChanges(t *testing.T) {
	const agent = "---\nname: helper\ndescription: Helps.\n---\n"
	w := newSerialWorld(t)
	a := w.library()
	b := w.claude("beta")
	wait := func(from, to int) {
		for i := from; i < to; i++ {
			a.edit(fmt.Sprintf("agents/new-%d.md", i), agent)
			b.write(fmt.Sprintf(".claude/agents/own-%d.md", i), agent)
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
	edits, found := count(a, 4), count(b, 4)
	wait(2, 8)
	testutil.CheckEqual(t, count(a, 16), edits)
	testutil.CheckEqual(t, count(b, 16), found)
	// Past maxNamed, git lists the whole library.
	wait(8, maxNamed+1)
	testutil.CheckEqual(t, count(a, 2*maxNamed+2), edits)
	// A held item is new to git too, and must not be swept up with the others.
	a.edit("skills/leak/SKILL.md", "sk-ant-"+strings.Repeat("a1B2", 10)+"\n")
	testutil.CheckEqual(t, count(a, 2*maxNamed+3), edits)
	uploaded := a.git("ls-tree", "-r", "--name-only", pendingRef(a.MachineID()))
	testutil.Contains(t, uploaded, "skills/new-1/SKILL.md")
	testutil.Require(t, !strings.Contains(uploaded, "leak"), "the held skill was uploaded")
	testutil.CheckEqual(t, count(b, 2*maxNamed+2), found)
	// No more than scanLimit is read at once, so a second batch stores these and another checks them.
	big := string(make([]byte, scanLimit*2/3))
	b.write(".claude/skills/big/SKILL.md", skill)
	b.write(".claude/skills/big/a.bin", big)
	b.write(".claude/skills/big/b.bin", big)
	testutil.CheckEqual(t, count(b, 2*maxNamed+3), found+2)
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
}

func TestWhatCantBeCheckedForSecretsIsHeld(t *testing.T) {
	a := newWorld(t).library()
	head := a.head()
	key := []byte("sk-ant-" + strings.Repeat("a1B2", 10))
	// A file with a NUL byte is binary, so only its size matters here. Two don't fit in a batch.
	big := make([]byte, scanLimit*2/3)
	var items []string
	commit, err := a.commitOn(head, "Waiting changes", a.owner(), func(ix *index) error {
		put := func(item, name string, content []byte) {
			items = append(items, "skills/"+item)
			a.must(ix.put("skills/"+item+"/"+name, content, false))
		}
		entry := func(mode, oid, path string) {
			_, err := ix.run(nil, "update-index", "--add", "--cacheinfo", mode+","+oid+","+path)
			a.must(err)
		}
		put("clean", "a.md", []byte("Clean.\n"))
		put("empty", "a.md", nil)
		put("link", "a.md", []byte("Clean.\n"))
		entry("120000", a.rev(head+":"+reviewEntry), "skills/link/b.md")
		put("module", "a.md", []byte("Clean.\n"))
		entry("160000", head, "skills/module/b")
		put("limit", "a.bin", make([]byte, scanLimit))
		put("over", "a.bin", make([]byte, scanLimit+1))
		put("late", "a.bin", big)
		a.must(ix.put("skills/late/b.bin", append(big, 0), false))
		a.must(ix.put("skills/late/c.md", key, false))
		put("early", "a.md", key)
		a.must(ix.put("skills/early/b.bin", big, false))
		a.must(ix.put("skills/early/c.bin", append(big, 0), false))
		put("last", "a.md", []byte("Clean.\n"))
		return nil
	})
	a.must(err)
	changed, reasons := a.secretsIn(head, commit, items)
	for item, want := range map[string]string{
		"clean": "", "empty": "", "limit": "", "last": "",
		"link":   "skills/link/b.md is a link",
		"module": "skills/module/b couldn't be checked",
		"over":   "skills/over/a.bin is too large",
		"late":   "skills/late/c.md line 1 looks like",
		"early":  "skills/early/a.md line 1 looks like",
	} {
		got := reasons["skills/"+item]
		testutil.Check(t, strings.HasPrefix(got, want) && (want != "" || got == ""), "%s: %q, want %q", item, got, want)
	}
	testutil.CheckEqual(t, len(changed["skills/late"]), 3)

	_, reasons = a.secretsIn(head, "missing", items)
	for _, item := range items {
		testutil.Contains(t, reasons[item], item+" couldn't be checked")
	}
}

func TestAFileThatChangesAfterItWasReadIsStoredAsRead(t *testing.T) {
	a := newWorld(t).library()
	dir := t.TempDir()
	var files []foundFile
	other := filepath.Join(dir, "other")
	write(t, other, "Never read.")
	if runtime.GOOS != "windows" {
		// Unquoted, the second line of this path would make git read the other file.
		source := filepath.Join(dir, "line\n", other)
		write(t, source, "break")
		write(t, filepath.Join(dir, "line"), "")
		files = append(files, foundFile{path: "break", source: source, content: []byte("break")})
	}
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
	_, err = a.repo.Run("cat-file", "-e", a.git("hash-object", other))
	testutil.Require(t, err != nil, "git stored a file nobody asked for")
}
