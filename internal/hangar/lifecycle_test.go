package hangar

import (
	"os"
	"strings"
	"testing"
)

func TestAnUnreachableRepositoryIsNamedInTheReport(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	if err := os.RemoveAll(w.remote); err != nil {
		t.Fatal(err)
	}
	report := a.sync()
	if report.Online || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "does not appear to be a git repository") {
		t.Fatalf("the report should say the repository is gone, got %+v", report)
	}
}

func TestTheNextRepositoryCheckRetriesAnUnreportedEdit(t *testing.T) {
	for _, remote := range []string{"url", "pushurl"} {
		t.Run(remote, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", nil)
			a.sync()
			if a.RemoteChanged(t.Context()) {
				t.Fatal("nothing changed since the last sync")
			}

			key := "remote.origin." + remote
			run(t, a.Folder(), "git", "config", key, w.remote+".offline")
			write(t, a.path(".claude/CLAUDE.md"), "Edited offline.\n")
			if report := a.sync(); len(report.Problems) == 0 || report.Waiting != 1 {
				t.Fatalf("expected one waiting edit and a connection problem, got %+v", report)
			}
			run(t, a.Folder(), "git", "config", key, w.remote)
			if !a.RemoteChanged(t.Context()) {
				t.Fatal("the next repository check skipped the unsent edit")
			}
			a.sync()
			if a.RemoteChanged(t.Context()) {
				t.Error("this machine's own report triggered another sync")
			}
			if !b.RemoteChanged(t.Context()) {
				t.Fatal("beta missed the edit")
			}
			b.sync()
			id := ChangeID(a.MachineID(), "instructions/default.md")
			if _, waiting := b.changes()[id]; !waiting {
				t.Fatal("the edit didn't reach beta for review")
			}
		})
	}
}
