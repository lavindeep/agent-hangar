package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestDeliveryNoteNamesOnlyReceivingTools(t *testing.T) {
	overview := api.Overview{Machines: []api.Machine{
		{ID: "a", Name: "alpha", Targets: []api.Target{{ID: "a/codex", Name: "Codex"}}},
		{ID: "b", Name: "beta", Targets: []api.Target{
			{ID: "b/claude", Name: "Claude Code"},
			{ID: "b/codex", Name: "Codex"},
		}},
		{ID: "g", Name: "gamma", Targets: []api.Target{{ID: "g/antigravity", Name: "Antigravity"}}},
	}}
	change := api.Change{Machine: "a", Reaches: []string{"b", "g"}, LocalTargets: []string{"a/codex"}}
	for _, tc := range []struct {
		targets []string
		want    string
	}{
		{[]string{"b/claude", "g/antigravity"}, "This also goes to gamma, plus Claude Code on beta and Codex on alpha."},
		{[]string{"b/codex", "g/antigravity"}, "This also goes to gamma, plus Codex on beta and Codex on alpha."},
		{nil, "This also goes to beta and gamma, plus Codex on alpha."},
	} {
		change.ReceivingTargets = tc.targets
		if got := deliveryNote(overview, change); got != tc.want {
			t.Errorf("targets %v: got %q, want %q", tc.targets, got, tc.want)
		}
	}
}

func TestDiscardNamesTheBackupForADeletedFileWithStagedEdits(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	dir := os.Getenv("HANGAR_DIR")
	library := filepath.Join(dir, "library")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = library
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	const item = "instructions/work.md"
	path := filepath.Join(library, item)
	put(t, path, "Original.\n")
	git("add", "--", item)
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "Add instructions")
	git("push", "origin", "HEAD:main")
	write(t, path, "Staged.\n")
	git("add", "--", item)
	testutil.NoError(t, os.Remove(path))
	status("sync")
	text := status("discard", item)
	testutil.Require(t, strings.Contains(text, filepath.Join(dir, "backup.zip")), "missing the staged copy's backup location: %s", text)
}

// Rolling back an add takes the item off every machine, so the question says so first.
func TestLeavingNoteSaysWhatARollbackTakesOff(t *testing.T) {
	beta := "m_beta"
	names := map[string]string{beta: "beta"}
	files := func(status string, paths ...string) api.Diff {
		var diff api.Diff
		for _, path := range paths {
			diff.Files = append(diff.Files, api.DiffFile{Path: path, Status: status})
		}
		return diff
	}
	for _, tc := range []struct {
		items []string
		diff  api.Diff
		want  string
	}{
		{[]string{"skills/pdf"}, files("added", "skills/pdf/SKILL.md", "skills/pdf/run.sh"),
			"skills/pdf leaves every machine, beta too. Where a tool has it, the machine saves a copy to backup.zip first."},
		{[]string{"instructions/work.md", "hangar.toml"},
			api.Diff{Files: []api.DiffFile{{Path: "hangar.toml", Status: "modified"}, {Path: "instructions/work.md", Status: "added"}}},
			"instructions/work.md leaves every machine, beta too. Where a tool has it, the machine saves a copy to backup.zip first. The tools set to read it go back to what the library gave them before, which may be no instructions file."},
		{[]string{"skills/pdf"}, files("modified", "skills/pdf/SKILL.md"), ""},
		{[]string{"settings/claude.json"}, files("added", "settings/claude.json"), ""},
	} {
		entry := api.HistoryEntry{Items: tc.items, Machine: &beta}
		if got := leavingNote(entry, tc.diff, names); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.items, got, tc.want)
		}
	}
}

// A change number names the row that hangar changes printed. Once that row's content
// changes, the number no longer names anything the owner saw.
func TestANumberRefusesARowThatChangedSinceTheList(t *testing.T) {
	root := t.TempDir()
	cliHome(t, filepath.Join(root, "home"), filepath.Join(root, "hangar"))
	remote := filepath.Join(root, "remote.git")
	testutil.InitRemote(t, remote)
	must := func(args ...string) {
		t.Helper()
		if err := run(args); err != nil {
			t.Fatalf("hangar %v: %v", args, err)
		}
	}
	path := filepath.Join(root, "hangar", "library", "settings", "claude.json")
	edit := func(content string) {
		t.Helper()
		put(t, path, content)
	}
	must("init", "--no-service", "--name", "alpha", remote)
	edit(`{"model":"shown"}`)
	must("sync")
	must("changes")
	if err := run([]string{"keep", "1"}); err == nil || !strings.Contains(err.Error(), "can't stay on one machine") || strings.Contains(err.Error(), "hangar sync") {
		t.Errorf("an ineligible change doesn't need a fresh list: %v", err)
	}

	// Until the next sync, diff 1 shows what that sync saw, which is the row the list showed.
	edit(`{"model":"never shown, and longer"}`)
	must("diff", "1")
	if err := run([]string{"discard", "1"}); err == nil || !strings.Contains(err.Error(), "hangar sync") || !strings.Contains(err.Error(), "hangar changes again") {
		t.Fatalf("an edit since the last sync needs a fresh list: %v", err)
	}
	must("sync")
	testutil.ErrorContains(t, run([]string{"discard", "1"}), "hangar changes again")
	testutil.File(t, path, `{"model":"never shown, and longer"}`)

	// A name instead of a number decides on what the last sync showed, too.
	edit(`{"model":"newest, never shown"}`)
	testutil.Require(t, run([]string{"discard", "settings/claude.json"}) != nil, "discard by name acted on content no sync had shown")
	testutil.File(t, path, `{"model":"newest, never shown"}`)
}

func TestChangesNamesWhatStillNeedsTheOwner(t *testing.T) {
	now := time.Now()
	overview := api.Overview{CheckedAt: &now, Machines: []api.Machine{{Name: "alpha", Self: true}}}
	testutil.CheckEqual(t, changeSummary(overview), "The saved reports show no changes.")
	overview.Machines = append(overview.Machines,
		api.Machine{Name: "beta", Behind: true},
		api.Machine{Name: "gamma", Behind: true, Problems: []string{"couldn't write settings.json."}},
	)
	for _, changes := range [][]api.Change{nil, {{Item: "skills/review"}}} {
		overview.Changes = changes
		got := changeSummary(overview)
		for _, want := range []string{"gamma needs you", "1 machine hasn't caught up", "hangar status", "hangar sync"} {
			testutil.Check(t, strings.Contains(got, want), "missing %q in %q", want, got)
		}
		if strings.Contains(got, "no changes") != (len(changes) == 0) {
			t.Errorf("wrong summary for %d changes: %q", len(changes), got)
		}
	}
}

func TestMissingOrOldSyncDoesNotGiveTheAllClear(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	self := []api.Machine{{Self: true}}
	for _, overview := range []api.Overview{{}, {Machines: self}, {Machines: self, CheckedAt: &old}} {
		if got := changeSummary(overview); !strings.Contains(got, "hangar sync") || strings.Contains(got, "No changes were waiting") {
			t.Errorf("missing warning: %q", got)
		}
	}
}
