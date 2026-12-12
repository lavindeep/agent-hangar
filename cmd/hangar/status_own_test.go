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
	home, status := pretendMachine(t)
	for skills, description := range map[string]string{".claude/skills": "Review a change.", ".codex/skills": "Review it the Codex way.", ".gemini/config/skills": "Review it the Antigravity way."} {
		put(t, filepath.Join(home, skills, "review", "SKILL.md"), "---\nname: review\ndescription: "+description+"\n---\n")
	}
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.\n")
	put(t, filepath.Join(home, "dotfiles", "agents", "reader.md"), "Read closely.\n")
	link(t, filepath.Join(home, "dotfiles", "agents"), filepath.Join(home, ".claude", "agents"))

	text := status("init", "--no-service", "--name", "alpha")
	if !strings.Contains(text, "changes wait on this machine. See them with: hangar changes") {
		t.Errorf("init should count the changes that wait:\n%s", text)
	}
	claude := "its own instructions, 1 skill, 1 subagent\n        Its own, waiting for you: CLAUDE.md (instructions/default.md), skills/review\n        Its own: agents/reader.md\n"
	if !strings.Contains(text, claude) || strings.Count(text, "no instructions, 1 skill\n        Its own, waiting for you: skills/review\n") != 2 {
		t.Errorf("status should count and name what each tool reads of its own:\n%s", text)
	}
	text = status("keep", "instructions/default.md", "skills/review")
	claude = "its own instructions, 1 skill, 1 subagent\n        Its own, kept on this machine: CLAUDE.md (instructions/default.md), skills/review\n        Its own: agents/reader.md\n"
	others := "no instructions, 1 skill\n        Its own, waiting for you: skills/review\n"
	if !strings.Contains(text, claude) || strings.Count(text, others) != 2 {
		t.Errorf("status should mark only Claude Code's copies as kept:\n%s", text)
	}
}

// A CLAUDE.md or a skill the owner links straight to their dotfiles is still read by the tool.
func TestStatusCountsFilesLinkedToDotfiles(t *testing.T) {
	home, status := pretendMachine(t)
	put(t, filepath.Join(home, "dotfiles", "CLAUDE.md"), "Be brief.\n")
	put(t, filepath.Join(home, "dotfiles", "review", "SKILL.md"), "---\nname: review\ndescription: Review a change.\n---\n")
	link(t, filepath.Join(home, "dotfiles", "CLAUDE.md"), filepath.Join(home, ".claude", "CLAUDE.md"))
	link(t, filepath.Join(home, "dotfiles", "review"), filepath.Join(home, ".claude", "skills", "review"))

	text := status("init", "--no-service", "--name", "alpha")
	if !strings.Contains(text, "its own instructions, 1 skill\n        Its own: CLAUDE.md (instructions/default.md), skills/review\n") {
		t.Errorf("status should count the linked CLAUDE.md and skill as Claude Code's own:\n%s", text)
	}
}

// pretendMachine gives a test its own HOME and an empty library repository. The status it
// returns runs one command, then hangar status, and returns what they printed.
func pretendMachine(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"HANGAR_DIR": filepath.Join(root, "hangar"), "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return home, func(args ...string) string {
		t.Helper()
		if args[0] == "init" {
			args = append(args, remote)
		}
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
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, path, content)
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skip("this account can't create symlinks")
	}
}

func TestSetupBeforeOpeningATool(t *testing.T) {
	home, status := pretendMachine(t)
	text := status("init", "--no-service")
	if !strings.Contains(text, "hangar sync") || !strings.Contains(text, "no tools") || strings.Contains(text, "matches the library") {
		t.Errorf("setup should explain how to connect a tool:\n%s", text)
	}
	if text = status("changes"); strings.Contains(text, "matches the library") {
		t.Errorf("an empty list shouldn't imply a tool is connected:\n%s", text)
	}
	put(t, filepath.Join(home, ".codex", "AGENTS.md"), "Keep it short.\n")
	if text = status("sync"); !strings.Contains(text, "Codex") || !strings.Contains(text, "1 change waits") || strings.Contains(text, "no tools") {
		t.Errorf("the next sync should find Codex and its instructions:\n%s", text)
	}
}
