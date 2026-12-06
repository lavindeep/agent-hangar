package hangar

import (
	"os"
	"path/filepath"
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
