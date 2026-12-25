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
// of its own. The returned function has script run in the repository when alpha's first push
// to main reaches the named hook, so what the script does arrives after alpha's sync began.
func twoAutoAccepts(t *testing.T) (*world, *machine, *machine, func(hook, script string)) {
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
	return w, a, b, func(hook, script string) {
		w.installHook(hook, "test ! -f sent || exit 0\ntouch sent\n"+script+"\n")
	}
}

func (w *world) installHook(name, script string) {
	w.t.Helper()
	path := filepath.Join(w.remote, "hooks", name)
	write(w.t, path, "#!/bin/sh\nset -e\n"+script)
	testutil.NoError(w.t, os.Chmod(path, 0o755))
}

// takeOneCommitAtATime has the repository refuse edits pushed together, so auto mode
// accepts them one by one.
func (w *world) takeOneCommitAtATime() {
	w.t.Helper()
	w.installHook("update", `test "$1" != refs/heads/main || test "$(git rev-list --count "$2..$3")" = 1`+"\n")
}

// Another machine's commit reaches main as alpha pushes, with beta's decision. Alpha fetches
// both and pushes its two edits again, still together.
func TestADecisionSentDuringAutoAcceptsRunsAtTheNextCheck(t *testing.T) {
	w, a, b, onPush := twoAutoAccepts(t)
	b.keep(a.changeID(ownSkill))
	ref := requestsRef(a.MachineID())
	sent := w.git("rev-parse", ref)
	w.git("update-ref", "-d", ref)
	onPush("update", "git update-ref "+ref+" "+sent+`
git update-ref refs/heads/main "$(git -c user.name=Beta -c user.email=beta@example.net commit-tree -p main -m Meanwhile "main^{tree}")"
exit 1`)
	w.git("config", "core.logAllRefUpdates", "true")

	a.cleanSync()
	a.expectPending(a.changeID(defaultRules), false)
	a.expectPending(a.changeID(reviewDir), false)
	testutil.Equal(t, w.git("rev-list", "--walk-reflogs", "--count", "main"), "2")
	testutil.Require(t, a.rev(ref) == sent, "the second try should have fetched beta's decision")
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's decision")
	a.cleanSync()
	a.expectPending(a.changeID(ownSkill), false)
	testutil.Check(t, !a.RemoteChanged(t.Context()), "the finished decision triggered another sync")
}

func TestALateDecisionThatCannotRunWaitsForTheHeartbeat(t *testing.T) {
	_, a, _, onPush := twoAutoAccepts(t)
	ref := requestsRef(a.MachineID())
	// An empty tree has no requests.json, so the queue can't be read and stays for a retry.
	onPush("update", `git update-ref `+ref+` "$(git -c user.name=Beta -c user.email=beta@example.net commit-tree -m Broken "$(git mktree </dev/null)")"
exit 1`)

	a.cleanSync()
	testutil.Require(t, a.rev(ref) != "", "the second try should have fetched the queue")
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss the queue")
	testutil.Require(t, len(a.sync().Problems) == 1 && a.rev(ref) != "", "the unreadable queue should stay and be reported")
	testutil.Check(t, !a.RemoteChanged(t.Context()), "a decision that can't run triggered another sync")
}

// Alpha accepts its edits one by one here. Beta's accept of the skill reaches main between
// them, so alpha's second is refused.
func TestAnAcceptMadeElsewhereDuringAutoAcceptsArrivesAtTheNextCheck(t *testing.T) {
	w, a, _, onPush := twoAutoAccepts(t)
	w.takeOneCommitAtATime()
	onPush("post-receive", `export GIT_INDEX_FILE=late-index
git read-tree main
blob=$(echo "From beta." | git hash-object -w --stdin)
git update-index --cacheinfo "100644,$blob,`+reviewEntry+`"
git update-ref refs/heads/main "$(git -c user.name=Beta -c user.email=beta@example.net commit-tree -p main -m Late "$(git write-tree)")"`)

	a.cleanSync()
	a.expectPending(a.changeID(defaultRules), false)
	testutil.Require(t, a.rev(originRef) != a.head(), "the second accept should have fetched beta's")
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's accept")
	a.cleanSync()
	testutil.Require(t, a.rev(originRef) == a.head(), "beta's accept didn't reach alpha")
	testutil.Check(t, !a.RemoteChanged(t.Context()), "the applied accept triggered another sync")
}
