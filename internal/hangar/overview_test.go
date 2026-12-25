package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestOverviewReadsTheAcceptedSkillsAndEachMachinesPendingVersions(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"skills/write/SKILL.md": "---\nname: write\ndescription: Write a guide.\n---\n",
	})
	a.importLink(repo + "#skills/write")
	a.accept(a.changeID("skills/write"))
	b := w.machine("beta", map[string]string{
		claudeRules:                   "Beta's rules.\n",
		claudeEntry:                   skill + "Check tests.\n",
		".claude/skills/new/SKILL.md": skill,
	})
	a.write(".claude/skills/write/SKILL.md", skill)
	a.sync()

	page := a.Overview()
	items := page.Library.Skills
	if len(items) != 2 || items[0].Description != "Review a change." || items[0].Source != nil ||
		items[1].Description != "Write a guide." || items[1].Source == nil || items[1].Source.Path != "skills/write" {
		t.Fatalf("accepted skills mixed up with edits or missing sources: %+v", items)
	}
	testutil.Require(t, len(page.Changes) == 4, "expected alpha's edit and beta's three files, got %+v", page.Changes)
	for _, change := range page.Changes {
		offered, rest, ok := strings.Cut(change.Version, ":")
		accepted, _, _ := strings.Cut(rest, ":")
		want := a.rev("origin/main:" + change.Item)
		if !ok || accepted != want || change.InLibrary != (want != "") || offered != a.rev(pendingRef(change.Machine)+":"+change.Item) {
			t.Errorf("wrong versions for %s: %s", change.ID, change.Version)
		}
		testutil.Check(t, change.Item == "skills/write" || change.Machine == b.MachineID(), "expected beta's copy of %s", change.Item)
	}
}

func TestReadOverviewChecksReportsAndRequests(t *testing.T) {
	a := newWorld(t).machine("alpha", nil)
	set := func(ref, name, data string) {
		t.Helper()
		commit, err := a.fileCommit(name, []byte(data))
		a.must(err)
		a.git("update-ref", ref, commit)
	}
	for _, report := range []string{"null", "{}", `{"id":"gamma","pending":[]}`, `{"id":"beta"}`, `{"id":"beta","pending":null}`, `{"id":"beta","pending":[{}]}`, `{"id":"beta","pending":[{"item":"skills/write","origin":"edit","version":null}]}`} {
		set(stateRef("beta"), "state.json", report)
		if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), "machine report") {
			t.Errorf("expected a report error for %s, got %v", report, err)
		}
	}
	set(stateRef("beta"), "state.json", `{"id":"beta","name":"Beta","pending":[{"item":"skills/write","origin":"found","held":true}]}`)
	for _, list := range []string{"null", "[{}]"} {
		set(requestsRef("beta"), "requests.json", list)
		if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), "pending decisions") {
			t.Errorf("expected a decision error for %s, got %v", list, err)
		}
	}
	set(requestsRef("beta"), "requests.json", `[{"action":"offer","item":"skills/review"}]`)
	if page, err := a.ReadOverview(); err != nil || len(page.Machines) != 2 {
		t.Fatalf("an older report and a versionless offer should work: %v", err)
	}
}

func TestReadOverviewReportsBrokenRefs(t *testing.T) {
	a := newWorld(t).machine("alpha", nil)
	for _, ref := range []string{stateRef("beta"), requestsRef("beta")} {
		path := filepath.Join(a.Folder(), ".git", ref)
		write(t, path, "broken\n")
		if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), ref) {
			t.Errorf("expected an error naming %s, got %v", ref, err)
		}
		a.must(os.Remove(path))
	}
}

func TestReadOverviewNeedsOriginToCheckADeletion(t *testing.T) {
	a := newWorld(t).library()
	a.must(os.Remove(a.libraryPath(defaultRules)))
	a.sync()
	if page, err := a.ReadOverview(); err != nil || len(page.Changes) != 1 || !strings.HasPrefix(page.Changes[0].Version, "deleted:") {
		t.Fatalf("expected a pending deletion: %+v, %v", page.Changes, err)
	}
	// A commit can still resolve when its tree is missing.
	commit, err := a.fileCommit("other", []byte("new content"))
	a.must(err)
	a.git("update-ref", originRef, commit)
	hideObject(t, a, commit+"^{tree}")
	if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), "git ls-tree") {
		t.Errorf("expected a tree read error, got %v", err)
	}
	a.git("update-ref", "-d", originRef)
	if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), originRef) {
		t.Errorf("expected a missing origin error, got %v", err)
	}
}

func TestReadOverviewReportsAnUnreadableManifestBlob(t *testing.T) {
	a := newWorld(t).machine("alpha", nil)
	hideObject(t, a, "HEAD:hangar.toml")
	if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), "git cat-file") {
		t.Errorf("expected a manifest read error, got %v", err)
	}
}

func TestOverviewRefreshesWhenWhatItReadsChanges(t *testing.T) {
	_, a := testLibrary(t)
	first := a.Overview()
	testutil.Require(t, len(first.Changes) == 0 && a.page.Load() != nil, "expected a saved overview with nothing waiting: %+v", first.Changes)

	// Other processes write these files and refs, so change them without the engine.
	var state machineState
	a.must(readJSON(a.statePath(), &state))
	state.Name = "renamed"
	a.must(writeJSON(a.statePath(), state))
	testutil.Check(t, a.Overview().Machines[0].Name == "renamed", "a new state.json didn't show")
	l := a.readLocal()
	checked := l.CheckedAt.Add(time.Hour)
	l.CheckedAt = &checked
	a.must(a.saveLocal(l))
	testutil.Check(t, a.Overview().CheckedAt.Equal(checked), "a new local.json didn't show")

	report, err := a.fileCommit("state.json", []byte(`{"id":"beta","name":"Beta","pending":[]}`))
	a.must(err)
	a.git("update-ref", stateRef("beta"), report)
	testutil.Check(t, len(a.Overview().Machines) == 2, "a new ref didn't show")
	path := filepath.Join(a.Folder(), ".git", stateRef("beta"))
	write(t, path, "broken\n")
	testutil.Check(t, len(a.Overview().Machines) == 1, "a broken ref didn't show")
	write(t, path, report+"\n")
	testutil.Check(t, len(a.Overview().Machines) == 2, "a repaired ref didn't show")

	a.git("checkout", "-q", "--detach")
	a.git("-c", "user.name=Alpha", "-c", "user.email=alpha@example.net", "commit", "-q", "--allow-empty", "-m", "detached")
	head := a.git("rev-parse", "HEAD")
	testutil.Check(t, a.Overview().History[0].Commit == head, "a detached HEAD didn't show")

	a.page.Store(nil)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if got := a.Overview(); len(got.Machines) != 2 || got.History[0].Commit != head {
				t.Error("a concurrent read returned another overview")
			}
		})
	}
	group.Wait()
}

func TestOverviewNeverReusesAFailedRead(t *testing.T) {
	_, a := testLibrary(t)
	restore := hideObject(t, a, "HEAD:"+reviewEntry)
	failed := a.Overview().Library.Skills[0]
	testutil.Check(t, failed.Description == "" && a.page.Load() == nil, "a failed read was saved: %+v", failed)
	restore()
	testutil.Check(t, a.Overview().Library.Skills[0].Description != "", "the restored skill didn't show")
}

// Comparing an older report's copy reads its file. When that fails, no error comes back.
func TestOverviewWithChangesWaitingIsNeverReused(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{claudeEntry: skill})
	w.machine("beta", map[string]string{claudeEntry: strings.ReplaceAll(skill, "\n", "\r\n")})
	a.sync()
	var old machineState
	a.must(readJSON(a.statePath(), &old))
	old.Pending[0].Comparison = ""
	a.must(writeJSON(a.statePath(), old))
	id := a.changeID(reviewDir)
	restore := hideObject(t, a, old.Snapshot+":"+reviewEntry)
	testutil.Check(t, a.changes()[id].Comparison == "", "the hidden file was still compared")
	restore()
	testutil.Check(t, a.changes()[id].Comparison != "", "the restored file wasn't compared")
}

func hideObject(t *testing.T, a *machine, name string) func() {
	t.Helper()
	id := run(t, a.Folder(), "git", "rev-parse", "--verify", name)
	path := filepath.Join(a.Folder(), ".git", "objects", id[:2], id[2:])
	a.must(os.Rename(path, path+".missing"))
	return func() { a.must(os.Rename(path+".missing", path)) }
}
