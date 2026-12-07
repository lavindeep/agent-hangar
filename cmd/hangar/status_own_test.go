package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A tool still reads the files it had before the machine joined, so status counts them: copies
// that wait behind another tool's, ones kept on this machine, and ones in a linked folder.
func TestStatusCountsAToolsOwnFilesWhileTheyWaitAndOnceKept(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"HANGAR_DIR": filepath.Join(root, "hangar"), "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	for skills, description := range map[string]string{".claude/skills": "Review a change.", ".codex/skills": "Review it the Codex way.", ".gemini/config/skills": "Review it the Antigravity way."} {
		if err := os.MkdirAll(filepath.Join(home, skills, "review"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(home, skills, "review", "SKILL.md"), "---\nname: review\ndescription: "+description+"\n---\n")
	}
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.\n")
	if err := os.MkdirAll(filepath.Join(home, "dotfiles", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "dotfiles", "agents", "reader.md"), "Read closely.\n")
	if err := os.Symlink(filepath.Join(home, "dotfiles", "agents"), filepath.Join(home, ".claude", "agents")); err != nil {
		t.Skip("this account can't create symlinks")
	}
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
	claude := "its own instructions, 1 skill, 1 subagent\n        Its own, waiting for you: instructions/default.md, skills/review\n        Its own: agents/reader.md\n"
	if !strings.Contains(text, claude) || strings.Count(text, "no instructions, 1 skill\n        Its own: skills/review\n") != 2 {
		t.Errorf("status should count and name what each tool reads of its own:\n%s", text)
	}
	text = status("keep", "instructions/default.md", "skills/review")
	claude = "its own instructions, 1 skill, 1 subagent\n        Its own, kept on this machine: instructions/default.md, skills/review\n        Its own: agents/reader.md\n"
	codex := "no instructions, 1 skill\n        Its own, waiting for you: skills/review\n"
	antigravity := "no instructions, 1 skill\n        Its own: skills/review\n"
	if !strings.Contains(text, claude) || !strings.Contains(text, codex) || !strings.Contains(text, antigravity) {
		t.Errorf("status should mark only Claude Code's copies as kept:\n%s", text)
	}
}
