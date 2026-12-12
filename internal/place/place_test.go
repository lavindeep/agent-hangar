package place

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func write(t *testing.T, path, content string) string {
	t.Helper()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	testutil.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	testutil.NoError(t, err)
	return string(data)
}

func placer(t *testing.T) Placer {
	t.Helper()
	home := t.TempDir()
	return Placer{Home: home, Library: filepath.Join(home, "library"), Backup: filepath.Join(home, "backup.zip")}
}

func requireSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skip("this Windows account can't create symlinks")
		}
	}
}

func TestLinkLeavesAFileWithItsOwnContentAlone(t *testing.T) {
	requireSymlinks(t)
	p := placer(t)
	source := write(t, filepath.Join(p.Library, "instructions", "default.md"), "library\n")
	dest := write(t, filepath.Join(p.Home, ".claude", "CLAUDE.md"), "mine\n")
	testutil.Require(t, p.Inspect(dest, source) == Differs, "a file with its own content should read as Differs")
	if err := p.Link(dest, source); err == nil || read(t, dest) != "mine\n" {
		t.Fatal("Link replaced a file that had its own content")
	}

	// Replace is the owner's explicit choice, and it saves the file first.
	testutil.NoError(t, p.Replace(dest, source))
	testutil.Require(t, p.Inspect(dest, source) == Linked && read(t, dest) == "library\n", "Replace should leave a link to the library's file")
	archive, err := zip.OpenReader(p.Backup)
	testutil.NoError(t, err)
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != ".claude/CLAUDE.md" {
		t.Fatalf("the replaced file should be the one backup entry, got %d entries", len(archive.File))
	}
}

func TestLinkTakesOverAnIdenticalCopyAndLeavesForeignLinks(t *testing.T) {
	requireSymlinks(t)
	p := placer(t)
	source := write(t, filepath.Join(p.Library, "skills", "review", "SKILL.md"), "x\n")
	skill := filepath.Dir(source)
	copyDest := filepath.Join(p.Home, ".claude", "skills", "review")
	write(t, filepath.Join(copyDest, "SKILL.md"), "x\n")
	write(t, filepath.Join(copyDest, ".DS_Store"), "clutter")
	if err := p.Link(copyDest, skill); err != nil || !p.Owns(copyDest) {
		t.Fatalf("an identical copy should become a link: %v", err)
	}
	// What the comparison skipped is in the backup, not gone.
	archive, err := zip.OpenReader(p.Backup)
	testutil.NoError(t, err)
	saved := false
	for _, file := range archive.File {
		saved = saved || file.Name == ".claude/skills/review/.DS_Store"
	}
	archive.Close()
	testutil.Require(t, saved, "the copy's extra file was deleted without a backup")

	elsewhere := write(t, filepath.Join(p.Home, "dotfiles", "SKILL.md"), "y\n")
	foreign := filepath.Join(p.Home, ".codex", "skills", "review")
	os.MkdirAll(filepath.Dir(foreign), 0o755)
	testutil.NoError(t, os.Symlink(filepath.Dir(elsewhere), foreign))
	if p.Inspect(foreign, skill) != Foreign || p.Link(foreign, skill) == nil {
		t.Fatal("a link to somewhere else isn't Agent Hangar's to replace")
	}
	testutil.Slice(t, p.Prune(filepath.Dir(foreign), map[string]bool{}), nil)
	if removed := p.Prune(filepath.Dir(copyDest), map[string]bool{}); len(removed) != 1 {
		t.Fatalf("Prune should remove Agent Hangar's own link once it isn't wanted, got %v", removed)
	}
}

func TestJSONSetsItsKeysAndKeepsTheRestInOrder(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"),
		"{\n  \"zebra\": 1,\n  \"theme\": \"light\",\n  \"permissions\": {\"allow\": [\"Bash(ls)\"]},\n  \"apple\": \"<b>&\"\n}\n")
	s := Settings{Placer: p}
	s.Claude(path, []byte(`{"theme": "dark", "permissions": {"defaultMode": "plan"}}`), nil)
	if len(s.Problems) != 0 {
		t.Fatal(s.Problems)
	}
	got := read(t, path)
	want := "{\n  \"zebra\": 1,\n  \"theme\": \"dark\",\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(ls)\"\n    ],\n    \"defaultMode\": \"plan\"\n  },\n  \"apple\": \"<b>&\"\n}\n"
	testutil.Require(t, got == want, "got:\n%s\nwant:\n%s", got, want)

	// A second run changes nothing and writes nothing.
	s = Settings{Placer: p}
	s.Claude(path, []byte(`{"theme": "dark"}`), nil)
	testutil.Require(t, len(s.Changed) == 0, "an unchanged settings file was written again")

	broken := write(t, filepath.Join(p.Home, ".claude", "broken.json"), "{not json")
	s.Claude(broken, []byte(`{"theme": "dark"}`), nil)
	if len(s.Problems) != 1 || read(t, broken) != "{not json" {
		t.Fatal("a settings file that isn't valid JSON should be reported and left alone")
	}
}

func TestTOMLSetsKeysAndKeepsCommentsAndOtherTables(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".codex", "config.toml"),
		"model = \"gpt\" # mine\n\n[features]\nmemories = true\nweb = true\n\n[projects.'C:\\Users\\me']\ntrust_level = \"trusted\"\n")
	s := Settings{Placer: p}
	s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("approval = \"never\"\n[features]\nmemories = false\n[memories]\nuse_memories = false\n"), nil)
	if len(s.Problems) != 0 {
		t.Fatal(s.Problems)
	}
	got := read(t, path)
	for _, want := range []string{"model = \"gpt\" # mine", "memories = false", "web = true", "[projects.'C:\\Users\\me']", "[memories]\nuse_memories = false"} {
		testutil.Require(t, strings.Contains(got, want), "missing %q in:\n%s", want, got)
	}
	var parsed map[string]any
	if err := toml.Unmarshal([]byte(got), &parsed); err != nil || parsed["approval"] != "never" {
		t.Fatalf("a top-level key should be set above the first table: %v\n%s", err, got)
	}
}

func hooks(exe string) []Hook {
	return []Hook{
		{Event: "SessionStart", Command: `"` + exe + `" hook session-start --tool codex`, Timeout: 15},
		{Event: "PreToolUse", Matcher: "Bash|PowerShell", Command: `"` + exe + `" hook guard --tool codex`, Timeout: 10},
	}
}

func TestHooksKeepTheOwnersHooksAndReplaceOutdatedHangarOnes(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"), `{"hooks": {
		"SessionStart": [{"hooks": [{"type": "command", "command": "echo mine"}]}],
		"PreToolUse": [{"matcher": "Bash|PowerShell", "hooks": [
			{"type": "command", "command": "\"/old/hangar\" hook guard --tool claude", "timeout": 10},
			{"type": "command", "command": "echo also mine"}]}],
		"Stop": [{"hooks": [{"type": "command", "command": "echo done"}]}]}}`)
	s := Settings{Placer: p}
	s.Claude(path, nil, hooks("/new/hangar"))
	got := read(t, path)
	for _, want := range []string{"echo mine", "echo also mine", "echo done", `/new/hangar\" hook guard`, `/new/hangar\" hook session-start`} {
		testutil.Require(t, strings.Contains(got, want), "missing %q in:\n%s", want, got)
	}
	testutil.Require(t, !strings.Contains(got, "/old/hangar"), "the outdated Agent Hangar hook is still there:\n%s", got)

	s = Settings{Placer: p}
	s.Claude(path, nil, hooks("/new/hangar"))
	testutil.Require(t, len(s.Changed) == 0, "installing the same hooks twice rewrote the file")
}

func TestCodexHooksAreRecordedAsTrustedAtTheirPositions(t *testing.T) {
	p := placer(t)
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"),
		`{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo mine"}]}]}}`)
	configPath := filepath.Join(p.Home, ".codex", "config.toml")
	s := Settings{Placer: p}
	s.Codex(hooksPath, configPath, nil, hooks("/bin/hangar"))
	if len(s.Problems) != 0 {
		t.Fatal(s.Problems)
	}
	var config struct {
		Hooks struct {
			State map[string]struct {
				TrustedHash string `toml:"trusted_hash"`
				Enabled     bool   `toml:"enabled"`
			} `toml:"state"`
		} `toml:"hooks"`
	}
	testutil.NoError(t, toml.Unmarshal([]byte(read(t, configPath)), &config))
	// Agent Hangar's session hook sits after the owner's, at index 1. Its guard is alone, at 0.
	session := config.Hooks.State[hooksPath+":session_start:1:0"]
	guard := config.Hooks.State[hooksPath+":pre_tool_use:0:0"]
	if !session.Enabled || !guard.Enabled {
		t.Fatalf("both hooks should be trusted and on, got %+v", config.Hooks.State)
	}
	// Codex hashes this exact text: canonical JSON with sorted keys, no spaces, and the
	// quotes and pipe left as they are.
	command := `\"/bin/hangar\" hook guard --tool codex`
	if runtime.GOOS == "windows" {
		command = "& " + command + "; exit $LASTEXITCODE"
	}
	identity := `{"event_name":"pre_tool_use","hooks":[{"async":false,"command":"` + command + `","timeout":10,"type":"command"}],"matcher":"Bash|PowerShell"}`
	sum := sha256.Sum256([]byte(identity))
	if want := "sha256:" + hex.EncodeToString(sum[:]); guard.TrustedHash != want {
		t.Fatalf("trust hash is %s, want %s", guard.TrustedHash, want)
	}
}

func TestRemovingCodexHooksCarriesTheOwnersTrustToItsNewPosition(t *testing.T) {
	p := placer(t)
	// The owner added a hook after Agent Hangar's, so Codex trusts it at position 1.
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"), `{"hooks": {"SessionStart": [
		{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]},
		{"hooks": [{"type": "command", "command": "echo mine"}]}]}}`)
	key := hooksPath + ":session_start:"
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), fmt.Sprintf(
		"[hooks.state.%q]\ntrusted_hash = \"sha256:hangar\"\n\n[hooks.state.%q]\ntrusted_hash = \"sha256:mine\"\nenabled = true\n", key+"0:0", key+"1:0"))

	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if len(s.Problems) != 0 {
		t.Fatal(s.Problems)
	}
	if got := read(t, hooksPath); strings.Contains(got, "hangar") || !strings.Contains(got, "echo mine") {
		t.Fatalf("hooks.json should hold only the owner's hook:\n%s", got)
	}
	var config struct {
		Hooks struct {
			State map[string]struct {
				TrustedHash string `toml:"trusted_hash"`
			} `toml:"state"`
		} `toml:"hooks"`
	}
	testutil.NoError(t, toml.Unmarshal([]byte(read(t, configPath)), &config))
	testutil.Equal(t, config.Hooks.State[key+"0:0"].TrustedHash, "sha256:mine")
}

func TestRemovingCodexHooksLeavesHooksAloneWhenConfigCantBeRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file this user can't read")
	}
	p := placer(t)
	original := `{"hooks": {"SessionStart": [
		{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]},
		{"hooks": [{"type": "command", "command": "echo mine"}]}]}}`
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"), original)
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), "")
	testutil.NoError(t, os.Chmod(configPath, 0))
	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if len(s.Problems) != 1 || read(t, hooksPath) != original {
		t.Fatalf("hooks.json should stay as it was until config.toml can be read, got %v", s.Problems)
	}
}

func TestFailedLinkCreationLeavesTheOwnersCopyInPlace(t *testing.T) {
	p := placer(t)
	dest := write(t, filepath.Join(p.Home, ".claude", "CLAUDE.md"), "mine\n")
	// A NUL makes symlink creation fail even on a machine that supports links.
	testutil.Require(t, p.Replace(dest, p.Library+"\x00") != nil, "expected link creation to fail")
	testutil.Equal(t, read(t, dest), "mine\n")
}

func TestLinkOnlyTreatsLFAndCRLFAsEqualInText(t *testing.T) {
	requireSymlinks(t)
	p := placer(t)
	source := filepath.Join(p.Library, "skills", "review")
	dest := filepath.Join(p.Home, ".claude", "skills", "review")
	write(t, filepath.Join(source, "SKILL.md"), "review\r\n")
	write(t, filepath.Join(dest, "SKILL.md"), "review\n")
	for _, pair := range [][2]string{
		{"\x00\r\n", "\x00\n"}, {"\xff\r\n", "\xff\n"},
		{"line\r", "line\n"}, {"line \r\n", "line\n"}, {"line\r\n", "line"},
	} {
		write(t, filepath.Join(source, "data.txt"), pair[0])
		write(t, filepath.Join(dest, "data.txt"), pair[1])
		testutil.Check(t, p.Inspect(dest, source) == Differs, "a real difference in data should keep the skill separate: %q", pair)
	}
	write(t, filepath.Join(source, "data.txt"), "line\r\n")
	write(t, filepath.Join(dest, "data.txt"), "line\n")
	write(t, p.Backup, "unreadable backup")
	if err := p.Link(dest, source); err == nil || IsLink(dest) || read(t, filepath.Join(dest, "data.txt")) != "line\n" {
		t.Fatal("the original skill must stay in place if it can't be backed up")
	}
}

func TestLineEndingsCountInBinaryAssetsAndExecutableSkills(t *testing.T) {
	p := placer(t)
	src, dst := filepath.Join(p.Library, "skill"), filepath.Join(p.Home, "skill")
	const pgm = "P5\n3 1\n255\n"
	write(t, filepath.Join(src, "grid.pgm"), pgm+"\n\r\n")
	write(t, filepath.Join(dst, "grid.pgm"), pgm+"\r\n\n")
	testutil.Check(t, !SameContent(src, dst), "different pixels should never count as a text match")
	lib := write(t, filepath.Join(src, "scripts", "run.sh"), "#!/bin/sh\r\n")
	local := write(t, filepath.Join(dst, "scripts", "run.sh"), "#!/bin/sh\n")
	testutil.Check(t, p.Inspect(local, lib) == Differs, "a shell may read a carriage return as part of a command")
	if runtime.GOOS != "windows" {
		for dir, ending := range map[string]string{src: "\r\n", dst: "\n"} {
			py := write(t, filepath.Join(dir, "scripts", "tool.py"), "#!/usr/bin/python3"+ending)
			testutil.NoError(t, os.Chmod(py, 0o755))
		}
		if SameContent(filepath.Join(dst, "scripts", "tool.py"), filepath.Join(src, "scripts", "tool.py")) {
			t.Error("a carriage return changes the interpreter a script needs")
		}
	}
}
