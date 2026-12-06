package hangar

import (
	"strings"
	"testing"
)

func TestASettingsFileWithAStrayBraceIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	w.library()
	broken := "{\n  \"theme\": \"dark\"\n}}\n  \"env\": {\"IMPORTANT_VAR\": \"keep-me\"}\n}\n"
	b := w.machine("beta", map[string]string{".claude/settings.json": broken})
	b.env.Exe = "/opt/hangar"
	report := b.sync()
	if got := b.read(".claude/settings.json"); got != broken {
		t.Fatalf("the file was rewritten without what follows the stray brace:\n%s", got)
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "isn't valid JSON") {
		t.Fatalf("the broken file should be reported, got %v", report.Problems)
	}
}
