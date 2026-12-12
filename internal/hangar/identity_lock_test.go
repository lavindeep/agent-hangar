package hangar

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestAReplacedMachineCannotSyncWithTheOldIdentity(t *testing.T) {
	w := newWorld(t)
	old := w.library()
	refs := func() string {
		return run(t, w.remote, "git", "for-each-ref", "refs/hangar/")
	}
	before := refs()
	replacement := old.id
	replacement.ID = newMachineID()
	old.must(writeJSON(old.env.identityPath(), replacement))
	write(t, old.path(".claude/CLAUDE.md"), "An edit on the new machine.\n")

	_, err := old.Sync()
	if err == nil || !strings.Contains(err.Error(), "Restart") {
		t.Errorf("the old process should ask for a restart, got %v", err)
	}
	if got := refs(); got != before {
		t.Fatalf("the stale process changed reports or pending edits:\n%s\nwas:\n%s", got, before)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	release, err := d.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := d.SyncContext(ctx)
			done <- err
		}()
		synctest.Wait()
		write(t, env.identityPath(), `{"id":"new"}`)
		if err := <-done; err == nil || !strings.Contains(err.Error(), "set up again") {
			t.Fatalf("sync should notice the replacement before the lock is released, got %v", err)
		}
	})
}

func TestServiceChangesCanStopASyncButWaitForUninstall(t *testing.T) {
	env := Env{Home: t.TempDir(), Dir: t.TempDir()}
	write(t, env.identityPath(), `{"id":"old"}`)
	d, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		change := func() error {
			unlock, err := d.LockService()
			if err == nil {
				unlock()
			}
			return err
		}
		if err := d.WithSetupLock(change); err != nil {
			t.Fatalf("service change waited for a sync: %v", err)
		}

		done := make(chan error, 1)
		problems, err := d.UninstallWith(false, func() error {
			go func() { done <- change() }()
			synctest.Wait()
			if len(done) != 0 {
				t.Error("a service change ran while uninstall was stopping the service")
			}
			return nil
		}, nil)
		if err != nil || len(problems) != 0 {
			t.Fatalf("uninstall: %v %v", problems, err)
		}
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
			if old.setUp() {
				t.Error("cleanup released the config lock before removing the identity")
			}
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
