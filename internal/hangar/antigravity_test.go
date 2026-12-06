package hangar

import (
	"runtime"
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

func TestAgentHangarsAntigravityEntryWithAnEscapedPathIsItsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the path is escaped only for POSIX shells")
	}
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	b.env.Exe = "/opt/my \"tools\"/$HOME/hangar"
	b.sync()
	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("Agent Hangar's own entry was taken for the owner's: %v", report.Problems)
	}
	if problems, err := b.Uninstall(false); err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	if got := b.read(".gemini/config/hooks.json"); strings.Contains(got, "hangar") {
		t.Fatalf("uninstall left Agent Hangar's entry:\n%s", got)
	}
}

func TestAnOwnersEditToAgentHangarsAntigravityCommandStays(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	b.env.Exe = "/opt/hangar"
	b.sync()
	edited := strings.ReplaceAll(b.read(".gemini/config/hooks.json"), "--tool antigravity", "--tool antigravity > hook.log")
	write(t, b.path(".gemini/config/hooks.json"), edited)
	b.sync()
	if problems, err := b.Uninstall(false); err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	if got := b.read(".gemini/config/hooks.json"); got != edited {
		t.Fatalf("the owner's edited entry was replaced or removed:\n%s", got)
	}
}
