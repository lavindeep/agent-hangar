package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A tool still reads the files it had before the machine joined, so status counts them.
func TestStatusCountsAToolsOwnFilesWhileTheyWaitAndOnceKept(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"HANGAR_DIR": filepath.Join(root, "hangar"), "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude", "skills", "review"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.\n")
	write(t, filepath.Join(home, ".claude", "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Review a change.\n---\n")
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	status := func(args ...string) string {
		t.Helper()
		out, err := os.CreateTemp(root, "out")
		if err != nil {
			t.Fatal(err)
		}
		stdout := os.Stdout
		os.Stdout = out
		defer func() { os.Stdout = stdout }()
		for _, command := range [][]string{args, {"status"}} {
			if err := run(command); err != nil {
				t.Fatalf("hangar %v: %v", command, err)
			}
		}
		data, _ := os.ReadFile(out.Name())
		text := string(data)
		return text[strings.Index(text, "Library "):]
	}

	text := status("init", "--no-service", "--name", "alpha", remote)
	if !strings.Contains(text, "its own instructions, 1 skill") || !strings.Contains(text, "Its own, waiting for you: instructions/default.md, skills/review") {
		t.Errorf("status should count and name what Claude Code reads of its own:\n%s", text)
	}
	text = status("keep", "instructions/default.md", "skills/review")
	if !strings.Contains(text, "its own instructions, 1 skill") || !strings.Contains(text, "Its own, kept on this machine: instructions/default.md, skills/review") {
		t.Errorf("status should still count what Claude Code reads once it is kept:\n%s", text)
	}
}
