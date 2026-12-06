package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsPolish(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	bom := "\xef\xbb\xbf"
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"key_<>&": "value"}`,
		".codex/config.toml":    bom + "[features]\nmemories = true\n",
	})
	elsewhere := filepath.Join(w.root, "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b.path(".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, b.path(".gemini/config")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(a.Folder(), "settings", "antigravity.json"), `{"theme": "dark"}`)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/antigravity.json")}, nil))

	b.env.Exe = "/opt/hangar"
	report := b.sync()
	problems := strings.Join(report.Problems, "\n")
	if got := b.read(".claude/settings.json"); !strings.Contains(got, `"key_<>&"`) {
		t.Fatalf("a key with <, > or & should be written as it is:\n%s", got)
	}
	if got := b.read(".codex/config.toml"); !strings.HasPrefix(got, bom+"[features]") || !strings.Contains(got, "trusted_hash") {
		t.Fatalf("a config.toml with a byte order mark should be edited and keep the mark, problems %v:\n%q", report.Problems, got)
	}
	if strings.Count(problems, "~/.gemini/config links to") != 1 {
		t.Fatalf("the linked Antigravity folder should be reported once, got %v", report.Problems)
	}
	if !strings.Contains(problems, "settings/antigravity.json") {
		t.Fatalf("a settings file no tool reads should be reported, got %v", report.Problems)
	}

	if _, err := b.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	if got := b.read(".codex/config.toml"); got != bom+"[features]\nmemories = true\n" {
		t.Fatalf("uninstall should take Agent Hangar's trust out of a config.toml with a byte order mark:\n%q", got)
	}
}
