package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAnUnreachableRepositoryIsNamedInTheReport(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", nil)
	testutil.NoError(t, os.RemoveAll(w.remote))
	report := a.sync()
	if report.Online || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "does not appear to be a git repository") {
		t.Fatalf("the report should say the repository is gone, got %+v", report)
	}
}

func TestTheNextRepositoryCheckRetriesAnUnreportedEdit(t *testing.T) {
	for _, remote := range []string{"url", "pushurl"} {
		t.Run(remote, func(t *testing.T) {
			w, a := testLibrary(t)
			b := w.machine("beta", nil)
			a.sync()
			testutil.Require(t, !a.RemoteChanged(t.Context()), "nothing changed since the last sync")

			key := "remote.origin." + remote
			a.git("config", key, w.remote+".offline")
			a.write(claudeRules, "Edited offline.\n")
			if report := a.sync(); len(report.Problems) == 0 || report.Waiting != 1 {
				t.Fatalf("expected one waiting edit and a connection problem, got %+v", report)
			}
			a.git("config", key, w.remote)
			testutil.Require(t, a.RemoteChanged(t.Context()), "the next repository check skipped the unsent edit")
			a.sync()
			testutil.Check(t, !a.RemoteChanged(t.Context()), "this machine's own report triggered another sync")
			testutil.Require(t, b.RemoteChanged(t.Context()), "beta missed the edit")
			b.sync()
			id := a.changeID(defaultRules)
			b.expectPending(id, true)
		})
	}
}

// Auto mode waits the quiet period from when the machine first saw an edit, so an edit
// restored with an old modification time still waits.
func TestAutoModeWaitsForAnEditRestoredWithAnOldTime(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	path := a.path(claudeEntry)
	write(t, path, skill+"Restored from a backup.\n")
	old := a.env.Now().Add(-time.Hour)
	a.must(os.Chtimes(path, old, old))
	a.sync()
	a.expectPending(a.changeID(reviewDir), true)

	a.elapse(a.env.Quiet + time.Second)
	a.sync()
	if len(a.changes()) != 0 || !strings.Contains(a.read(claudeEntry), "Restored from a backup.") {
		t.Fatalf("auto mode should accept the edit once it sat for the quiet period: %+v", a.changes())
	}
}

func TestADecisionAnotherMachineCantCarryOutIsRefusedWhereItIsMade(t *testing.T) {
	w, a := testLibrary(t)
	// The library has notes and plan folders with no SKILL.md file, which beta doesn't count as skills.
	clone := t.TempDir()
	run(t, clone, "git", "clone", "--quiet", w.remote, ".")
	write(t, filepath.Join(clone, "skills", "notes", "README.md"), "Notes.\n")
	write(t, filepath.Join(clone, "skills", "plan", "SKILL.md", "example.md"), "Example.\n")
	run(t, clone, "git", "add", "--", "skills")
	run(t, clone, "git", "-c", "user.name=Alpha", "-c", "user.email=alpha@example.net", "commit", "--quiet", "-m", "Add notes")
	run(t, clone, "git", "push", "--quiet", "origin", "main")
	b := w.machine("beta", map[string]string{
		".claude/skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy.\n---\n",
		".claude/skills/notes/SKILL.md":  "---\nname: notes\ndescription: Notes.\n---\n",
		".claude/skills/plan/SKILL.md":   "---\nname: plan\ndescription: Plan.\n---\n",
	})
	b.write(claudeEntry, skill+"From beta.\n")
	b.sync()
	a.sync()
	if err := a.KeepLocal([]string{b.changeID(reviewDir)}, nil); err == nil {
		t.Fatal("alpha sent a keep for an edit, which beta can't carry out")
	}
	if err := a.Discard([]string{b.changeID("skills/deploy")}, nil); err == nil {
		t.Fatal("alpha sent a discard for a skill the library doesn't have, which beta can't carry out")
	}
	for _, name := range []string{"notes", "plan"} {
		if err := a.Discard([]string{b.changeID("skills/" + name)}, nil); err == nil {
			t.Fatalf("alpha sent a discard for %s, a folder with no SKILL.md file, which beta doesn't count as a skill", name)
		}
	}
	b.cleanSync()
}
