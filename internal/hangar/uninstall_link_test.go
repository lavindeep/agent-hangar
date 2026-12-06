package hangar

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUninstallLeavesHooksBehindALinkedAntigravityConfigFolder(t *testing.T) {
	w := newWorld(t)
	home := filepath.Join(w.root, "linked", "home")
	dotfiles := filepath.Join(w.root, "dotfiles", "gemini-config")
	hooks := `{"owner-hook": {"enabled": true}, "hangar": {"enabled": true}}` + "\n"
	write(t, filepath.Join(dotfiles, "hooks.json"), hooks)
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, filepath.Join(home, ".gemini", "config")); err != nil {
		t.Fatal(err)
	}
	m := w.machine("linked", nil)
	if problems, err := m.Uninstall(false); err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	if got, _ := os.ReadFile(filepath.Join(dotfiles, "hooks.json")); string(got) != hooks {
		t.Fatalf("uninstall wrote through a link sync leaves alone:\n%s", got)
	}
}
