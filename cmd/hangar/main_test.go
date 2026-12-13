package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpChangesNothingAndAnUnknownCommandSaysSo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HANGAR_DIR", filepath.Join(home, "hangar"))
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
		if err := run(args); err == nil || !strings.Contains(err.Error(), `"bogus" isn't a hangar command`) {
			t.Errorf("hangar %s: %v", strings.Join(args, " "), err)
		}
	}
}

func TestCommandHelpAndExtraArgumentsBeforeSetup(t *testing.T) {
	t.Setenv("HANGAR_DIR", filepath.Join(t.TempDir(), "hangar"))
	if help := commandHelp("init"); !strings.Contains(help, "--no-service") || strings.Contains(help, "hangar target") {
		t.Errorf("unexpected init help:\n%s", help)
	}
	for _, command := range []string{"status", "changes", "open", "devices", "history", "version", "--version", "sync"} {
		if err := run([]string{command, "extra"}); err == nil || !strings.Contains(err.Error(), "takes no arguments") {
			t.Errorf("hangar %s extra: %v", command, err)
		}
	}
}

func TestInitNeedsANameBeforeTheNextFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("HANGAR_DIR", filepath.Join(home, "hangar"))
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{
		{"init", "repo.git", "--name", "--no-service"},
		{"join", "--no-service", "-name", "--typo", "repo.git"},
		{"init", "--no-service", "--name", "alpha", "--name", "-no-service"},
		{"init", "--no-service", "--name="},
	} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), "--name") {
			t.Errorf("hangar %v should ask for a name, got %v", args, err)
		}
	}
	for _, address := range []string{"--name", "--help", "-h"} {
		if err := run([]string{"init", "--no-service", "--", address}); err == nil || !strings.Contains(err.Error(), "Install git") {
			t.Errorf("after --, %s should be the address: %v", address, err)
		}
	}
}

func TestMissingGitAfterSetup(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	t.Setenv("PATH", t.TempDir())
	for _, command := range []string{"status", "changes", "history", "sync", "mode"} {
		if err := run([]string{command}); err == nil || !strings.Contains(err.Error(), "Install git") {
			t.Errorf("hangar %s should ask for git, got %v", command, err)
		}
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
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in setup output:\n%s", want, text)
		}
	}
	if err := run([]string{"sync"}); err == nil || !strings.Contains(err.Error(), "hangar sync") {
		t.Errorf("sync should fail and explain how to retry the upload, got %v", err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "0")
	if err := run([]string{"sync"}); err != nil {
		t.Fatalf("retry after restoring push access: %v", err)
	}
}

func TestReportsNeedAReadableLibrary(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	dir := os.Getenv("HANGAR_DIR")
	library := filepath.Join(dir, "library")
	check := func() {
		t.Helper()
		for _, command := range []string{"status", "changes", "history"} {
			if err := run([]string{command}); err == nil || !strings.Contains(err.Error(), "git rev-parse") {
				t.Errorf("%s should report the Git error: %v", command, err)
			}
		}
	}
	write(t, filepath.Join(library, ".git", "HEAD"), "ref: refs/heads/missing\n")
	check()
	if err := os.Rename(library, library+".moved"); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := os.Stat(filepath.Join(dir, "listed.json")); !os.IsNotExist(err) {
		t.Errorf("changes shouldn't save a list for a missing clone: %v", err)
	}
}

func TestSyncReportsBrokenSettingsAndFails(t *testing.T) {
	home, status := pretendMachine(t)
	status("init", "--no-service")
	path := filepath.Join(home, ".claude", "settings.json")
	put(t, path, "{")
	if err := run([]string{"sync"}); err == nil || !strings.Contains(err.Error(), "hangar sync") {
		t.Errorf("sync should fail with retry instructions: %v", err)
	}
	write(t, path, "{}")
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.")
	if text := status("sync"); !strings.Contains(text, "1 change waits") {
		t.Errorf("pending change after repairing settings:\n%s", text)
	}
}

func TestFirstSyncFailureExplainsHowToStart(t *testing.T) {
	home, _ := pretendMachine(t)
	put(t, filepath.Join(os.Getenv("HANGAR_DIR"), "local.json"), "{")
	err := run([]string{"init", "--no-service", filepath.Join(filepath.Dir(home), "remote.git")})
	if err == nil || !strings.Contains(err.Error(), "local.json") || !strings.Contains(err.Error(), "hangar sync, then run hangar serve") {
		t.Errorf("expected the first sync error and manual startup steps: %v", err)
	}
}
