package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

const keptSkill = "skills/deploy"

// requestDuringPush leaves alpha with a draft and a skill of its own, and has beta's
// decision to keep that skill on alpha reach the repository while alpha pushes to main.
func requestDuringPush(t *testing.T) *machine {
	t.Helper()
	w := newWorld(t)
	a, b := w.pair()
	a.edit(defaultRules, "Draft.\n")
	a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Deploy.\n---\n")
	a.sync()
	b.sync()
	b.keep(a.changeID(keptSkill))
	ref := requestsRef(a.MachineID())
	sent := w.git("rev-parse", ref)
	w.git("update-ref", "-d", ref)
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

// The draft is old enough for auto mode to accept in the same sync, which fetches again
// after requests have run.
func TestADecisionSentDuringASwitchToAutoRuns(t *testing.T) {
	a := requestDuringPush(t)
	a.elapse(a.env.Quiet + time.Minute)
	a.must(a.SetMode("auto"))
	a.expectPending(a.changeID(defaultRules), false)
	a.expectPending(a.changeID(keptSkill), false)
}
