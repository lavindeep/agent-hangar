package place

import (
	"path/filepath"
	"testing"
)

func TestHooksAreLeftWhole(t *testing.T) {
	p := placer(t)
	original := `{"hooks": {"SessionStart": [], "PreToolUse": {}}}`
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"), original)
	s := Settings{Placer: p}
	s.Claude(path, nil, hooks("/bin/hangar"))
	if len(s.Problems) != 1 || read(t, path) != original {
		t.Fatalf("hooks Agent Hangar can't add to should stay whole, got %v:\n%s", s.Problems, read(t, path))
	}
}
