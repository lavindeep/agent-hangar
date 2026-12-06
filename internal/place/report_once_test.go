package place

import (
	"fmt"
	"path/filepath"
	"testing"
)

// A problem reported once mustn't hide a later failure: uninstall reaching the same
// config.toml again must still leave hooks.json alone when the trust records can't move.
func TestARepeatedTrustFailureStillStopsUninstall(t *testing.T) {
	p := placer(t)
	original := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]}, {"hooks": [{"type": "command", "command": "echo owner"}]}]}}`
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"), original)
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), fmt.Sprintf(
		"hooks.state.%q.trusted_hash = \"sha256:hangar\"\n", hooksPath+":session_start:0:0"))
	s := Settings{Placer: p}
	for range 2 {
		s.RemoveCodexHooks(hooksPath, configPath)
		if got := read(t, hooksPath); got != original {
			t.Fatalf("hooks.json changed although its trust records couldn't move, problems %v:\n%s", s.Problems, got)
		}
	}
	if len(s.Problems) != 1 {
		t.Fatalf("the failure should be reported once, got %v", s.Problems)
	}
}
