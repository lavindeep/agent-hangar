package hangar

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestUninstallRemovesHooksAndTrustOfAReleaseNamedBinary(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	b.env.Exe = "/opt/hangar-linux-amd64"
	b.sync()
	if !strings.Contains(b.read(".codex/config.toml"), "trusted_hash") {
		t.Fatal("beta should trust Agent Hangar's Codex hooks before it leaves")
	}
	problems, err := b.Uninstall(false)
	if err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json"} {
		if got := b.read(rel); strings.Contains(got, "hangar-linux-amd64") {
			t.Fatalf("%s still runs Agent Hangar:\n%s", rel, got)
		}
	}
	if got := b.read(".codex/config.toml"); strings.Contains(got, "trusted_hash") {
		t.Fatalf("config.toml still trusts Agent Hangar's hooks:\n%s", got)
	}
}

func TestAnOwnersHookThatMentionsAgentHangarStays(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "logger 'hangar hook session-start configured'"}]}]}}`,
	})
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".claude/settings.json"); !strings.Contains(got, "logger") {
		t.Fatalf("the owner's hook was taken for Agent Hangar's:\n%s", got)
	}
}

func TestMovingTheBinaryKeepsTheOwnersCodexHookWhereItsTrustIs(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.env.Exe = "/old/hangar"
	b.sync()

	// The owner adds a hook after Agent Hangar's and switches it off.
	hooksPath := b.path(".codex/hooks.json")
	var file struct {
		Hooks map[string][]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(b.read(".codex/hooks.json")), &file); err != nil {
		t.Fatal(err)
	}
	file.Hooks["SessionStart"] = append(file.Hooks["SessionStart"], map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": "echo owner"}},
	})
	data, _ := json.Marshal(file)
	write(t, hooksPath, string(data))
	write(t, b.path(".codex/config.toml"), b.read(".codex/config.toml")+
		fmt.Sprintf("\n[hooks.state.%q]\nenabled = false\ntrusted_hash = \"sha256:owner\"\n", hooksPath+":session_start:1:0"))

	b.env.Exe = "/new/hangar"
	b.sync()
	if err := json.Unmarshal([]byte(b.read(".codex/hooks.json")), &file); err != nil {
		t.Fatal(err)
	}
	var config struct {
		Hooks struct {
			State map[string]struct {
				Enabled     bool   `toml:"enabled"`
				TrustedHash string `toml:"trusted_hash"`
			} `toml:"state"`
		} `toml:"hooks"`
	}
	if err := toml.Unmarshal([]byte(b.read(".codex/config.toml")), &config); err != nil {
		t.Fatal(err)
	}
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
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".codex/hooks.json": `{"hooks": {}}`})
	// A backup that can't be read stops Agent Hangar from changing hooks.json.
	write(t, filepath.Join(b.env.Dir, "backup.zip"), "not a zip")
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".codex/hooks.json"); got != `{"hooks": {}}` {
		t.Fatalf("hooks.json changed without a backup:\n%s", got)
	}
	if got, err := os.ReadFile(b.path(".codex/config.toml")); err == nil && strings.Contains(string(got), "trusted_hash") {
		t.Fatalf("config.toml trusts hooks that aren't in hooks.json:\n%s", got)
	}
}

func TestAddingHooksKeepsTheOwnersOtherEntries(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"hooks": {"_comment": "do not delete my note", "Stop": [], "PostToolUse": {"odd": true}}}`,
		".codex/x":              "",
	})
	write(t, filepath.Join(w.root, "gamma", "home", ".claude", "settings.json"), `{"hooks": ["my-custom-list"]}`)
	c := w.machine("gamma", nil)
	b.env.Exe, c.env.Exe = "/opt/hangar", "/opt/hangar"
	b.sync()
	got := b.read(".claude/settings.json")
	for _, want := range []string{"do not delete my note", `"Stop": []`, `"odd": true`, "/opt/hangar"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in:\n%s", want, got)
		}
	}
	report := c.sync()
	if got := c.read(".claude/settings.json"); got != `{"hooks": ["my-custom-list"]}` {
		t.Fatalf("a hooks value that isn't an object was replaced:\n%s", got)
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "~/.claude/settings.json") {
		t.Fatalf("the layout Agent Hangar can't edit should be reported, got %v", report.Problems)
	}
}
