package hangar

import (
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/place"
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
	a.elapse(time.Hour)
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

// Beta's accept reaches a session on alpha once alpha's last look at the repository is too
// old, or once the background check has seen the accept.
func TestASessionSkipsTheSyncOnlyWhileTheLastCheckIsRecent(t *testing.T) {
	const old, accepted = "Be brief.\n", "From beta.\n"
	for _, test := range []struct {
		name string
		then func(a *machine)
		want string
	}{
		{"moments later", func(a *machine) { a.elapse(89 * time.Second) }, old},
		{"no check since", func(a *machine) { a.elapse(90 * time.Second) }, accepted},
		{"the check saw it", func(a *machine) {
			a.elapse(time.Second)
			testutil.Require(t, a.RemoteChanged(t.Context()), "the check missed beta's accept")
		}, accepted},
		{"the clock went back", func(a *machine) { a.elapse(-time.Hour) }, accepted},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			a.sync()
			a.elapse(80 * time.Second)
			testutil.Require(t, !a.RemoteChanged(t.Context()), "nothing changed since the last sync")
			b.edit(defaultRules, accepted)
			b.syncAndAccept(defaultRules)
			test.then(a)
			report, err := a.SyncSession(time.Minute)
			a.must(err)
			testutil.Require(t, len(report.Problems) == 0, "the session reported %v", report.Problems)
			testutil.CheckEqual(t, a.read(claudeRules), test.want)
		})
	}
}

// files reads everything under dir, so a test can tell whether anything there changed.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	testutil.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		content := place.LinkTarget(path)
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content = string(data)
		}
		all[path] = info.ModTime().String() + "\n" + content
		return nil
	}))
	return all
}

// A session that skips the sync hasn't seen the newest decisions, so it must leave this
// machine and the repository exactly as they were for the sync that does see them.
func TestASessionThatSkipsTheSyncLosesNoDecision(t *testing.T) {
	for _, mode := range []string{"review", "auto"} {
		for _, moment := range []string{"before", "during", "after"} {
			t.Run(mode+", "+moment, func(t *testing.T) {
				w := newWorld(t)
				a, b := w.pair()
				a.must(a.SetMode(mode))
				a.env.Quiet = time.Minute
				a.edit(defaultRules, "Draft.\n")
				a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Deploy.\n---\n")
				a.sync()
				b.sync()
				b.keep(a.changeID(ownSkill))
				ref := requestsRef(a.MachineID())
				sent := w.git("rev-parse", ref)
				w.git("update-ref", "-d", ref)
				a.sync()
				deliver := sync.OnceFunc(func() { w.git("update-ref", ref, sent) })
				// Auto mode's quiet period for the draft ends before the session starts.
				a.elapse(a.env.Quiet + time.Second)
				testutil.Require(t, !a.RemoteChanged(t.Context()), "nothing changed since the last sync")

				main, dir, home := w.git("rev-parse", "main"), files(t, a.env.Dir), files(t, a.home)
				now := a.env.Now
				switch moment {
				case "before":
					deliver()
				case "during":
					a.env.Now = func() time.Time { deliver(); return now() }
				}
				report, err := a.SyncSession(time.Minute)
				a.must(err)
				testutil.Check(t, report.Waiting == 2, "the session should list both changes, got %+v", report)
				deliver()
				a.env.Now = now
				testutil.Check(t, maps.Equal(files(t, a.env.Dir), dir) && maps.Equal(files(t, a.home), home), "the session changed files on this machine")
				testutil.CheckEqual(t, w.git("rev-parse", "main"), main)

				testutil.Require(t, a.RemoteChanged(t.Context()), "the next check would miss beta's decision")
				a.cleanSync()
				a.expectPending(a.changeID(ownSkill), false)
				a.expectPending(a.changeID(defaultRules), mode == "review")
				testutil.Check(t, slices.Contains(a.readLocal().KeepLocal, ownSkill), "beta's decision was lost")
			})
		}
	}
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
			// The other sync runs once the session has read the clock twice, to see whether the
			// last check is recent and to note when it began.
			// The sync above is an hour old by then.
			var other time.Time
			now := func() time.Time { return time.Now().Add(time.Hour) }
			reads := 0
			b.edit(defaultRules, "From beta.\n")
			b.sync()
			a.env.Now = func() time.Time {
				at := now()
				if reads++; reads == 2 {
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
