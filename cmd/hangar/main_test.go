package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func cliHome(t *testing.T, home, dir string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HANGAR_DIR", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// A noexec temporary directory must never send a test to the real gh or tailscale.
func fakeCommand(t *testing.T, name, script string) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, name)
	testutil.NoError(t, os.WriteFile(path, []byte(script), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if found, err := exec.LookPath(name); err != nil || found != path {
		t.Fatalf("expected the stand-in %s at %s, got %s: %v", name, path, found, err)
	}
}

func checkCommandError(t *testing.T, want string, args ...string) {
	t.Helper()
	if err := run(args); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("hangar %v: want an error containing %q, got %v", args, want, err)
	}
}

func TestHelpChangesNothingAndAnUnknownCommandSaysSo(t *testing.T) {
	home := t.TempDir()
	cliHome(t, home, filepath.Join(home, "hangar"))
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{
		{"help", "--help"}, {"help", "-h"}, {"init", "--help"}, {"share", "--help"},
		{"unpair", "--help"}, {"uninstall", "-h"}, {"update", "--help"}, {"target", "add", "--help"},
	} {
		if err := run(args); err != nil {
			t.Errorf("hangar %s: %v", strings.Join(args, " "), err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "hangar")); err == nil {
		t.Error("asking for help wrote to Agent Hangar's folder")
	}
	for _, args := range [][]string{{"bogus"}, {"bogus", "--help"}, {"help", "bogus"}} {
		checkCommandError(t, `"bogus" isn't a hangar command`, args...)
	}
}

func TestCommandHelpAndExtraArgumentsBeforeSetup(t *testing.T) {
	t.Setenv("HANGAR_DIR", filepath.Join(t.TempDir(), "hangar"))
	if help := commandHelp("init"); !strings.Contains(help, "--no-service") || strings.Contains(help, "hangar target") {
		t.Errorf("unexpected init help:\n%s", help)
	}
	for _, command := range []string{"status", "changes", "open", "devices", "history", "version", "--version", "sync"} {
		checkCommandError(t, "takes no arguments", command, "extra")
	}
}

func TestInitNeedsANameBeforeTheNextFlag(t *testing.T) {
	home := t.TempDir()
	cliHome(t, home, filepath.Join(home, "hangar"))
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{
		{"init", "repo.git", "--name", "--no-service"},
		{"join", "--no-service", "-name", "--typo", "repo.git"},
		{"init", "--no-service", "--name", "alpha", "--name", "-no-service"},
		{"init", "--no-service", "--name="},
	} {
		checkCommandError(t, "--name", args...)
	}
	for _, address := range []string{"--name", "--help", "-h"} {
		checkCommandError(t, "Install git", "init", "--no-service", "--", address)
	}
}

func TestMissingGitAfterSetup(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	t.Setenv("PATH", t.TempDir())
	for _, command := range []string{"status", "changes", "history", "sync", "mode"} {
		checkCommandError(t, "Install git", command)
	}
	if err := run([]string{"devices"}); err != nil {
		t.Errorf("listing devices shouldn't need git: %v", err)
	}
}

func TestReportUploadFailureAfterLocalSetup(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service", "--name", "alpha")
	beta := t.TempDir()
	t.Setenv("HANGAR_DIR", beta)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.origin.pushurl")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(beta, "missing.git"))
	text := status("init", "--no-service", "--name", "beta")
	for _, want := range []string{"set up on this machine", "git push", "hangar sync", "Skipped the background program"} {
		testutil.Check(t, strings.Contains(text, want), "missing %q in setup output:\n%s", want, text)
	}
	testutil.CheckError(t, run([]string{"sync"}), "hangar sync")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	testutil.NoError(t, run([]string{"sync"}))
}

func TestReportsNeedAReadableLibrary(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	dir := os.Getenv("HANGAR_DIR")
	library := filepath.Join(dir, "library")
	check := func() {
		t.Helper()
		for _, command := range []string{"status", "changes", "history"} {
			checkCommandError(t, "git rev-parse", command)
		}
	}
	write(t, filepath.Join(library, ".git", "HEAD"), "ref: refs/heads/missing\n")
	check()
	testutil.NoError(t, os.Rename(library, library+".moved"))
	check()
	if _, err := os.Stat(filepath.Join(dir, "listed.json")); !os.IsNotExist(err) {
		t.Errorf("changes shouldn't save a list for a missing clone: %v", err)
	}
}

func TestSyncReportsBrokenSettingsAndFails(t *testing.T) {
	home, status := pretendMachine(t)
	status("init", "--no-service")
	path := filepath.Join(home, ".claude", "settings.json")
	broken := "{\n  \"theme\": \"dark\"\n}}\n  \"env\": {\"IMPORTANT_VAR\": \"keep-me\"}\n}\n"
	put(t, path, broken)
	out, err := capture(t, []string{"sync"})
	testutil.Check(t, err != nil && strings.Contains(err.Error(), "hangar sync"), "sync should fail with retry instructions: %v", err)
	if read(t, path) != broken || !strings.Contains(out, "isn't valid JSON") {
		t.Errorf("sync must report and preserve the file with the stray brace: %s", out)
	}
	write(t, path, "{}")
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.")
	testutil.CheckContains(t, status("sync"), "1 change waits")
}

func TestFirstSyncFailureExplainsHowToStart(t *testing.T) {
	home, _ := pretendMachine(t)
	put(t, filepath.Join(os.Getenv("HANGAR_DIR"), "local.json"), "{")
	err := run([]string{"init", "--no-service", filepath.Join(filepath.Dir(home), "remote.git")})
	if err == nil || !strings.Contains(err.Error(), "local.json") || !strings.Contains(err.Error(), "hangar sync, then run hangar serve") {
		t.Errorf("expected the first sync error and manual startup steps: %v", err)
	}
}
