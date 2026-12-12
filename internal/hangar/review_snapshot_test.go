package hangar

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestRemoteDecisionRequiresAReceiverThatChecksTheReview(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{claudeEntry: skill + "Local draft.\n"})
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Version = 1
	l := b.readLocal()
	b.must(b.report(survey{State: old, Snapshot: old.Snapshot}, &l))
	const local = defaultRules
	a.edit(local, "Keep this draft.\n")
	a.sync()
	id := b.changeID(reviewDir)
	a.expectPending(id, true)
	check := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "beta") || !strings.Contains(err.Error(), "Update") {
			t.Fatalf("expected an update instruction for beta, got %v", err)
		}
	}
	check(a.KeepLocal([]string{id}, nil))
	check(a.Discard([]string{id, a.changeID(local)}, nil))
	_, err := a.sendRequests(b.MachineID(), request{Action: "discard", Item: reviewDir})
	check(err)
	if len(a.readRequests(b.MachineID())) != 0 || a.read(claudeRules) != "Keep this draft.\n" {
		t.Fatal("a decision took effect before the receiver was checked")
	}
	b.sync()
	a.keep(id)
	b.sync()
	b.expectPending(id, false)
}

func TestOfferAgainChecksTheLatestLibraryBeforeClearingAKeep(t *testing.T) {
	w, a := testLibrary(t)
	const copy = skill + "New version.\n"
	b := w.machine("beta", map[string]string{claudeEntry: copy})
	b.keep(b.changeID(reviewDir))
	a.edit(reviewEntry, copy)
	a.syncAndAccept(reviewDir)
	testutil.Require(t, b.OfferAgain(b.MachineID(), reviewDir) != nil, "the matching file cannot generate another offer")
	if !slices.Contains(b.readLocal().KeepLocal, reviewDir) || b.isLink(".claude/skills/review") || b.head() != a.head() {
		t.Fatal("the newest library should leave the matching kept copy in place")
	}
}

func TestDeletingSkillEntryPointLeavesOtherFilesAndRemovesLinks(t *testing.T) {
	a, b := newWorld(t).pair()
	id := a.changeID(reviewDir)
	a.edit(reviewDir+"/notes.md", "Keep these notes.\n")
	a.sync()
	a.accept(id)
	b.sync()
	a.must(os.Remove(a.libraryPath(reviewEntry)))
	a.sync()
	c := a.changes()[id]
	if !c.RemovesSkill || strings.HasPrefix(c.Version, "deleted:") || !slices.Contains(c.ReceivingTargets, b.MachineID()+"/claude") {
		t.Fatalf("expected removal of the skill link but not the folder: %+v", c)
	}
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: c.Version}, false))
	b.sync()
	testutil.Require(t, !b.isLink(".claude/skills/review") && b.rev(b.head()+":"+reviewDir+"/notes.md") != "", "the result should match the preview")
}

func TestReviewedBatchRefusesChangedSharing(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.edit(reviewEntry, skill+"Draft.\n")
	a.edit(defaultRules, "Another draft.\n")
	a.sync()
	review := a.Overview()
	versions := map[string]string{}
	var ids []string
	for _, c := range review.Changes {
		if c.Machine == a.MachineID() {
			ids = append(ids, c.ID)
			versions[c.ID] = c.Version
			if !slices.Contains(c.Reaches, b.MachineID()) {
				t.Fatalf("%s should reach beta before the rule changes", c.Item)
			}
		}
	}
	testutil.Require(t, len(ids) == 2, "waiting = %v", ids)
	b.must(b.AssignOnly("skill", "review", []string{"machine:" + a.MachineID()}))
	after := b.head()
	var stale *StaleChangeError
	if err := a.AcceptAt(review.History[0].Commit, ids, versions, false); !errors.As(err, &stale) {
		t.Fatalf("expected a stale review with no published changes, got %v", err)
	}
	b.sync()
	testutil.Require(t, b.head() == after && b.read(claudeRules) == "Be brief.\n", "the stale batch published part of the selection")
}

func TestDiscardPreviewNamesToolsWithNoReplacement(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
	const file = ".codex/skills/review/SKILL.md"
	b := w.machine("beta", map[string]string{file: skill + "Local.\n"})
	a.sync()
	id := b.changeID(reviewDir)
	check := func(queued bool) {
		t.Helper()
		change := a.changes()[id]
		if (change.Request != nil) != queued || !slices.Equal(change.Unassigned, []string{b.MachineID() + "/codex"}) {
			t.Fatalf("expected Codex to be excluded before and after queuing: %+v", change)
		}
	}
	check(false)
	a.discard(id)
	check(true)
	b.sync()
	if _, err := os.Lstat(b.path(file)); !os.IsNotExist(err) || b.backupOf(file) != skill+"Local.\n" {
		t.Fatalf("excluded copy should have moved to the backup: %v", err)
	}
}

func TestReviewedCopyRequiresTheSameTools(t *testing.T) {
	w, a := testLibrary(t)
	const copy = skill + "Local.\n"
	b := w.machine("beta", map[string]string{claudeEntry: copy})
	a.sync()
	id := b.changeID(reviewDir)
	head := a.head()
	version := a.changes()[id].Version
	b.write(".codex/skills/review/SKILL.md", copy)
	b.sync()

	if err := a.AcceptAt(head, []string{id}, map[string]string{id: version}, false); err == nil {
		t.Fatal("accepted a copy after a new tool started using it")
	}
	testutil.Require(t, a.KeepLocal([]string{id}, map[string]string{id: version}) != nil, "kept the copy in a tool the owner never reviewed")
	testutil.Require(t, a.head() == head && a.read(claudeEntry) == skill, "the stale review changed the library")
}

func TestConcurrentDecisionsKeepTheFirstRequest(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".claude/" + reviewEntry: skill + "Local draft.\n"})
	c := w.machine("gamma", map[string]string{".codex/x": ""})
	a.sync()
	state, err := a.receiver(b.MachineID())
	a.must(err)
	p, ok := findPending(state.Pending, reviewDir)
	testutil.Require(t, ok, "missing local draft")
	keep := request{Action: "keep-local", Item: reviewDir, Version: p.Version}
	keep.Review, err = a.requestReview(originRef, keep, p)
	a.must(err)

	// The other dashboard sent its decision between review and push.
	c.discard(b.changeID(reviewDir))
	if _, err := a.sendRequests(b.MachineID(), keep); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatalf("expected the sender to report the pending decision, got %v", err)
	}
	if sent := a.readRequests(b.MachineID()); len(sent) != 1 || sent[0].Action != "discard" {
		t.Fatalf("replaced the other dashboard's decision: %+v", sent)
	}

	// A broken queue must not look empty to either writer.
	ref := requestsRef(b.MachineID())
	sent, err := a.pushRequests(ref, a.rev(ref), []request{{}})
	a.must(err)
	testutil.Require(t, sent, "couldn't set up the unreadable queue")
	broken := a.rev(ref)
	if _, err := a.sendRequests(b.MachineID(), keep); err == nil || a.rev(ref) != broken {
		t.Fatalf("sender replaced an unreadable queue: %v", err)
	}
	b.must(b.fetch())
	if _, problems := b.runRequests(&local{}, survey{}); len(problems) == 0 || b.rev(ref) != broken {
		t.Fatalf("receiver cleared an unreadable queue: %v", problems)
	}
}

func TestQueuedKeepNeedsTheSameToolsAndBlocksAccept(t *testing.T) {
	w, a := testLibrary(t)
	const file = reviewEntry
	b := w.machine("beta", map[string]string{".claude/" + file: skill + "Draft.\n"})
	a.sync()
	id := b.changeID(reviewDir)
	a.must(a.KeepLocal([]string{id}, map[string]string{id: a.changes()[id].Version}))
	queued := a.changes()[id]
	if queued.Request == nil || a.AcceptAt(a.head(), []string{id}, map[string]string{id: queued.Version}, false) == nil {
		t.Fatal("a pending Keep should prevent accepting the same offer")
	}
	b.write(".codex/"+file, skill+"Draft.\n")
	b.sync()
	if c := b.changes()[id]; c.Request != nil || len(c.LiveOn) != 2 {
		t.Fatalf("both copies should wait for a new decision: %+v", c)
	}
}

func TestQueuedRemovalCannotTurnIntoAReplacement(t *testing.T) {
	a, b := newWorld(t).pair()
	const item = "instructions/extra.md"
	b.edit(item, "Draft.\n")
	b.sync()
	a.sync()
	id := b.changeID(item)
	a.discardListed(id)
	a.edit(item, "Published elsewhere.\n")
	a.syncAndAccept(item)
	b.sync()
	data, err := os.ReadFile(b.libraryPath(item))
	b.must(err)
	testutil.Require(t, string(data) == "Draft.\n" && b.changes()[id].Request == nil, "the replacement needs a new decision")
}

func TestUseLibraryCopyCannotTurnIntoRemoval(t *testing.T) {
	for _, step := range []string{"before review arrives", "while queued", "new link"} {
		t.Run(step, func(t *testing.T) {
			w, a := testLibrary(t)
			const item = reviewDir
			const dir = ".codex/skills/review"
			const draft = skill + "Local.\n"
			b := w.machine("beta", map[string]string{dir + "/SKILL.md": draft})
			a.sync()
			id := b.changeID(item)
			versions := map[string]string{id: a.changes()[id].Version}
			if step == "before review arrives" {
				a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
				testutil.Require(t, a.Discard([]string{id}, versions) != nil, "the outdated replacement was sent")
			} else {
				a.must(a.Discard([]string{id}, versions))
				if step == "new link" {
					b.must(os.Symlink("SKILL.md", b.path(dir+"/alias")))
				} else {
					a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
				}
			}
			b.sync()
			if b.isLink(dir) || b.read(dir+"/SKILL.md") != draft || len(b.readRequests(b.MachineID())) != 0 {
				t.Fatal("a changed copy or assignment needs a new decision")
			}
			if c := b.changes()[id]; c.Item == "" || c.Request != nil {
				t.Fatal("the local draft should wait for review again")
			}
		})
	}
}

func TestProposalReviewedFromARecipientAfterItsLocalCopyAppears(t *testing.T) {
	w := newWorld(t)
	const file = claudeEntry
	a := w.machine("alpha", map[string]string{file: skill})
	b := w.claude("beta")
	b.sync()
	id := a.changeID(reviewDir)
	change := b.changes()[id]
	testutil.Require(t, slices.Contains(change.Reaches, b.MachineID()), "expected the original preview to include beta: %+v", change)
	before := b.head()
	b.write(file, skill+"My own work.\n")
	var stale *StaleChangeError
	err := b.AcceptAt(before, []string{id}, map[string]string{id: change.Version}, false)
	if !errors.As(err, &stale) {
		t.Errorf("expected stale, got %v, library moved %v, tool linked %v", err, b.head() != before, b.isLink(".claude/skills/review"))
	}
	if b.read(file) != skill+"My own work.\n" || b.head() != before {
		t.Fatal("changed the library or local file despite a changed recipient list")
	}
}
