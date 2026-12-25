package hangar

import (
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// pushManifest changes hangar.toml on main without Agent Hangar, as a push from any clone can.
func (m *machine) pushManifest(text string) {
	m.t.Helper()
	m.git("fetch", "-q", "origin")
	m.git("reset", "-q", "--hard", "origin/main")
	m.stage(manifest.File, text)
	m.commitStaged("Change hangar.toml")
	m.git("push", "-q", "origin", "HEAD:main")
}

// While hangar.toml is invalid a machine can't tell which of its files wait. Decisions sent
// to it and its records stay, and run after the repair.
func TestDecisionsWaitWhileTheLibraryIsUnreadable(t *testing.T) {
	const mine, gone, late = "skills/mine", "skills/gone", "skills/late"
	named := func(item string) string {
		return strings.ReplaceAll(skill, "review", strings.TrimPrefix(item, "skills/"))
	}
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{
		claudeRules:                     "Beta's rules.\n",
		".claude/" + mine + "/SKILL.md": named(mine),
		".claude/" + gone + "/SKILL.md": named(gone),
		".claude/" + late + "/SKILL.md": named(late),
	})
	good, _ := a.show(a.head(), manifest.File)
	acceptAndRollBack := func(item string) {
		a.sync()
		a.accept(b.changeID(item))
		a.must(a.Rollback(a.Overview().History[0].Commit))
	}
	acceptAndRollBack(gone)
	b.sync()
	b.expectPending(b.changeID(gone), false)

	// Beta is off while the library takes and drops another of its files.
	acceptAndRollBack(late)
	a.keep(b.changeID(mine))
	a.discard(b.changeID(defaultRules))
	a.pushManifest("not [ toml")
	b.edit(reviewEntry, skill+"Beta's edit.\n")

	for range 2 {
		report := b.sync()
		testutil.Contains(t, strings.Join(report.Problems, "\n"), "hangar.toml isn't valid")
		b.expectPending(b.changeID(reviewDir), true)
		testutil.Require(t, b.read(claudeRules) == "Beta's rules.\n", "a decision ran against an unreadable library")
	}
	a.sync()
	for _, m := range a.Overview().Machines {
		if m.ID == b.MachineID() {
			testutil.Contains(t, strings.Join(m.Problems, "\n"), "hangar.toml isn't valid")
			testutil.Check(t, len(m.Targets) == 1, "beta's tools should stay listed: %+v", m.Targets)
		}
	}

	a.pushManifest(string(good))
	b.cleanSync()
	testutil.Check(t, slices.Contains(b.readLocal().KeepLocal, mine), "the queued Keep was lost")
	testutil.Check(t, b.isLink(claudeRules) && b.read(claudeRules) == "Be brief.\n", "the queued Discard was lost")
	for _, item := range []string{gone, late} {
		_, offered := b.changes()[b.changeID(item)]
		testutil.Check(t, !offered, "%s was rolled back, so it shouldn't be offered again", item)
	}
	b.expectPending(b.changeID(reviewDir), true)
	testutil.Require(t, b.rev(requestsRef(b.MachineID())) == "", "the finished decisions should leave the queue")
}

// The owner can repair hangar.toml in the clone, and a file that was already waiting
// comes back with the time it was first seen.
func TestAcceptingARepairedManifestResumesTheMachine(t *testing.T) {
	a, b := newWorld(t).pair()
	b.write(".claude/skills/mine/SKILL.md", strings.ReplaceAll(skill, "review", "mine"))
	b.sync()
	id := b.changeID("skills/mine")
	since := b.changes()[id].Since
	good, _ := a.show(a.head(), manifest.File)
	a.pushManifest("not [ toml")
	b.elapse(3600e9)
	b.sync()
	b.edit(manifest.File, string(good)+"\n")
	b.sync()
	b.accept(b.changeID(manifest.File))
	b.cleanSync()
	change, waiting := b.changes()[id]
	testutil.Require(t, waiting && change.Since.Equal(since), "the waiting file should return as it was: %+v", change)
}

// Offer Again needs a current look at the library. Otherwise a kept copy the library took
// meanwhile becomes a link after the repair, without a review.
func TestOfferAgainWaitsWhileTheLibraryIsUnreadable(t *testing.T) {
	const item = "skills/mine"
	const file = ".claude/" + item + "/SKILL.md"
	a, b := newWorld(t).pair()
	for _, m := range []*machine{a, b} {
		m.write(file, strings.ReplaceAll(skill, "review", "mine"))
		m.sync()
	}
	b.keep(b.changeID(item))
	a.accept(a.changeID(item))
	good, _ := a.show(a.head(), manifest.File)
	a.pushManifest("not [ toml")
	b.sync()
	err := b.OfferAgain(b.MachineID(), item)
	testutil.Require(t, err != nil && strings.Contains(err.Error(), "library can't be read"), "Offer Again should wait for the repair: %v", err)

	a.pushManifest(string(good))
	b.sync()
	testutil.Check(t, slices.Contains(b.readLocal().KeepLocal, item), "the Keep was lost")
	testutil.Check(t, !b.isLink(".claude/"+item), "the kept skill became a library link")
}
