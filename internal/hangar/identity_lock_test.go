package hangar

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAReplacedMachineCannotSyncWithTheOldIdentity(t *testing.T) {
	w := newWorld(t)
	old := w.library()
	refs := func() string {
		return w.git("for-each-ref", "refs/hangar/")
	}
	before := refs()
	replacement := old.id
	replacement.ID = newMachineID()
	old.must(writeJSON(old.env.identityPath(), replacement))
	write(t, old.path(claudeRules), "An edit on the new machine.\n")

	_, err := old.Sync()
	testutil.Check(t, err != nil && strings.Contains(err.Error(), "Restart"), "the old process should ask for a restart, got %v", err)
	testutil.Equal(t, refs(), before)
	current, err := Open(old.env)
	old.must(err)
	_, err = current.Sync()
	old.must(err)
	if got := refs(); !strings.Contains(got, pendingRef(replacement.ID)) || strings.Contains(got, pendingRef(old.MachineID())) {
		t.Fatalf("the new machine alone should publish the edit, got %s", got)
	}
}

func TestSyncNoticesReplacementWhileWaitingForTheSetupLock(t *testing.T) {
	env := Env{Dir: t.TempDir()}
	write(t, env.identityPath(), `{"id":"old"}`)
	d, err := Open(env)
	testutil.NoError(t, err)
	release, err := d.lock()
	testutil.NoError(t, err)
	defer release()
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		wait := func(ctx context.Context) {
			go func() {
				_, err := d.SyncContext(ctx)
				done <- err
			}()
			synctest.Wait()
		}

		ctx, cancel := context.WithCancel(t.Context())
		wait(ctx)
		cancel()
		testutil.Equal(t, <-done, context.Canceled)
		_, err := d.SyncContext(ctx)
		testutil.Equal(t, err, context.Canceled)

		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		wait(ctx)
		write(t, env.identityPath(), `{"id":"new"}`)
		testutil.ErrorContains(t, <-done, "set up again")
	})
}

func TestServiceChangesCanStopASyncButWaitForUninstall(t *testing.T) {
	env := Env{Home: t.TempDir(), Dir: t.TempDir()}
	write(t, env.identityPath(), `{"id":"old"}`)
	d, err := Open(env)
	testutil.NoError(t, err)
	synctest.Test(t, func(t *testing.T) {
		change := func() error {
			unlock, err := d.LockService()
			if err == nil {
				unlock()
			}
			return err
		}
		testutil.NoError(t, d.WithSetupLock(change))

		done := make(chan error, 1)
		problems, err := d.UninstallWith(false, func() error {
			go func() { done <- change() }()
			synctest.Wait()
			testutil.Check(t, len(done) == 0, "a service change ran while uninstall was stopping the service")
			return nil
		}, nil)
		testutil.Require(t, err == nil && len(problems) == 0, "uninstall: %v %v", problems, err)
		if err := <-done; !errors.Is(err, ErrNotSetUp) {
			t.Fatalf("the waiting service change missed uninstall: %v", err)
		}
	})
}

func TestUninstallAndInitKeepTheSameLock(t *testing.T) {
	w := newWorld(t)
	old := w.machine("alpha", nil)
	// Another process already has the lock file open when uninstall starts.
	waiter, err := os.OpenFile(old.env.lockPath(), os.O_RDWR, 0)
	old.must(err)
	defer waiter.Close()
	held := func() {
		t.Helper()
		if err := lockFile(waiter); !errors.Is(err, errLockHeld) {
			t.Fatalf("a second writer could take the original lock: %v", err)
		}
	}
	stopped, cleaned := false, false
	problems, err := old.UninstallWith(false, func() error {
		held()
		stopped = true
		return nil
	}, func() (func(), error) {
		held()
		cleaned = true
		return func() {
			held()
			testutil.Check(t, !old.setUp(), "cleanup released the config lock before removing the identity")
		}, old.CheckSetup()
	})
	if err != nil || len(problems) != 0 || !stopped || !cleaned {
		t.Fatalf("uninstall: %v %v, stopped %v, cleaned %v", err, problems, stopped, cleaned)
	}
	if _, err := old.Sync(); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("a stale sync after uninstall should find no setup, got %v", err)
	}

	env := old.env
	env.Now = func() time.Time {
		held()
		return old.env.Now()
	}
	current, err := Init(env, w.remote, "")
	old.must(err)
	if _, err := old.UninstallWith(false, func() error {
		t.Fatal("stale uninstall stopped the new setup")
		return nil
	}, func() (func(), error) {
		t.Fatal("stale uninstall removed the new setup's files")
		return nil, nil
	}); err == nil {
		t.Fatal("the old machine could uninstall its replacement")
	}
	old.must(current.WithSetupLock(func() error { held(); return nil }))
}
