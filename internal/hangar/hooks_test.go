package hangar

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
	"github.com/pelletier/go-toml/v2"
)

func TestUninstallRemovesHooksAndTrustOfAReleaseNamedBinary(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.claudeAndCodex("beta")
	b.env.Exe = "/opt/hangar-linux-amd64"
	b.sync()
	if !strings.Contains(b.read(".codex/config.toml"), "trusted_hash") {
		t.Fatal("beta should trust Agent Hangar's Codex hooks before it leaves")
	}
	b.cleanUninstall()
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json"} {
		if got := b.read(rel); strings.Contains(got, "hangar-linux-amd64") {
			t.Fatalf("%s still runs Agent Hangar:\n%s", rel, got)
		}
	}
	if got := b.read(".codex/config.toml"); strings.Contains(got, "trusted_hash") {
		t.Fatalf("config.toml still trusts Agent Hangar's hooks:\n%s", got)
	}
}

func TestMovingTheBinaryKeepsTheOwnersCodexHookWhereItsTrustIs(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.env.Exe = "/old/hangar"
	b.sync()

	// The owner adds a hook after Agent Hangar's and switches it off.
	hooksPath := b.path(".codex/hooks.json")
	var file struct {
		Hooks map[string][]any `json:"hooks"`
	}
	testutil.NoError(t, json.Unmarshal([]byte(b.read(".codex/hooks.json")), &file))
	file.Hooks["SessionStart"] = append(file.Hooks["SessionStart"], map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": "echo owner"}},
	})
	data, _ := json.Marshal(file)
	write(t, hooksPath, string(data))
	b.write(".codex/config.toml", b.read(".codex/config.toml")+
		fmt.Sprintf("\n[hooks.state.%q]\nenabled = false\ntrusted_hash = \"sha256:owner\"\n", hooksPath+":session_start:1:0"))

	b.env.Exe = "/new/hangar"
	b.sync()
	testutil.NoError(t, json.Unmarshal([]byte(b.read(".codex/hooks.json")), &file))
	var config struct {
		Hooks struct {
			State map[string]struct {
				Enabled     bool   `toml:"enabled"`
				TrustedHash string `toml:"trusted_hash"`
			} `toml:"state"`
		} `toml:"hooks"`
	}
	testutil.NoError(t, toml.Unmarshal([]byte(b.read(".codex/config.toml")), &config))
	for index, group := range file.Hooks["SessionStart"] {
		encoded, _ := json.Marshal(group)
		if !strings.Contains(string(encoded), "echo owner") {
			continue
		}
		record := config.Hooks.State[fmt.Sprintf("%s:session_start:%d:0", hooksPath, index)]
		if record.Enabled || record.TrustedHash != "sha256:owner" {
			t.Fatalf("the owner's hook at %d should keep its own record, switched off, got %+v", index, record)
		}
		return
	}
	t.Fatal("the owner's hook is gone")
}

func TestCodexTrustIsWrittenOnlyForHooksThatWerePlaced(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{".codex/hooks.json": `{"hooks": {}}`})
	// A backup that can't be read stops Agent Hangar from changing hooks.json.
	write(t, filepath.Join(b.env.Dir, "backup.zip"), "not a zip")
	b.env.Exe = "/opt/hangar"
	b.sync()
	testutil.Equal(t, b.read(".codex/hooks.json"), `{"hooks": {}}`)
	if got, err := os.ReadFile(b.path(".codex/config.toml")); err == nil && strings.Contains(string(got), "trusted_hash") {
		t.Fatalf("config.toml trusts hooks that aren't in hooks.json:\n%s", got)
	}
}

func TestAddingHooksKeepsTheOwnersOtherEntries(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"hooks": {"_comment": "do not delete my note", "Stop": [], "PostToolUse": {"odd": true}, "SessionStart": [{"hooks":[{"type":"command","command":"logger 'hangar hook session-start configured'"}]}]}}`,
		".codex/x":              "",
	})
	write(t, filepath.Join(w.root, "gamma", "home", ".claude", "settings.json"), `{"hooks": ["my-custom-list"]}`)
	c := w.machine("gamma", nil)
	b.env.Exe, c.env.Exe = "/opt/hangar", "/opt/hangar"
	b.sync()
	got := b.read(".claude/settings.json")
	for _, want := range []string{"logger 'hangar hook session-start configured'", "do not delete my note", `"Stop": []`, `"odd": true`, "/opt/hangar"} {
		testutil.Require(t, strings.Contains(got, want), "missing %s in:\n%s", want, got)
	}
	report := c.sync()
	testutil.Equal(t, c.read(".claude/settings.json"), `{"hooks": ["my-custom-list"]}`)
	testutil.Contains(t, strings.Join(report.Problems, "\n"), "~/.claude/settings.json")
}

func TestHooksWithAnEscapedPathAreAgentHangarsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the path is escaped only for POSIX shells")
	}
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": "", ".gemini/config/x": ""})
	b.env.Exe = "/opt/my \"tools\"/$HOME/`x`/hangar"
	b.sync()
	b.cleanSync()
	b.env.Exe = "/opt/moved \"tools\"/hangar"
	b.cleanSync()
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json", ".gemini/config/hooks.json"} {
		got := b.read(rel)
		if strings.Count(got, "hook session-start") != 1 || !strings.Contains(got, "moved") {
			t.Fatalf("%s should hold one session-start hook, at the moved path:\n%s", rel, got)
		}
	}
	b.cleanUninstall()
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json", ".gemini/config/hooks.json"} {
		if got := b.read(rel); strings.Contains(got, "hook session-start") {
			t.Fatalf("uninstall left Agent Hangar's hook in %s:\n%s", rel, got)
		}
	}
	if got := b.read(".gemini/config/hooks.json"); strings.Contains(got, "hangar") {
		t.Fatalf("uninstall left Agent Hangar's entry:\n%s", got)
	}
	if got := b.read(".codex/config.toml"); strings.Contains(got, "trusted_hash") {
		t.Fatalf("uninstall left the hooks' trust:\n%s", got)
	}
}

func TestAHookAnEarlierBuildWroteUnescapedIsReplaced(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/old/$dir/hangar\" hook session-start --tool claude", "timeout": 15}]}]}}`,
	})
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".claude/settings.json"); strings.Count(got, "hook session-start") != 1 || strings.Contains(got, "/old/") {
		t.Fatalf("the old hook should be replaced by the new one:\n%s", got)
	}
}

func TestAHookRunsHangarFromAFolderWithShellCharactersInItsName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shells only")
	}
	a := newWorld(t).claude("alpha")
	a.env.Exe = filepath.Join(t.TempDir(), "dir\\$HOME`x`\"q", "hangar")
	write(t, a.env.Exe, "#!/bin/sh\necho ran \"$@\"\n")
	a.must(os.Chmod(a.env.Exe, 0o755))
	a.sync()
	var settings struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	a.must(json.Unmarshal([]byte(a.read(".claude/settings.json")), &settings))
	command := settings.Hooks["PreToolUse"][0].Hooks[0].Command
	out, err := exec.Command("sh", "-c", command).CombinedOutput()
	testutil.Require(t, err == nil && strings.TrimSpace(string(out)) == "ran hook guard --tool claude", "%s: %v %s", command, err, out)
}
