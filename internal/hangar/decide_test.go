package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAcceptRefusesWhenTheLibraryMovedUnderTheDiff(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"From alpha.\n")
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	shown := a.changes()[id].Version

	// Beta adds a file to the same skill, and it is accepted before alpha syncs again.
	write(t, b.path(".claude/skills/review/notes.md"), "From beta.\n")
	b.sync()
	own := ChangeID(b.MachineID(), "skills/review")
	b.must(b.Accept([]string{own}, map[string]string{own: b.changes()[own].Version}))

	// Alpha's diff was against the old library, so it never showed beta's file going away.
	if err := a.Accept([]string{id}, map[string]string{id: shown}); err == nil {
		t.Fatal("accept went through after the library moved under the diff the owner saw")
	}
	if out := run(t, w.remote, "git", "ls-tree", "-r", "--name-only", "main", "--", "skills/review"); !strings.Contains(out, "notes.md") {
		t.Fatalf("a refused accept removed beta's accepted file: %s", out)
	}

	// The fresh diff shows the whole replacement, and accepting it is the owner's call.
	diff, version, err := a.Offered(id)
	a.must(err)
	removes := false
	for _, file := range diff.Files {
		removes = removes || (file.Path == "skills/review/notes.md" && file.Status == "deleted")
	}
	if !removes {
		t.Fatalf("the fresh diff should show beta's file going away, got %+v", diff.Files)
	}
	a.must(a.Accept([]string{id}, map[string]string{id: version}))
}

func TestADiscardSentForAHeldChangeSkipsANewerVersion(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	key := "sk-ant-" + strings.Repeat("a1B2", 10)
	write(t, b.path(".claude/skills/review/notes.md"), "token: "+key+"\n")
	b.sync()
	a.sync()
	id := ChangeID(b.MachineID(), "skills/review")
	change := a.changes()[id]
	if !change.Held {
		t.Fatalf("beta's change should be held, got %+v", change)
	}
	if _, _, err := a.Offered(id); err == nil {
		t.Fatal("a held change offered a diff and a version to accept")
	}
	a.must(a.Discard([]string{id}, map[string]string{id: change.Version}))

	// Beta's agent rewrites the file before beta carries the decision out.
	write(t, b.path(".claude/skills/review/notes.md"), "token: "+key+"\nA newer draft nobody looked at.\n")
	b.sync()
	if got := b.read(".claude/skills/review/notes.md"); !strings.Contains(got, "newer draft") {
		t.Fatalf("a discard made on the old version removed the newer one: %q", got)
	}
}

// The command line and the dashboard say "deleted" by the first part of a change's version.
func TestARemovedItemsVersionSaysDeleted(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.must(os.RemoveAll(filepath.Join(b.Folder(), "skills", "review")))
	b.sync()
	a.sync()
	if version := a.changes()[ChangeID(b.MachineID(), "skills/review")].Version; !strings.HasPrefix(version, "deleted:") {
		t.Fatalf("a removed skill's version reads %q", version)
	}
}

// A link in the library is held. Pointing it somewhere else is a new version, so a discard
// sent for the old link leaves the new one alone.
func TestADiscardSentForAHeldLinkSkipsALinkPointedElsewhere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	file := filepath.Join(b.Folder(), "instructions", "default.md")
	elsewhere := filepath.Join(t.TempDir(), "first.md")
	write(t, elsewhere, "Be brief.\n")
	b.must(os.Remove(file))
	b.must(os.Symlink(elsewhere, file))
	b.sync()
	a.sync()
	id := ChangeID(b.MachineID(), "instructions/default.md")
	change, waiting := a.changes()[id]
	if !waiting || !change.Held {
		t.Fatalf("beta's link should wait as held: %v %+v", waiting, change)
	}
	a.must(a.Discard([]string{id}, map[string]string{id: change.Version}))

	unmounted := filepath.Join(t.TempDir(), "gone", "second.md")
	b.must(os.Remove(file))
	b.must(os.Symlink(unmounted, file))
	b.sync()
	if target, err := os.Readlink(file); err != nil || target != unmounted {
		t.Fatalf("the discard replaced the newer link: %q %v", target, err)
	}
}

func TestAcceptTreatsBracketsInAFileNameLiterally(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const first = "instructions/draft1.md"
	const second = "instructions/draft[1].md"
	write(t, a.libraryPath(first), "Original.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), first)}, nil))

	write(t, a.libraryPath(second), "Ready.\n")
	a.sync()
	b := w.machine("beta", nil)
	id := ChangeID(a.MachineID(), second)
	diff, version, err := b.Offered(id)
	b.must(err)
	if len(diff.Files) != 1 || diff.Files[0].Path != second {
		t.Errorf("only %s should appear in the diff, got %+v", second, diff.Files)
	}
	b.must(b.Accept([]string{id}, map[string]string{id: version}))
	if got, _ := b.show("HEAD", first); string(got) != "Original.\n" {
		t.Errorf("accepting %s changed %s to %q", second, first, got)
	}
	if got, _ := b.show("HEAD", second); string(got) != "Ready.\n" {
		t.Errorf("the library got %q for %s", got, second)
	}
}
