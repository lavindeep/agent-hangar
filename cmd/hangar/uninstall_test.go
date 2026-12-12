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
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestUninstallLeavesOnlyTheLockFiles(t *testing.T) {
	env := hangar.Env{Home: t.TempDir(), Dir: t.TempDir()}
	write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"old"}`)
	d, err := hangar.Open(env)
	testutil.NoError(t, err)
	for _, path := range []string{configPath(env), configPath(env) + ".tmp", servePortPath(env), listedPath(env)} {
		testutil.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	}
	synctest.Test(t, func(t *testing.T) {
		cleanup := func() (func(), error) { return removeOwnFiles(env) }
		unlock, err := lockConfig(env)
		testutil.NoError(t, err)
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
		testutil.Check(t, read(t, configPath(env)) == "x", "cleanup removed the config while a writer held its lock")
		unlock()
		testutil.NoError(t, <-done)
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
	testutil.NoError(t, os.Mkdir(configPath(env), 0o700))
	write(t, filepath.Join(configPath(env), "keep"), "x")
	synctest.Test(t, func(t *testing.T) {
		_, err := removeOwnFiles(env)
		var failure *os.PathError
		testutil.Require(t, errors.As(err, &failure) && failure.Path == configPath(env), "expected a failure removing config.json, got %v", err)
		unlock, err := lockConfig(env)
		testutil.NoError(t, err)
		unlock()
	})
}

func TestPortAndListWritesDuringSyncRecheckIdentityAfterCleanup(t *testing.T) {
	env, d := configSetup(t)
	overview := api.Overview{Changes: []api.Change{{ID: "edit", Version: "v1"}}}
	list := func() error { return changes(env, d, overview) }
	synctest.Test(t, func(t *testing.T) {
		testutil.NoError(t, d.WithSetupLock(func() error { return recordServePort(env, d, 8080, io.Discard) }))
		testutil.NoError(t, d.WithSetupLock(list))
		testutil.Equal(t, read(t, servePortPath(env)), "8080")
		testutil.Slice(t, listedRows(env), []listedRow{{ID: "edit", Version: "v1"}})

		unlock, err := removeOwnFiles(env)
		testutil.NoError(t, err)
		port, rows := make(chan error, 1), make(chan error, 1)
		go func() { port <- recordServePort(env, d, 8081, io.Discard) }()
		go func() { rows <- list() }()
		synctest.Wait()
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
		unlock()
		testutil.Check(t, <-port != nil, "the old dashboard recorded its port after cleanup")
		testutil.Check(t, <-rows != nil, "the old setup listed its changes after cleanup")
		testutil.Missing(t, servePortPath(env))
		testutil.Missing(t, listedPath(env))
	})
}
