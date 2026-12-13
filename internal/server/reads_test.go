package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestStoppingTheLoopDoesNotWaitForTheSetupLock(t *testing.T) {
	d, _, _ := testLibrary(t)
	s := New(d, nil, nil, nil)
	err := d.WithSetupLock(func() error {
		synctest.Test(t, func(t *testing.T) {
			// Stop between retries while the command still holds the lock.
			const stopAfter = 250 * time.Millisecond
			ctx, cancel := context.WithTimeout(t.Context(), stopAfter)
			defer cancel()
			start := time.Now()
			s.Loop(ctx)
			testutil.Equal(t, time.Since(start), stopAfter)
		})
		return nil
	})
	testutil.NoError(t, err)
}

func TestAStaleDashboardRefusesRequestsBeforeTheNextTick(t *testing.T) {
	d, env, _ := testLibrary(t)
	handler := New(d, nil, nil, nil).Handler()
	identity := filepath.Join(env.Dir, "machine.json")
	check := func() {
		t.Helper()
		for _, path := range []string{"/", "/api/self", "/api/overview"} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1"+path, nil))
			testutil.Check(t, w.Code == http.StatusServiceUnavailable, "the stale dashboard answered %s with %d", path, w.Code)
		}
	}
	testutil.NoError(t, os.Remove(identity))
	check()
	testutil.NoError(t, os.WriteFile(identity, []byte(`{"id":"replacement"}`), 0o600))
	check()
}

func TestDashboardDiscardsAReadAcrossSetupReplacement(t *testing.T) {
	d, env, _ := testLibrary(t)
	s := New(d, nil, nil, nil)
	w := httptest.NewRecorder()
	s.respond(w, func(*http.Request) (any, error) {
		testutil.NoError(t, os.WriteFile(filepath.Join(env.Dir, "machine.json"), []byte(`{"id":"replacement"}`), 0o600))
		return "new clone", nil
	}, httptest.NewRequest("GET", "/api/library/file", nil))
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "new clone") {
		t.Fatalf("the old dashboard answered %d: %s", w.Code, w.Body)
	}
}

func stallRemote(t *testing.T, env hangar.Env, remote string) (wait, release func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in ssh is a shell script")
	}
	root := filepath.Dir(remote)
	// A stand-in ssh that hangs while hold exists, like a host that drops packets.
	hold, started := filepath.Join(root, "hold"), filepath.Join(root, "started")
	ssh := filepath.Join(root, "ssh")
	script := `#!/bin/sh
touch "$GIT_TEST_STARTED"
while [ -e "$GIT_TEST_HOLD" ]; do sleep 0.1; done
shift
exec sh -c "$*"
`
	t.Setenv("GIT_TEST_STARTED", started)
	t.Setenv("GIT_TEST_HOLD", hold)
	testutil.NoError(t, os.WriteFile(ssh, []byte(script), 0o700))
	testutil.NoError(t, os.WriteFile(hold, nil, 0o600))
	if out, err := exec.Command("git", "-C", filepath.Join(env.Dir, "library"), "remote", "set-url", "origin", "ssh://fakehost"+remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Setenv("GIT_SSH", ssh)
	t.Setenv("GIT_SSH_VARIANT", "simple")
	wait = func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				return
			}
			testutil.Require(t, !time.Now().After(deadline), "git never reached the repository")
		}
	}
	return wait, func() { os.Remove(hold) }
}

func TestIdleProbeStopsBeforeTheRemoteAnswers(t *testing.T) {
	for _, why := range []string{"shutdown", "replacement"} {
		t.Run(why, func(t *testing.T) {
			d, env, remote := testLibrary(t)
			if _, err := d.Sync(); err != nil {
				t.Fatal(err)
			}
			wait, release := stallRemote(t, env, remote)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			defer release()
			ticks := make(chan time.Time, 1)
			done := make(chan error, 1)
			go func() {
				_, err := New(d, nil, nil, nil).remoteChanged(ctx, ticks)
				done <- err
			}()
			wait()
			if why == "shutdown" {
				cancel()
			} else {
				testutil.NoError(t, os.WriteFile(filepath.Join(env.Dir, "machine.json"), []byte(`{"id":"replacement"}`), 0o600))
				ticks <- time.Now()
			}
			select {
			case err := <-done:
				testutil.Require(t, err != nil, "the interrupted probe should stop the loop")
			case <-time.After(3 * time.Second):
				t.Fatal("the idle probe waited for the remote")
			}
		})
	}
}

func TestTheDashboardAnswersWhileASyncWaitsOnTheRepository(t *testing.T) {
	d, env, remote := testLibrary(t)
	wait, release := stallRemote(t, env, remote)
	s := New(d, nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	looped := make(chan struct{})
	go func() {
		s.Loop(ctx)
		close(looped)
	}()
	defer func() {
		release()
		cancel()
		<-looped
	}()
	wait()

	// skills/review isn't waiting, so its diff answers at once that there is nothing to show.
	for path, want := range map[string]int{"/api/overview": 200, "/api/self": 200, "/api/changes/diff?id=" + d.MachineID() + ":skills/review": 400} {
		answered := make(chan int, 1)
		go func() {
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4747"+path, nil))
			answered <- w.Code
		}()
		select {
		case code := <-answered:
			testutil.Check(t, code == want, "%s should answer %d while a sync waits, got %d", path, want, code)
		case <-time.After(3 * time.Second):
			t.Errorf("%s waited for the sync, so the dashboard looks stuck", path)
		}
	}
}

func testLibrary(t *testing.T) (*hangar.Hangar, hangar.Env, string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	testutil.InitRemote(t, remote)
	env := hangar.Env{Home: filepath.Join(root, "home"), Dir: filepath.Join(root, "hangar"), Host: "alpha", OS: runtime.GOOS, Version: "test", Now: time.Now}
	d, err := hangar.Init(env, remote, "")
	testutil.NoError(t, err)
	return d, env, remote
}

func TestLoopFindsEditsMadeWhilePushingAReport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the git hook is a shell script")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	d, env, _ := testLibrary(t)
	claude := filepath.Join(env.Home, ".claude")
	testutil.NoError(t, os.MkdirAll(claude, 0o700))
	// The first push happens after the scan, while the sync is still running.
	t.Setenv("EDIT_PATH", filepath.Join(claude, "CLAUDE.md"))
	hook := filepath.Join(env.Dir, "library", ".git", "hooks", "pre-push")
	testutil.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\n[ -f \"$EDIT_PATH\" ] || echo hello > \"$EDIT_PATH\"\n"), 0o700))
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go New(d, nil, nil, nil).Loop(ctx)
		// Finish the first scan and its push. Two more scans should now see a stable edit.
		synctest.Wait()
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if changes := d.Overview().Changes; len(changes) != 1 || changes[0].Item != "instructions/default.md" {
			t.Fatalf("missing edit made during sync: %+v", changes)
		}
	})
}
