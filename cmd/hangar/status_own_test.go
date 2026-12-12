package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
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
	if text = status("changes"); !strings.Contains(text, "last report showed this copy in Claude Code.") || !strings.Contains(text, "Codex and Antigravity have different versions") {
		t.Errorf("keep should name only the tools with the listed copy:\n%s", text)
	}
	text = status("keep", "instructions/default.md", "skills/review")
	if !strings.Contains(text, "Kept skills/review on alpha only.") {
		t.Errorf("keep should confirm the machine:\n%s", text)
	}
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
	if text := status("sync"); !strings.Contains(text, "Left alone") {
		t.Errorf("sync should report the links it left in place:\n%s", text)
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
	if !strings.Contains(text, "hangar serve") || !strings.Contains(text, "hangar open in another terminal") {
		t.Errorf("setup should explain how to start and open the dashboard:\n%s", text)
	}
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

func TestKeepRequiresAReviewWhenAnotherToolGetsTheSameCopy(t *testing.T) {
	home, status := pretendMachine(t)
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.")
	status("init", "--no-service", "--name", "alpha")
	text := status("changes")
	if !strings.Contains(text, "last report showed this copy in Claude Code.") || !strings.Contains(text, "on alpha only, run hangar keep 1") {
		t.Errorf("missing last report or keep hint:\n%s", text)
	}
	put(t, filepath.Join(home, ".codex", "AGENTS.md"), "Be brief.")
	if err := run([]string{"keep", "1"}); err == nil || !strings.Contains(err.Error(), "hangar changes again") {
		t.Fatalf("keeping a copy in an unreviewed tool should need a new list: %v", err)
	}
	status("sync")
	text = status("changes")
	if !strings.Contains(text, "Claude Code and Codex") {
		t.Fatalf("the new list should show both tools:\n%s", text)
	}
	text = status("keep", "1")
	if !strings.Contains(text, "Kept instructions/default.md on alpha only.") || strings.Count(text, "kept on this machine:") != 2 {
		t.Errorf("both tools should keep the copy:\n%s", text)
	}
}

func TestMissingReportKeepsNumberedChanges(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	dir := os.Getenv("HANGAR_DIR")
	path := filepath.Join(dir, "listed.json")
	const saved = `[{"id":"beta:skills/review"}]`
	write(t, path, saved)
	// The ref exists but the commit has no state.json. Git returns
	// "missing" for that blob without failing the batch.
	cmd := exec.Command("git", "update-ref", "refs/hangar/state/beta", "HEAD")
	cmd.Dir = filepath.Join(dir, "library")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, command := range []string{"changes", "status"} {
		if err := run([]string{command}); err == nil || !strings.Contains(err.Error(), "machine report") {
			t.Fatalf("%s didn't report the missing data: %v", command, err)
		}
	}
	if err := run([]string{"history"}); err != nil {
		t.Errorf("history should read the library without machine reports: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != saved {
		t.Errorf("the old list changed: %q, %v", data, err)
	}
}

func TestChangesNeedsTheLocalReportAfterSync(t *testing.T) {
	home, status := pretendMachine(t)
	env, err := hangar.DefaultEnv("test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := hangar.Init(env, filepath.Join(filepath.Dir(home), "remote.git"), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if text := status("changes"); !strings.Contains(text, "no sync report. Run hangar sync") {
		t.Errorf("missing first sync guidance: %s", text)
	}
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.")
	status("sync")
	status("changes")
	saved, err := os.ReadFile(listedPath(env))
	if err != nil || !strings.Contains(string(saved), "instructions/default.md") {
		t.Fatalf("missing numbered change: %s, %v", saved, err)
	}
	path := filepath.Join(env.Dir, "state.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, report := range []string{"", "null", "{}", `{"id":"beta","pending":[]}`, `{"id":"` + d.MachineID() + `"}`, `{"id":"` + d.MachineID() + `","pending":[null]}`, `{"id":"` + d.MachineID() + `","pending":[{"item":"instructions/default.md","origin":"found"}]}`} {
		if report != "" {
			write(t, path, report)
		}
		if err := run([]string{"changes"}); err == nil || !strings.Contains(err.Error(), "hangar sync") {
			t.Errorf("expected a sync error for %q, got %v", report, err)
		}
		if data, err := os.ReadFile(listedPath(env)); err != nil || string(data) != string(saved) {
			t.Fatalf("the old list changed for %q: %s, %v", report, data, err)
		}
	}
}

func TestLostReportAfterFailedUploadKeepsNumberedChanges(t *testing.T) {
	home, status := pretendMachine(t)
	status("init", "--no-service", "--name", "alpha")
	dir := t.TempDir()
	t.Setenv("HANGAR_DIR", dir)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.origin.pushurl")
	t.Setenv("GIT_CONFIG_VALUE_0", filepath.Join(dir, "missing.git"))
	put(t, filepath.Join(home, ".claude", "CLAUDE.md"), "Be brief.")
	if text := status("init", "--no-service", "--name", "beta"); !strings.Contains(text, "git push") {
		t.Fatalf("expected the first upload to fail: %s", text)
	}
	status("changes")
	path := filepath.Join(dir, "listed.json")
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), "instructions/default.md") {
		t.Fatalf("missing numbered change: %s, %v", saved, err)
	}
	for _, name := range []string{"local.json", "state.json"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []string{"status", "changes"} {
		if err := run([]string{command}); err == nil || !strings.Contains(err.Error(), "hangar sync") {
			t.Errorf("%s should report the missing sync, got %v", command, err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(saved) {
		t.Errorf("the old list changed: %s, %v", data, err)
	}
}
