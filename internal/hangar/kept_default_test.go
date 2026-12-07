package hangar

import "testing"

// Claude Code and Codex each have their own instructions, and the owner keeps both on the
// machine, in either order. Neither comes back, and neither takes the other's name.
func TestKeepingBothToolsInstructionsLeavesNothingWaiting(t *testing.T) {
	codexFile, claudeFile := "instructions/linuxbox-codex.md", "instructions/default.md"
	for _, order := range [][2]string{{codexFile, claudeFile}, {claudeFile, codexFile}} {
		t.Run(order[0], func(t *testing.T) {
			w := newWorld(t)
			claude, codex := "# My rules\n", "# Codex rules\n"
			a := w.machine("linuxbox", map[string]string{".claude/CLAUDE.md": claude, ".codex/AGENTS.md": codex})
			a.must(a.KeepLocal([]string{ChangeID(a.MachineID(), order[0])}, nil))
			a.sync()
			second := ChangeID(a.MachineID(), order[1])
			if left := a.changes(); len(left) != 1 || left[second].Item == "" {
				t.Fatalf("only %s should wait, under the same name: %+v", order[1], left)
			}
			a.must(a.KeepLocal([]string{second}, nil))
			for range 3 {
				a.sync()
				if left := a.changes(); len(left) != 0 {
					t.Fatalf("both files were kept, but these wait: %+v", left)
				}
			}
			if a.read(".claude/CLAUDE.md") != claude || a.read(".codex/AGENTS.md") != codex {
				t.Fatal("a kept file changed")
			}
		})
	}
}
