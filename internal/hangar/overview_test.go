package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func hideObject(t *testing.T, a *machine, name string) {
	t.Helper()
	id := run(t, a.Folder(), "git", "rev-parse", "--verify", name)
	path := filepath.Join(a.Folder(), ".git", "objects", id[:2], id[2:])
	a.must(os.Rename(path, path+".missing"))
}
