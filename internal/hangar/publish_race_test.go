package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

const keptSkill = "skills/deploy"

// requestDuringPush leaves alpha with a draft and skills of its own, and has beta's decision
// to keep one skill on alpha reach the repository while alpha pushes to main. Beta's
// decisions to keep the queued skills are there before the push.
func requestDuringPush(t *testing.T, queued ...string) *machine {
	t.Helper()
	w := newWorld(t)
	a, b := w.pair()
	a.edit(defaultRules, "Draft.\n")
	for _, item := range append(queued, keptSkill) {
		name := strings.TrimPrefix(item, "skills/")
		a.write(".claude/"+item+"/SKILL.md", "---\nname: "+name+"\ndescription: Test.\n---\n")
	}
	a.sync()
	b.sync()
	ref := requestsRef(a.MachineID())
	before := []string{"update-ref", "-d", ref}
	for _, item := range queued {
		b.keep(a.changeID(item))
		before = []string{"update-ref", ref, w.git("rev-parse", ref)}
	}
	b.keep(a.changeID(keptSkill))
	sent := w.git("rev-parse", ref)
	w.git(before...)
	hook := filepath.Join(w.remote, "hooks", "post-receive")
	write(t, hook, "#!/bin/sh\ntest -f sent && exit\ntouch sent\ngit update-ref "+ref+" "+sent+"\n")
	a.must(os.Chmod(hook, 0o755))
	return a
}

func TestADecisionSentDuringAnAcceptRunsAtTheNextCheck(t *testing.T) {
	a := requestDuringPush(t)
	a.elapse(time.Minute)
	a.accept(a.changeID(defaultRules))
	checked := a.Overview().CheckedAt
	testutil.Require(t, checked != nil && checked.Equal(a.env.Now()), "accept fetched, but the last check reads %v", checked)
	a.expectPending(a.changeID(keptSkill), true)
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's decision")
	a.cleanSync()
	a.expectPending(a.changeID(keptSkill), false)
	testutil.Check(t, !a.RemoteChanged(t.Context()), "the finished decision triggered another sync")
}

// Without a second fetch, alpha can't empty a queue that grew during the push, so the
// decision it already ran would run again and undo the owner's newer choice.
func TestAFinishedDecisionStaysFinishedWhenAnotherArrivesDuringAnAccept(t *testing.T) {
	const queued = "skills/queued"
	a := requestDuringPush(t, queued)
	a.accept(a.changeID(defaultRules))
	a.must(a.OfferAgain(a.MachineID(), queued))
	a.cleanSync()
	a.expectPending(a.changeID(queued), true)
	a.expectPending(a.changeID(keptSkill), false)
}

// The draft is old enough for auto mode to accept in the same sync, which fetches again
// after requests have run.
func TestADecisionSentDuringASwitchToAutoRuns(t *testing.T) {
	a := requestDuringPush(t)
	a.elapse(a.env.Quiet + time.Minute)
	a.must(a.SetMode("auto"))
	a.expectPending(a.changeID(defaultRules), false)
	a.expectPending(a.changeID(keptSkill), false)
}
