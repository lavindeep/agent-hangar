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
