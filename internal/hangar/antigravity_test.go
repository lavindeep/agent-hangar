package hangar

import (
	"strings"
	"testing"
)

func TestAnOwnersAntigravityGroupNamedHangarStaysTheirs(t *testing.T) {
	w := newWorld(t)
	w.library()
	owner := `{"hangar": {"enabled": true, "SessionStart": [{"type": "command", "command": "printf owner-task"}]}, "other": {"enabled": false}}`
	b := w.machine("beta", map[string]string{".gemini/config/hooks.json": owner})
	b.env.Exe = "/opt/hangar"
	report := b.sync()
	if got := b.read(".gemini/config/hooks.json"); got != owner {
		t.Fatalf("the owner's hangar group was replaced:\n%s", got)
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "~/.gemini/config/hooks.json") {
		t.Fatalf("the clash should be reported, got %v", report.Problems)
	}
	problems, err := b.Uninstall(false)
	if err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	if got := b.read(".gemini/config/hooks.json"); got != owner {
		t.Fatalf("uninstall removed the owner's hangar group:\n%s", got)
	}
}
