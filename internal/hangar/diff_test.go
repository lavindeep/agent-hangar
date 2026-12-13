package hangar

import (
	"os"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSingleFileReviewIncludesTheExecutableBit(t *testing.T) {
	requireExecBit(t)
	a := newWorld(t).library()
	path := a.libraryPath(defaultRules)
	id := a.changeID(defaultRules)
	a.must(os.Chmod(path, 0o755))
	a.sync()
	version := a.changes()[id].Version
	diff, err := a.ChangeDiff(id, version)
	a.must(err)
	if version == "" || len(diff.Files) != 1 || diff.Files[0].Mode != "+x" || diff.Files[0].Patch != "" {
		t.Fatalf("expected only the executable bit to change: %+v", diff.Files)
	}
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: version}, false))
	testutil.Require(t, len(a.changes()) == 0, "the accepted executable file is still waiting")
	write(t, path, "Edited.\n")
	a.sync()
	// The previous report still names the executable base if the
	// machine's local record has only the blob.
	l, err := a.loadLocal()
	a.must(err)
	seen := l.Seen[defaultRules]
	seen.Base = a.rev(a.head() + ":" + defaultRules)
	l.Seen[defaultRules] = seen
	a.must(a.saveLocal(l))
	a.sync()
	change := a.changes()[id]
	testutil.Require(t, !change.Stale && change.Version != "", "the executable base has not changed: %+v", change)
	a.must(os.Chmod(path, 0o644))
	if err := a.AcceptAt(a.head(), []string{id}, map[string]string{id: change.Version}, false); err == nil {
		t.Fatal("accepted a mode change that was missing from the reviewed edit")
	}
}

func TestBlobOnlyBaseNeedsAnUnambiguousMode(t *testing.T) {
	requireExecBit(t)
	w, a := testLibrary(t)
	path := a.libraryPath(defaultRules)
	write(t, path, "Executable instructions.\n")
	a.must(os.Chmod(path, 0o755))
	a.syncAndAccept(defaultRules)
	b := w.claude("beta")
	id := b.changeID(defaultRules)
	b.edit(defaultRules, "Beta's draft.\n")
	b.sync()
	blob := b.rev(b.head() + ":" + defaultRules)
	oldReport := func() {
		var state machineState
		b.must(readJSON(b.statePath(), &state))
		state.Version = 1
		state.Pending[0].Base = blob
		state.Pending[0].Version = b.rev(state.Snapshot + ":" + defaultRules)
		b.must(writeJSON(b.statePath(), state))
		l := b.readLocal()
		seen := l.Seen[defaultRules]
		seen.Base, seen.Version = blob, state.Pending[0].Version
		l.Seen[defaultRules] = seen
		b.must(b.saveLocal(l))
	}
	oldReport()
	if c := b.changes()[id]; c.Stale || c.Version == "" {
		t.Fatalf("the older report should still match the executable file: %+v", c)
	} else if _, err := b.ChangeDiff(id, c.Version); err != nil {
		t.Fatalf("couldn't open the unchanged executable upload: %v", err)
	}
	b.sync()
	if c := b.changes()[id]; c.Stale || c.Version == "" {
		t.Fatalf("the base only existed as an executable file: %+v", c)
	}

	a.must(os.Chmod(path, 0o644))
	a.syncAndAccept(defaultRules)
	b.sync()
	// A previous release could have reported the edit again after
	// the library changed mode, with the same blob in both reports.
	oldReport()
	testutil.Require(t, b.changes()[id].Stale, "the blob alone cannot show whether the edit predates the chmod")
	a.must(a.SetMode("auto"))
	b.sync()
	if c := b.changes()[id]; !c.Stale || b.head() != a.head() {
		t.Fatalf("an ambiguous mode must still wait for review: %+v", c)
	}
}

func TestFoundAgentNeedsReviewAgainAfterChmod(t *testing.T) {
	requireExecBit(t)
	w := newWorld(t)
	const file = ".claude/agents/reviewer.md"
	a := w.machine("alpha", map[string]string{file: "Review the diff.\n"})
	id := a.changeID("agents/reviewer.md")
	before := a.changes()[id]
	a.must(os.Chmod(a.path(file), 0o755))
	if err := a.AcceptAt(a.head(), []string{id}, map[string]string{id: before.Version}, false); err == nil {
		t.Fatal("accepted an executable agent after reviewing a plain file")
	}
	a.sync()
	after := a.changes()[id]
	if after.Version == "" || after.Version == before.Version || after.Comparison == before.Comparison {
		t.Fatalf("the chmod should change both the version and the comparison: %+v", after)
	}
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: after.Version}, false))
	info, err := os.Stat(a.path(file))
	a.must(err)
	testutil.Require(t, a.isLink(file) && info.Mode()&0o100 != 0, "the accepted agent should link to an executable file")
}

func TestTheDiffShowsExecutableFiles(t *testing.T) {
	requireExecBit(t)
	a := newWorld(t).library()
	script := a.path(".claude/skills/review/run.sh")
	write(t, script, "#!/bin/sh\nexit 0\n")
	testutil.NoError(t, os.Chmod(script, 0o755))
	a.sync()
	id := a.changeID(reviewDir)
	diff, err := a.ChangeDiff(id, "")
	if err != nil || len(diff.Files) != 1 || diff.Files[0].Status != "added" || diff.Files[0].Mode != "+x" {
		t.Fatalf("the diff should show that the new script is executable: %+v %v", diff, err)
	}
	a.accept(id)
	testutil.NoError(t, os.Chmod(script, 0o644))
	a.sync()
	diff, err = a.ChangeDiff(id, "")
	if err != nil || len(diff.Files) != 1 || diff.Files[0].Mode != "-x" || diff.Files[0].Patch != "" {
		t.Fatalf("the diff should show only that run.sh stops being executable: %+v %v", diff, err)
	}
}

func TestReadingThisMachinesDiffChangesNothingOnDisk(t *testing.T) {
	a := newWorld(t).library()
	a.write(claudeEntry, skill+"Then run the tests.\n")
	a.sync()
	a.must(os.Remove(a.path(codexRules)))

	diff, err := a.ChangeDiff(a.changeID(reviewDir), "")
	if err != nil || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "+Then run the tests.") {
		t.Fatalf("alpha should see its own edit: %v %+v", err, diff)
	}
	testutil.Missing(t, a.path(codexRules))
}
