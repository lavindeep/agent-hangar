package hangar

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// A machine whose own copy of an item still waits can edit the library's version through
// another tool. That edit is to a file a tool there already reads, so it is live at once.

const edited = "Alpha.\nEdited on beta.\n"

// beside joins alpha and beta with their own instructions, accepts alpha's, and edits the
// library's version through beta's Codex. Pass forget to lose beta's records before it syncs.
func beside(t *testing.T, forget bool) (w *world, a, b *machine) {
	w = newWorld(t)
	a = w.machine("alpha", map[string]string{".claude/CLAUDE.md": "Alpha.\n", ".codex/x": ""})
	b = w.machine("beta", map[string]string{".claude/CLAUDE.md": "Beta.\n", ".codex/x": ""})
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	b.sync()
	if got := b.read(".codex/AGENTS.md"); got != "Alpha.\n" {
		t.Fatalf("beta's Codex should read the library's version, got %q", got)
	}
	write(t, b.path(".codex/AGENTS.md"), edited)
	if forget {
		b.forgetOnly()
	}
	b.sync()
	return w, a, b
}

// liveBeside checks that the edit to item is live in tool, waits as an ordinary edit, and
// has beta's own copy in other queued behind it.
func (m *machine) liveBeside(item, tool, other, rel, want string) {
	m.t.Helper()
	if !m.isLink(rel) || m.readsIf(rel) != want {
		m.t.Fatalf("%s should still read the edit through its link, got link=%v %q", rel, m.isLink(rel), m.readsIf(rel))
	}
	change, waiting := m.changes()[ChangeID(m.MachineID(), item)]
	if !waiting || change.Origin != "edit" {
		m.t.Fatalf("the edit should wait, got %+v", m.changes())
	}
	for _, check := range change.Checks {
		if !check.OK {
			m.t.Errorf("an edit to the accepted version failed a check: %s", check.Detail)
		}
	}
	if !slices.Equal(change.LiveOn, []string{m.targetOf(tool)}) || !slices.Equal(change.Next, []string{m.targetOf(other)}) {
		m.t.Errorf("the edit should be live in %s with %s's own copy next, got %v and %v", tool, other, change.LiveOn, change.Next)
	}
}

func (m *machine) ownCopyWaits(item, tool string) {
	m.t.Helper()
	change, waiting := m.changes()[ChangeID(m.MachineID(), item)]
	if !waiting || change.Origin != "found" || !slices.Equal(change.LiveOn, []string{m.targetOf(tool)}) {
		m.t.Fatalf("beta's own copy should wait again, got %+v", m.changes())
	}
}

func TestAnEditBesideAWaitingOwnCopyIsLive(t *testing.T) {
	item := "instructions/default.md"
	for _, decision := range []string{"accept", "discard", "keep"} {
		t.Run(decision, func(t *testing.T) {
			_, _, b := beside(t, false)
			b.liveBeside(item, "codex", "claude", ".codex/AGENTS.md", edited)
			id := ChangeID(b.MachineID(), item)
			codex := edited
			switch decision {
			case "accept":
				b.must(b.Accept([]string{id}, nil))
			case "discard":
				b.must(b.Discard([]string{id}, nil))
				codex = "Alpha.\n"
			case "keep":
				// The library's own file can't stay on one machine only, as for any edit to it.
				if err := b.KeepLocal([]string{id}, nil); err == nil || !strings.Contains(err.Error(), "edited in place") {
					t.Fatalf("keep should be refused as for any edit to the library's file, got %v", err)
				}
			}
			b.sync()
			if got := b.read(".codex/AGENTS.md"); got != codex {
				t.Errorf("Codex reads %q after %s, want %q", got, decision, codex)
			}
			if got := b.read(".claude/CLAUDE.md"); got != "Beta.\n" {
				t.Errorf("beta's own copy changed before anyone decided on it: %q", got)
			}
			if decision == "keep" {
				return
			}
			b.ownCopyWaits(item, "claude")
			// The own copy's decisions still work once it is offered again.
			if decision == "accept" {
				b.must(b.KeepLocal([]string{id}, nil))
				if got := b.read(".claude/CLAUDE.md"); got != "Beta.\n" || b.isLink(".claude/CLAUDE.md") {
					t.Errorf("keeping beta's own copy should leave it, got %q", got)
				}
			} else {
				b.must(b.Discard([]string{id}, nil))
				if got := b.read(".claude/CLAUDE.md"); got != "Alpha.\n" || !b.isLink(".claude/CLAUDE.md") {
					t.Errorf("discarding beta's own copy should link the library's version, got %q", got)
				}
			}
		})
	}
}

func TestAnEditBesideAWaitingOwnCopyIsAcceptedInAutoMode(t *testing.T) {
	w, a, b := beside(t, false)
	a.must(a.SetMode("auto"))
	b.env.Quiet = time.Minute
	later := b.env.Now().Add(time.Hour)
	b.env.Now = func() time.Time { return later }
	b.sync()
	if got := run(t, w.remote, "git", "show", "main:instructions/default.md"); got != strings.TrimSpace(edited) {
		t.Errorf("auto mode should accept the edit after the wait, the library holds %q", got)
	}
	b.sync()
	b.ownCopyWaits("instructions/default.md", "claude")
}

func TestAnEditBesideAWaitingOwnSkillIsLive(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/twin/SKILL.md": twinA, ".codex/x": ""})
	b := w.machine("beta", map[string]string{".claude/skills/twin/SKILL.md": twinB, ".codex/x": ""})
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	write(t, b.path(".codex/skills/twin/notes.md"), "Notes.\n")
	b.sync()
	b.liveBeside("skills/twin", "codex", "claude", ".codex/skills/twin", "")
	if got := b.read(".codex/skills/twin/notes.md"); got != "Notes.\n" {
		t.Errorf("Codex should read the edit, got %q", got)
	}
	b.mustNotRead("from A", ".claude/skills/twin/SKILL.md")
}

// local.json loses its records, before or after the edit is first reported.
func TestAnEditBesideAWaitingOwnCopyStaysLiveAfterALostRecord(t *testing.T) {
	_, _, b := beside(t, true)
	b.liveBeside("instructions/default.md", "codex", "claude", ".codex/AGENTS.md", edited)
	b.forget()
	b.liveBeside("instructions/default.md", "codex", "claude", ".codex/AGENTS.md", edited)
}

// An edit made before the library got a newer version is stale, even when beta's first sync
// after it is the one that moves main.
func TestAnEditBesideAWaitingOwnCopyMadeBeforeANewerVersionIsStale(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/CLAUDE.md": "Alpha.\n", ".codex/x": ""})
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Beta.\n", ".codex/x": ""})
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	b.sync()
	write(t, b.path(".codex/AGENTS.md"), edited)
	write(t, a.path(".claude/CLAUDE.md"), "Alpha, newer.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	b.sync()
	if got := b.read(".codex/AGENTS.md"); got != edited {
		t.Fatalf("Codex should keep reading beta's edit, got %q", got)
	}
	change := b.changes()[ChangeID(b.MachineID(), "instructions/default.md")]
	if change.Origin != "edit" || !hasFailed(change, "The library has a newer version than the one this edit was made to") {
		t.Fatalf("the edit should wait as stale, got %+v", change)
	}
}

func hasFailed(change api.Change, detail string) bool {
	return slices.ContainsFunc(change.Checks, func(check api.Check) bool { return !check.OK && strings.HasPrefix(check.Detail, detail) })
}

// An item beta adds in its clone while the library lacks it is read by no tool, so its own
// copy still waits behind it.
func TestAnAdditionBesideAWaitingOwnCopyStaysUnread(t *testing.T) {
	w := newWorld(t)
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Beta.\n", ".codex/x": ""})
	write(t, filepath.Join(b.Folder(), "instructions", "default.md"), "Added.\n")
	b.sync()
	change := b.changes()[ChangeID(b.MachineID(), "instructions/default.md")]
	if change.Origin != "edit" || len(change.LiveOn) != 0 || !slices.Equal(change.Next, []string{b.targetOf("claude")}) {
		t.Fatalf("the addition should be live nowhere with Claude Code's copy next, got %+v", change)
	}
	b.mustNotRead("Added.", ".claude/CLAUDE.md", ".codex/AGENTS.md")
}
