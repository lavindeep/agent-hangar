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

// Another sync on alpha runs while a session waits for the lock. The session may use its
// result only if its fetch began after the session did.
func TestSessionsThatStartTogetherShareASync(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "together", true: "after the fetch"}[late], func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			a.sync()
			b.sync()
			session := func() {
				t.Helper()
				report, err := a.SyncSession(time.Minute)
				a.must(err)
				testutil.Require(t, len(report.Problems) == 0, "the session reported %v", report.Problems)
			}
			fetched := func() time.Time { return *a.readLocal().FetchBegan }
			// The other sync runs once the session has read the clock, before it gets the lock.
			// The sync above is an hour old by then.
			var other time.Time
			now := func() time.Time { return time.Now().Add(time.Hour) }
			reads := 0
			b.edit(defaultRules, "From beta.\n")
			b.sync()
			a.env.Now = func() time.Time {
				at := now()
				if reads++; reads == 1 {
					time.Sleep(5 * time.Millisecond) // Windows clocks are coarse.
					if late {
						a.sync()
						other = fetched()
						b.accept(b.changeID(defaultRules))
						at = now()
					} else {
						b.accept(b.changeID(defaultRules))
						a.sync()
						other = fetched()
					}
				}
				return at
			}
			session()
			testutil.CheckEqual(t, a.read(claudeRules), "From beta.\n")
			testutil.Check(t, fetched().Equal(other) != late, "shared the other sync = %t, want %t", fetched().Equal(other), !late)
		})
	}
}
