package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

const ownSkill = "skills/deploy"

// twoAutoAccepts leaves alpha in auto mode with two edits its next sync accepts, and a skill
// of its own. The returned function has script run on the repository when the first accept
// lands, so the second accept fetches what the script did.
func twoAutoAccepts(t *testing.T) (*world, *machine, *machine, func(script string)) {
	t.Helper()
	w := newWorld(t)
	a, b := w.pair()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	a.edit(defaultRules, "Draft.\n")
	a.edit(reviewEntry, skill+"Draft.\n")
	a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Deploy.\n---\n")
	a.sync()
	b.sync()
	a.expectPending(a.changeID(defaultRules), true)
	a.elapse(a.env.Quiet + time.Second)
	return w, a, b, func(script string) {
		hook := filepath.Join(w.remote, "hooks", "post-receive")
		write(t, hook, "#!/bin/sh\nset -e\ntest ! -f sent || exit 0\ntouch sent\n"+script+"\n")
		a.must(os.Chmod(hook, 0o755))
	}
}

func TestADecisionSentDuringAutoAcceptsRunsAtTheNextCheck(t *testing.T) {
	w, a, b, onAccept := twoAutoAccepts(t)
	b.keep(a.changeID(ownSkill))
	ref := requestsRef(a.MachineID())
	sent := w.git("rev-parse", ref)
	w.git("update-ref", "-d", ref)
	onAccept("git update-ref " + ref + " " + sent)

	a.cleanSync()
	a.expectPending(a.changeID(defaultRules), false)
	a.expectPending(a.changeID(reviewDir), false)
	testutil.Require(t, a.rev(ref) == sent, "the second accept should have fetched beta's decision")
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's decision")
	a.cleanSync()
	a.expectPending(a.changeID(ownSkill), false)
	testutil.Check(t, !a.RemoteChanged(t.Context()), "the finished decision triggered another sync")
}

func TestALateDecisionThatCannotRunWaitsForTheHeartbeat(t *testing.T) {
	_, a, _, onAccept := twoAutoAccepts(t)
	ref := requestsRef(a.MachineID())
	// An empty tree has no requests.json, so the queue can't be read and stays for a retry.
	onAccept(`git update-ref ` + ref + ` "$(git -c user.name=Beta -c user.email=beta@example.net commit-tree -m Broken "$(git mktree </dev/null)")"`)

	a.cleanSync()
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss the queue")
	testutil.Require(t, len(a.sync().Problems) == 1 && a.rev(ref) != "", "the unreadable queue should stay and be reported")
	testutil.Check(t, !a.RemoteChanged(t.Context()), "a decision that can't run triggered another sync")
}

// Beta's accept of the skill reaches main before alpha's, so alpha's is refused.
func TestAnAcceptMadeElsewhereDuringAutoAcceptsArrivesAtTheNextCheck(t *testing.T) {
	_, a, _, onAccept := twoAutoAccepts(t)
	onAccept(`export GIT_INDEX_FILE=late-index
git read-tree main
blob=$(echo "From beta." | git hash-object -w --stdin)
git update-index --cacheinfo "100644,$blob,` + reviewEntry + `"
git update-ref refs/heads/main "$(git -c user.name=Beta -c user.email=beta@example.net commit-tree -p main -m Late "$(git write-tree)")"`)

	a.cleanSync()
	a.expectPending(a.changeID(defaultRules), false)
	testutil.Require(t, a.rev(originRef) != a.head(), "the second accept should have fetched beta's")
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's accept")
	a.cleanSync()
	testutil.Require(t, a.rev(originRef) == a.head(), "beta's accept didn't reach alpha")
	testutil.Check(t, !a.RemoteChanged(t.Context()), "the applied accept triggered another sync")
}
