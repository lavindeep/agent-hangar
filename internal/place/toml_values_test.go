package place

import (
	"fmt"
	"path/filepath"
	"testing"
)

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

func TestASharedStringWithDELIsWritten(t *testing.T) {
	p := placer(t)
	path := filepath.Join(p.Home, ".codex", "config.toml")
	s := Settings{Placer: p}
	s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("key = \"a\\u007Fb\"\n"), nil)
	if got := read(t, path); len(s.Problems) != 0 || got != "key = \"a\\u007Fb\"\n" {
		t.Fatalf("got %v:\n%q", s.Problems, got)
	}
}
