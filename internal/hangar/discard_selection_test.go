package hangar

import (
	"os"
	"strings"
	"testing"
)

func TestDiscardRequiresEveryPendingChild(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const parent = "instructions/default.md"
	const child = parent + "/notes.md"
	a.must(os.Remove(a.libraryPath(parent)))
	write(t, a.libraryPath(child), "Keep staged.\n")
	run(t, a.Folder(), "git", "add", "-A", "--", parent)
	write(t, a.libraryPath(child), "Keep working.\n")
	a.sync()
	b.sync()

	id := ChangeID(a.MachineID(), parent)
	for _, m := range []*machine{a, b} {
		if err := m.Discard([]string{id}, nil); err == nil || !strings.Contains(err.Error(), child) {
			t.Fatalf("expected %s to name the missing child, got %v", m.Name(), err)
		}
	}

	// An older sender could queue the parent alone.
	version, _, _ := strings.Cut(b.changes()[id].Version, ":")
	ref := requestsRef(a.MachineID())
	sent, err := b.pushRequests(ref, "", []request{{Action: "discard", Item: parent, Version: version}})
	if !sent || err != nil {
		t.Fatalf("couldn't queue parent discard: %v", err)
	}
	if report := a.sync(); !strings.Contains(strings.Join(report.Problems, " "), child) {
		t.Fatalf("expected the queued discard to name the missing child: %+v", report)
	}
	if list := a.readRequests(a.MachineID()); len(list) != 0 {
		t.Fatalf("the incomplete selection still blocks a new decision: %+v", list)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+child); got != "Keep staged." {
		t.Fatalf("unselected staged child = %q", got)
	}
	data, err := os.ReadFile(a.libraryPath(child))
	a.must(err)
	if string(data) != "Keep working.\n" {
		t.Fatalf("unselected working copy = %q", data)
	}

	// Once the child exists only in Git's index it has no row to select.
	a.must(os.Remove(a.libraryPath(child)))
	a.must(os.Remove(a.libraryPath(parent)))
	a.sync()
	if err := a.Discard([]string{id}, nil); err == nil || !strings.Contains(err.Error(), "unstage "+child) {
		t.Fatalf("expected advice for the staged-only child, got %v", err)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+child); got != "Keep staged." {
		t.Fatalf("staged-only child = %q", got)
	}
}
