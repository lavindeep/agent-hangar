package hangar

import (
	"runtime"
	"strings"
	"testing"
)

func TestHooksWithAnEscapedPathAreAgentHangarsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the path is escaped only for POSIX shells")
	}
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	b.env.Exe = "/opt/my \"tools\"/$HOME/`x`/hangar"
	b.sync()
	b.env.Exe = "/opt/moved \"tools\"/hangar"
	b.sync()
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json"} {
		got := b.read(rel)
		if strings.Count(got, "hook session-start") != 1 || !strings.Contains(got, "moved") {
			t.Fatalf("%s should hold one session-start hook, at the moved path:\n%s", rel, got)
		}
	}
	if problems, err := b.Uninstall(false); err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json"} {
		if got := b.read(rel); strings.Contains(got, "hook session-start") {
			t.Fatalf("uninstall left Agent Hangar's hook in %s:\n%s", rel, got)
		}
	}
	if got := b.read(".codex/config.toml"); strings.Contains(got, "trusted_hash") {
		t.Fatalf("uninstall left the hooks' trust:\n%s", got)
	}
}

func TestAHookAnEarlierBuildWroteUnescapedIsReplaced(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/old/$dir/hangar\" hook session-start --tool claude", "timeout": 15}]}]}}`,
	})
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".claude/settings.json"); strings.Count(got, "hook session-start") != 1 || strings.Contains(got, "/old/") {
		t.Fatalf("the old hook should be replaced by the new one:\n%s", got)
	}
}
