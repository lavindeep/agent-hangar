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
)

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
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
	if p.Inspect(dest, source) != Differs {
		t.Fatal("a file with its own content should read as Differs")
	}
	if err := p.Link(dest, source); err == nil || read(t, dest) != "mine\n" {
		t.Fatal("Link replaced a file that had its own content")
	}

	// Replace is the owner's explicit choice, and it saves the file first.
	if err := p.Replace(dest, source); err != nil {
		t.Fatal(err)
	}
	if p.Inspect(dest, source) != Linked || read(t, dest) != "library\n" {
		t.Fatal("Replace should leave a link to the library's file")
	}
	archive, err := zip.OpenReader(p.Backup)
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	saved := false
	for _, file := range archive.File {
		saved = saved || file.Name == ".claude/skills/review/.DS_Store"
	}
	archive.Close()
	if !saved {
		t.Fatal("the copy's extra file was deleted without a backup")
	}

	elsewhere := write(t, filepath.Join(p.Home, "dotfiles", "SKILL.md"), "y\n")
	foreign := filepath.Join(p.Home, ".codex", "skills", "review")
	os.MkdirAll(filepath.Dir(foreign), 0o755)
	if err := os.Symlink(filepath.Dir(elsewhere), foreign); err != nil {
		t.Fatal(err)
	}
	if p.Inspect(foreign, skill) != Foreign || p.Link(foreign, skill) == nil {
		t.Fatal("a link to somewhere else isn't Agent Hangar's to replace")
	}
	if removed := p.Prune(filepath.Dir(foreign), map[string]bool{}); len(removed) != 0 {
		t.Fatalf("Prune removed a link Agent Hangar didn't make: %v", removed)
	}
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
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	// A second run changes nothing and writes nothing.
	s = Settings{Placer: p}
	s.Claude(path, []byte(`{"theme": "dark"}`), nil)
	if len(s.Changed) != 0 {
		t.Fatal("an unchanged settings file was written again")
	}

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
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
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
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "/old/hangar") {
		t.Fatalf("the outdated Agent Hangar hook is still there:\n%s", got)
	}

	s = Settings{Placer: p}
	s.Claude(path, nil, hooks("/new/hangar"))
	if len(s.Changed) != 0 {
		t.Fatal("installing the same hooks twice rewrote the file")
	}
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
	if err := toml.Unmarshal([]byte(read(t, configPath)), &config); err != nil {
		t.Fatal(err)
	}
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
	if err := toml.Unmarshal([]byte(read(t, configPath)), &config); err != nil {
		t.Fatal(err)
	}
	if got := config.Hooks.State[key+"0:0"].TrustedHash; got != "sha256:mine" {
		t.Fatalf("the owner's hook moved to position 0 and should keep its trust there, got %q", got)
	}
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
	if err := os.Chmod(configPath, 0); err != nil {
		t.Fatal(err)
	}
	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if len(s.Problems) != 1 || read(t, hooksPath) != original {
		t.Fatalf("hooks.json should stay as it was until config.toml can be read, got %v", s.Problems)
	}
}

func TestOnlyTheCommandsAgentHangarWritesAreItsHooks(t *testing.T) {
	for command, want := range map[string]bool{
		`"/opt/hangar" hook guard --tool claude`:                                  true,
		`"/home/me/bin/hangar-linux-amd64" hook session-start --tool codex`:       true,
		`& "C:/Users/me/hangar.exe" hook guard --tool codex; exit $LASTEXITCODE`:  true,
		`logger 'hangar hook session-start configured'`:                           false,
		`"/opt/hangar" hook guard --tool claude && echo mine`:                     false,
		`"/opt/hangar" hook session-start --tool antigravity || exit 0`:           false,
		`& "C:/tools/audit.exe" hook guard --tool claude`:                         false,
		`"/opt/hangar" hook guard --tool codex; exit $LASTEXITCODE`:               false,
		`& "C:/Users/me/hangar.exe" hook guard --tool claude; exit $LASTEXITCODE`: false,
	} {
		handler := NewObject()
		handler.Set("command", command)
		if got := isHangarHandler(handler); got != want {
			t.Errorf("%s: got %v, want %v", command, got, want)
		}
	}
}

func TestRemovingATOMLTableKeepsTheCommentsOfTheNextOne(t *testing.T) {
	text := "[hooks.state.\"/h/hooks.json:session_start:0:0\"]\nenabled = true\n\n# my projects\n[projects.x]\ntrust_level = \"trusted\"\n"
	if got, want := dropTOML(text, []string{"hooks", "state", "/h/hooks.json:session_start:0:0"}), "\n# my projects\n[projects.x]\ntrust_level = \"trusted\"\n"; got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemovingCodexHooksLeavesHooksAloneWhenConfigIsBroken(t *testing.T) {
	p := placer(t)
	original := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]}]}}`
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"), original)
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), "model = \n")
	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if len(s.Problems) != 1 || read(t, hooksPath) != original {
		t.Fatalf("hooks.json should stay until config.toml can be cleaned too, got %v", s.Problems)
	}
}

func TestRemovingCodexTrustKeepsANanValue(t *testing.T) {
	p := placer(t)
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"),
		`{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]}]}}`)
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), fmt.Sprintf(
		"limit = nan\n\n[[limits]]\nlimit = nan\n\n[hooks.state.%q]\ntrusted_hash = \"sha256:hangar\"\n", hooksPath+":session_start:0:0"))
	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if got := read(t, configPath); len(s.Problems) != 0 || got != "limit = nan\n\n[[limits]]\nlimit = nan\n" {
		t.Fatalf("the trust record should go and nan should stay, got %v:\n%s", s.Problems, got)
	}
}

func TestTOMLKeepsLineEndingsAndCommentsOfMultiLineValues(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".codex", "config.toml"),
		"model = \"a\"\r\napproval_policy = \"never\"\r\nroots = [\r\n  \"/tmp\",\r\n] # keep workspace restriction\r\n")
	s := Settings{Placer: p}
	s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("model = \"b\"\nroots = [\"/var\"]\n"), nil)
	want := "model = \"b\"\r\napproval_policy = \"never\"\r\nroots = [\"/var\"] # keep workspace restriction\r\n"
	if got := read(t, path); len(s.Problems) != 0 || got != want {
		t.Fatalf("got %v:\n%q\nwant:\n%q", s.Problems, got, want)
	}
}

func TestTOMLKeepsTheLineEndingsInsideMultiLineStrings(t *testing.T) {
	for name, file := range map[string]string{
		"CRLF":  "notes = \"\"\"\r\none\r\ntwo\"\"\"\r\nmodel = \"a\"\r\n",
		"mixed": "notes = \"\"\"\none\ntwo\"\"\"\r\nmodel = \"a\"\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := placer(t)
			path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), file)
			notes, _, _ := strings.Cut(file, "model")
			s := Settings{Placer: p}
			s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte(notes+"model = \"b\"\n"), nil)
			if got, want := read(t, path), strings.Replace(file, `"a"`, `"b"`, 1); len(s.Problems) != 0 || got != want {
				t.Fatalf("got %v:\n%q\nwant:\n%q", s.Problems, got, want)
			}
		})
	}
}

func TestTOMLAddsLinesWithTheFilesEndings(t *testing.T) {
	for file, want := range map[string]string{
		"x = 1\r\ny = 2": "x = 1\r\ny = 2\r\nz = 3\r\n\r\n[t]\r\nk = 4\r\n",
		"x = 1\r\n":      "x = 1\r\nz = 3\r\n\r\n[t]\r\nk = 4\r\n",
	} {
		p := placer(t)
		path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), file)
		s := Settings{Placer: p}
		s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("z = 3\n[t]\nk = 4\n"), nil)
		if got := read(t, path); len(s.Problems) != 0 || got != want {
			t.Fatalf("from %q got %v:\n%q\nwant:\n%q", file, s.Problems, got, want)
		}
	}
}
