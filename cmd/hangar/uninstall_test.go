package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

func TestUninstallLeavesOnlyTheLockFiles(t *testing.T) {
	env := hangar.Env{Home: t.TempDir(), Dir: t.TempDir()}
	write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"old"}`)
	d, err := hangar.Open(env)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{configPath(env), configPath(env) + ".tmp", servePortPath(env), listedPath(env)} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		cleanup := func() (func(), error) { return removeOwnFiles(env) }
		unlock, err := lockConfig(env)
		if err != nil {
			t.Fatal(err)
		}
		_, err = d.UninstallWith(false, nil, cleanup)
		if err == nil || d.CheckSetup() != nil {
			unlock()
			t.Fatalf("a config lock timeout should leave uninstall retryable: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := d.UninstallWith(false, nil, cleanup)
			done <- err
		}()
		synctest.Wait()
		if read(t, configPath(env)) != "x" {
			t.Error("cleanup removed the config while a writer held its lock")
		}
		unlock()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := changePairing(env, d, func(*server.Pairing) error { return nil }); !errors.Is(err, hangar.ErrNotSetUp) {
			t.Fatalf("the old dashboard missed removal: %v", err)
		}
	})
	if left, err := os.ReadDir(env.Dir); err != nil || len(left) != 3 || left[0].Name() != "config.guard" || left[1].Name() != "hangar.lock" || left[2].Name() != "service.lock" {
		t.Errorf("only the config, setup and service locks should remain, got %v, %v", left, err)
	}
}

func TestCleanupReportsFileRemovalErrorsAndReleasesTheLock(t *testing.T) {
	env := hangar.Env{Dir: t.TempDir()}
	if err := os.Mkdir(configPath(env), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(configPath(env), "keep"), "x")
	synctest.Test(t, func(t *testing.T) {
		_, err := removeOwnFiles(env)
		var failure *os.PathError
		if !errors.As(err, &failure) || failure.Path != configPath(env) {
			t.Fatalf("expected a failure removing config.json, got %v", err)
		}
		unlock, err := lockConfig(env)
		if err != nil {
			t.Fatal(err)
		}
		unlock()
	})
}

func TestServeRecordsItsPortDuringSyncAndRechecksAfterCleanup(t *testing.T) {
	env, d := configSetup(t)
	synctest.Test(t, func(t *testing.T) {
		if err := d.WithSetupLock(func() error { return recordServePort(env, d, 8080, io.Discard) }); err != nil {
			t.Fatal(err)
		}
		if got := read(t, servePortPath(env)); got != "8080" {
			t.Fatalf("serve recorded port %q during sync", got)
		}
		unlock, err := removeOwnFiles(env)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- recordServePort(env, d, 8081, io.Discard) }()
		synctest.Wait()
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
		unlock()
		if err := <-done; err == nil {
			t.Fatal("the old dashboard recorded its port after cleanup")
		}
		if _, err := os.Stat(servePortPath(env)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the old port came back: %v", err)
		}
	})
}

func TestChangesListsDuringSyncAndRechecksAfterCleanup(t *testing.T) {
	env, d := configSetup(t)
	overview := api.Overview{Changes: []api.Change{{ID: "edit", Version: "v1"}}}
	list := func() error { return changes(env, d, overview) }
	synctest.Test(t, func(t *testing.T) {
		if err := d.WithSetupLock(list); err != nil {
			t.Fatal(err)
		}
		if rows := listedRows(env); len(rows) != 1 || rows[0] != (listedRow{ID: "edit", Version: "v1"}) {
			t.Fatalf("wrong list during sync: %v", rows)
		}
		unlock, err := removeOwnFiles(env)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- list() }()
		synctest.Wait()
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
		unlock()
		if err := <-done; err == nil {
			t.Fatal("the old setup listed its changes after cleanup")
		}
		if _, err := os.Stat(listedPath(env)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the old list came back: %v", err)
		}
	})
}
