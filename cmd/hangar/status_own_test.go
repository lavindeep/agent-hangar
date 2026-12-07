package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A tool still reads the files it had before the machine joined, so status counts them, also a
// second copy that waits behind the first and one kept on this machine.
func TestStatusCountsAToolsOwnFilesWhileTheyWaitAndOnceKept(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"HANGAR_DIR": filepath.Join(root, "hangar"), "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	for tool, description := range map[string]string{".claude": "Review a change.", ".codex": "Review it the Codex way."} {
		if err := os.MkdirAll(filepath.Join(home, tool, "skills", "review"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(home, tool, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: "+description+"\n---\n")
	}
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.\n")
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
		defer out.Close()
		stdout := os.Stdout
		os.Stdout = out
		defer func() { os.Stdout = stdout }()
		for _, command := range [][]string{args, {"status"}} {
			if err := run(command); err != nil {
				t.Fatalf("hangar %v: %v", command, err)
			}
		}
		data, _ := os.ReadFile(out.Name())
		return string(data)
	}

	text := status("init", "--no-service", "--name", "alpha", remote)
	for _, want := range []string{
		"its own instructions, 1 skill\n        Its own, waiting for you: instructions/default.md, skills/review\n",
		"no instructions, 1 skill\n        Its own: skills/review\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("status should count and name what each tool reads of its own, %q:\n%s", want, text)
		}
	}
	text = status("keep", "instructions/default.md", "skills/review")
	for _, want := range []string{
		"its own instructions, 1 skill\n        Its own, kept on this machine: instructions/default.md, skills/review\n",
		"no instructions, 1 skill\n        Its own, waiting for you: skills/review\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("status should still count what each tool reads once one copy is kept, %q:\n%s", want, text)
		}
	}
}
