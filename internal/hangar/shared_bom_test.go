package hangar

import (
	"path/filepath"
	"strings"
	"testing"
)

// Windows editors can start a file with a byte order mark. A shared settings/codex.toml
// with one reads as TOML and applies, as a machine's own config.toml with one does.
func TestASharedCodexTomlWithAByteOrderMarkApplies(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".codex/config.toml": "model = \"before\"\n"})
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "\xef\xbb\xbfmodel = \"after\"\n")
	a.sync()
	id := ChangeID(a.MachineID(), "settings/codex.toml")
	for _, check := range a.changes()[id].Checks {
		if strings.Contains(check.Detail, "valid TOML") {
			t.Fatalf("the shared file should read as TOML, got %s", check.Detail)
		}
	}
	a.must(a.Accept([]string{id}, nil))
	report := b.sync()
	if got := b.read(".codex/config.toml"); !strings.HasPrefix(got, "model = \"after\"\n") {
		t.Fatalf("beta should take the shared model, problems %v:\n%s", report.Problems, got)
	}
}
