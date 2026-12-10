package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// targetOf returns the id of this machine's target for a tool.
func (m *machine) targetOf(tool string) string {
	m.t.Helper()
	for _, other := range m.Overview().Machines {
		for _, target := range other.Targets {
			if other.Self && target.Tool == tool {
				return target.ID
			}
		}
	}
	m.t.Fatalf("%s has no %s target", m.Name(), tool)
	return ""
}

// waitingCopy checks the one change for item on m: the copy offered now and the copies queued behind it.
func (m *machine) waitingCopy(report Report, item string, liveOn, next []string) {
	m.t.Helper()
	if len(report.Problems) != 0 {
		m.t.Fatalf("differing copies aren't a problem, got %v", report.Problems)
	}
	change, waiting := m.changes()[ChangeID(m.MachineID(), item)]
	if !waiting || !slices.Equal(change.LiveOn, liveOn) || !slices.Equal(change.Next, next) {
		m.t.Fatalf("%s should offer %v with %v next, got %+v", item, liveOn, next, change)
	}
}

// Two tools on one machine hold different versions of the library's instructions. One waits
// as a change that names the other, and the other comes back after each kind of decision.
func TestDifferingCopiesWaitAsOneChange(t *testing.T) {
	for _, decision := range []string{"accept", "discard", "keep"} {
		t.Run(decision, func(t *testing.T) {
			w := newWorld(t)
			w.library()
			b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Mine.\n", ".gemini/GEMINI.md": "Other.\n"})
			claude, gemini := b.targetOf("claude"), b.targetOf("antigravity")
			b.waitingCopy(b.sync(), "instructions/default.md", []string{claude}, []string{gemini})
			id := ChangeID(b.MachineID(), "instructions/default.md")
			switch decision {
			case "accept":
				b.must(b.Accept([]string{id}, nil))
			case "discard":
				b.must(b.Discard([]string{id}, nil))
			case "keep":
				b.must(b.KeepLocal([]string{id}, nil))
			}
			b.waitingCopy(b.sync(), "instructions/default.md", []string{gemini}, []string{})
			if got := b.read(".gemini/GEMINI.md"); got != "Other.\n" {
				t.Fatalf("the second copy changed before the owner decided on it: %q", got)
			}
		})
	}
}

func TestThreeVersionsWaitInTurn(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "One.\n", ".codex/AGENTS.md": "Two.\n", ".gemini/GEMINI.md": "Three.\n"})
	claude, codex, gemini := b.targetOf("claude"), b.targetOf("codex"), b.targetOf("antigravity")
	b.waitingCopy(b.sync(), "instructions/default.md", []string{claude}, []string{codex, gemini})
	b.must(b.Discard([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	b.waitingCopy(b.sync(), "instructions/default.md", []string{codex}, []string{gemini})
}

func TestIdenticalCopiesWaitTogether(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Mine.\n", ".gemini/GEMINI.md": "Mine.\n"})
	b.waitingCopy(b.sync(), "instructions/default.md", []string{b.targetOf("claude"), b.targetOf("antigravity")}, []string{})
}

func TestARealProblemStillShowsBesideDifferingCopies(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Mine.\n", ".gemini/GEMINI.md": "Other.\n"})
	elsewhere := filepath.Join(t.TempDir(), "review")
	write(t, filepath.Join(elsewhere, "SKILL.md"), skill)
	if err := os.RemoveAll(b.path(".claude/skills/review")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, b.path(".claude/skills/review")); err != nil {
		t.Fatal(err)
	}
	report := b.sync()
	if len(report.Problems) != 1 || !strings.Contains(report.Problems[0], "links to") {
		t.Fatalf("only the link should be a problem, got %v", report.Problems)
	}
	if change := b.changes()[ChangeID(b.MachineID(), "instructions/default.md")]; len(change.Next) != 1 {
		t.Fatalf("the differing copies should still wait as one change, got %+v", change)
	}
}

// In an empty library a second instructions file waits under its own name. Once another
// machine's default is accepted, it waits behind the first copy on the default.md change.
func TestASecondInstructionsFileMovesBehindTheDefault(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/CLAUDE.md": "One.\n", ".gemini/GEMINI.md": "Two.\n"})
	own := ChangeID(a.MachineID(), "instructions/alpha-antigravity.md")
	if _, waiting := a.changes()[own]; !waiting {
		t.Fatalf("the second file should wait under its own name, got %v", a.changes())
	}
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Three.\n"})
	b.must(b.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	a.waitingCopy(a.sync(), "instructions/default.md", []string{a.targetOf("claude")}, []string{a.targetOf("antigravity")})
	if _, waiting := a.changes()[own]; waiting {
		t.Fatal("the file now waits behind the default, so its own row should go")
	}
}

// Issue #177 pins what happens today: once another machine accepts the first copy and rolls it
// back, the copy queued behind it is never offered. The tool still lists it as its own.
func TestAQueuedCopyAfterARollbackStaysListedAsTheToolsOwn(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{
		".claude/skills/extra/SKILL.md": "---\nname: extra\ndescription: One.\n---\n",
		".codex/skills/extra/SKILL.md":  "---\nname: extra\ndescription: Two.\n---\n",
	})
	codex := b.targetOf("codex")
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/extra")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	report := b.sync()
	if len(report.Problems) != 0 || report.Waiting != 0 {
		t.Fatalf("nothing waits and nothing is a problem, got %v and %d waiting", report.Problems, report.Waiting)
	}
	for _, machine := range b.Overview().Machines {
		for _, target := range machine.Targets {
			if target.ID == codex && slices.Contains(target.Own, "skills/extra") {
				return
			}
		}
	}
	t.Fatal("Codex should still list skills/extra as its own")
}
