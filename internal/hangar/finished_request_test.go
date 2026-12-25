package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// A decision from another machine runs once, even when this machine can't take it off the
// queue afterwards. A second run would undo what the owner chose in between.
func TestAFinishedDecisionRunsOnceWhenItStaysQueued(t *testing.T) {
	const kept, late = "skills/kept", "skills/late"
	for _, test := range []struct{ name, script string }{
		{"another decision arrived", `test -f "$0.sent" && exit 0
touch "$0.sent"
git --git-dir='%s' update-ref %s %s`},
		{"the push failed", "exit 1 # %s %s %s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			for _, name := range []string{"kept", "late"} {
				a.write(".claude/skills/"+name+"/SKILL.md", "---\nname: "+name+"\ndescription: Test.\n---\n")
			}
			a.sync()
			b.sync()
			ref := requestsRef(a.MachineID())
			b.keep(a.changeID(kept))
			first := w.git("rev-parse", ref)
			b.keep(a.changeID(late))
			both := w.git("rev-parse", ref)
			w.git("update-ref", ref, first)
			hook := a.installHook("pre-push", fmt.Sprintf("#!/bin/sh\ngrep -q "+ref+" || exit 0\n"+test.script+"\n", filepath.ToSlash(w.remote), ref, both))

			a.sync()
			a.expectPending(a.changeID(kept), false)
			testutil.Require(t, w.git("for-each-ref", ref) != "", "the finished decision should still be queued")
			grew := w.git("rev-parse", ref) == both
			testutil.Require(t, a.RemoteChanged(t.Context()) == grew, "the next check should sync only for a new decision")

			a.must(a.OfferAgain(a.MachineID(), kept))
			a.sync()
			a.expectPending(a.changeID(kept), true)
			a.expectPending(a.changeID(late), !grew)

			a.must(os.Remove(hook))
			a.cleanSync()
			testutil.Equal(t, w.git("for-each-ref", ref), "")
			b.sync()
			b.keep(a.changeID(kept))
			a.cleanSync()
			a.expectPending(a.changeID(kept), false)
		})
	}
}

// A Keep that ran before a later Discard couldn't be checked is finished too.
func TestAnUncheckedDiscardLeavesOnlyItselfQueued(t *testing.T) {
	const kept = "skills/kept"
	a, b := newWorld(t).pair()
	a.write(".claude/"+kept+"/SKILL.md", "---\nname: kept\ndescription: Test.\n---\n")
	a.edit(defaultRules, "Draft.\n")
	a.sync()
	b.sync()
	b.keep(a.changeID(kept))
	b.discard(a.changeID(defaultRules))
	a.must(a.fetch())
	l := a.readLocal()
	s, err := a.survey(&l)
	a.must(err)
	s.State.Head = "missing"
	_, failed := a.runRequests(&l, s)
	testutil.Require(t, len(failed) == 1 && len(l.KeepLocal) == 1, "expected a Keep and a failed check: %v %v", failed, l.KeepLocal)
	queue := a.readRequests(a.MachineID())
	testutil.Require(t, len(queue) == 1 && queue[0].Item == defaultRules, "only the discard should wait: %+v", queue)
	a.cleanSync()
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
}

// A failed look at the queue reads as an empty one. What already ran must stay known.
func TestAFinishedDecisionIsRememberedWhenTheQueueCannotBeRead(t *testing.T) {
	const kept = "skills/kept"
	a, b := newWorld(t).pair()
	a.write(".claude/"+kept+"/SKILL.md", "---\nname: kept\ndescription: Test.\n---\n")
	a.sync()
	b.sync()
	ref := requestsRef(a.MachineID())
	b.keep(a.changeID(kept))
	hook := a.installHook("pre-push", "#!/bin/sh\n! grep -q "+ref+"\n")
	a.sync()
	a.expectPending(a.changeID(kept), false)
	a.must(a.OfferAgain(a.MachineID(), kept))

	l := a.readLocal()
	s, err := a.survey(&l)
	a.must(err)
	a.git("update-ref", "-d", ref)
	a.runRequests(&l, s)
	a.must(a.saveLocal(l))

	a.must(os.Remove(hook))
	a.cleanSync()
	a.expectPending(a.changeID(kept), true)
}
