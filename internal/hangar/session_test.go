package hangar

import (
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// silence points m at a repository that takes the connection and never answers.
func (m *machine) silence() {
	m.t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	m.must(err)
	m.t.Cleanup(func() { listener.Close() })
	m.git("remote", "set-url", "origin", "git://"+listener.Addr().String()+"/library")
}

func saysOld(r Report) bool {
	return slices.ContainsFunc(r.Problems, func(p string) bool {
		return strings.Contains(p, "may be behind") || strings.Contains(p, "older instructions")
	})
}

func TestASessionStartsWhenTheRepositoryNeverAnswers(t *testing.T) {
	a := newWorld(t).library()
	a.silence()
	a.edit(defaultRules, "Draft.\n")
	a.elapse(time.Hour)
	report, err := a.SyncSession(300 * time.Millisecond)
	a.must(err)
	testutil.Check(t, saysOld(report) && report.Waiting == 1, "the session should list the edit and say it may be behind, got %+v", report)
}

func TestASessionStartsWhileAnotherRunHoldsTheLock(t *testing.T) {
	a := newWorld(t).library()
	a.edit(defaultRules, "Draft.\n")
	a.sync()
	a.must(a.WithSetupLock(func() error {
		report, err := a.SyncSession(300 * time.Millisecond)
		testutil.Check(t, saysOld(report) && report.Waiting == 1, "the session should list the edit and say it may be behind, got %+v", report)
		return err
	}))
}

// A decision that a cut-off fetch didn't bring waits for the next check, as when offline.
func TestAFetchThatIsCutOffLosesNoDecision(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Deploy.\n---\n")
	a.sync()
	b.sync()
	b.keep(a.changeID(ownSkill))
	a.elapse(time.Hour)
	a.silence()
	_, err := a.SyncSession(300 * time.Millisecond)
	a.must(err)
	a.expectPending(a.changeID(ownSkill), true)
	a.git("remote", "set-url", "origin", w.remote)
	testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's decision")
	a.cleanSync()
	testutil.Check(t, slices.Contains(a.readLocal().KeepLocal, ownSkill), "beta's decision was lost")
}
