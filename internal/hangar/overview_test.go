package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverviewReadsTheAcceptedSkillsAndEachMachinesPendingVersions(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{
		"skills/write/SKILL.md": "---\nname: write\ndescription: Write a guide.\n---\n",
	})
	if _, err := a.ImportLink(repo + "#skills/write"); err != nil {
		t.Fatal(err)
	}
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/write")}, nil))
	b := w.machine("beta", map[string]string{
		".claude/CLAUDE.md":              "Beta's rules.\n",
		".claude/skills/review/SKILL.md": skill + "Check tests.\n",
		".claude/skills/new/SKILL.md":    skill,
	})
	write(t, a.path(".claude/skills/write/SKILL.md"), skill)
	a.sync()

	page := a.Overview()
	items := page.Library.Skills
	if len(items) != 2 || items[0].Description != "Review a change." || items[0].Source != nil ||
		items[1].Description != "Write a guide." || items[1].Source == nil || items[1].Source.Path != "skills/write" {
		t.Fatalf("accepted skills mixed up with edits or missing sources: %+v", items)
	}
	if len(page.Changes) != 4 {
		t.Fatalf("expected alpha's edit and beta's three files, got %+v", page.Changes)
	}
	for _, change := range page.Changes {
		offered, rest, ok := strings.Cut(change.Version, ":")
		accepted, _, _ := strings.Cut(rest, ":")
		want := a.rev("origin/main:" + change.Item)
		if !ok || accepted != want || change.InLibrary != (want != "") || offered != a.rev(pendingRef(change.Machine)+":"+change.Item) {
			t.Errorf("wrong versions for %s: %s", change.ID, change.Version)
		}
		if change.Item != "skills/write" && change.Machine != b.MachineID() {
			t.Errorf("expected beta's copy of %s", change.Item)
		}
	}
}

func TestReadOverviewChecksReportsAndRequests(t *testing.T) {
	a := newWorld(t).machine("alpha", nil)
	set := func(ref, name, data string) {
		t.Helper()
		commit, err := a.fileCommit(name, []byte(data))
		a.must(err)
		run(t, a.Folder(), "git", "update-ref", ref, commit)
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
	a.must(os.Remove(a.libraryPath("instructions/default.md")))
	a.sync()
	if page, err := a.ReadOverview(); err != nil || len(page.Changes) != 1 || !strings.HasPrefix(page.Changes[0].Version, "deleted:") {
		t.Fatalf("expected a pending deletion: %+v, %v", page.Changes, err)
	}
	// A commit can still resolve when its tree is missing.
	commit, err := a.fileCommit("other", []byte("new content"))
	a.must(err)
	run(t, a.Folder(), "git", "update-ref", originRef, commit)
	hideObject(t, a, commit+"^{tree}")
	if _, err := a.ReadOverview(); err == nil || !strings.Contains(err.Error(), "git ls-tree") {
		t.Errorf("expected a tree read error, got %v", err)
	}
	run(t, a.Folder(), "git", "update-ref", "-d", originRef)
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
