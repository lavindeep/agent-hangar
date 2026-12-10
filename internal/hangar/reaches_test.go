package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Only a machine's own instructions file becomes the default when it is accepted, so an
// edit that adds instructions/default.md reaches no other machine.
func TestAnEditThatAddsTheDefaultInstructionsReachesNoMachine(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/x": ""})
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, filepath.Join(a.Folder(), "instructions", "default.md"), "Be brief.\n")
	a.sync()
	id := ChangeID(a.MachineID(), "instructions/default.md")
	change, waiting := a.changes()[id]
	if !waiting || change.Origin != "edit" || len(change.Reaches) != 0 {
		t.Fatalf("the edit should reach no machine, got %+v", change)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	if _, err := os.Lstat(b.path(".claude/CLAUDE.md")); err == nil {
		t.Fatal("beta got the accepted file, so the dashboard should have named it")
	}
}

// A shared settings file reaches only the machines with the tool that reads it.
func TestSharedSettingsReachOnlyMachinesWithTheirTool(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	g := w.machine("gamma", map[string]string{".claude/x": ""})
	write(t, filepath.Join(a.Folder(), "settings", "claude.json"), "{\"model\": \"opus\"}\n")
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "model = \"o3\"\n")
	a.sync()
	changes := a.changes()
	if got := changes[ChangeID(a.MachineID(), "settings/claude.json")].Reaches; !slices.Equal(got, []string{g.MachineID()}) {
		t.Fatalf("claude.json should reach gamma only, not %s, got %v", b.MachineID(), got)
	}
	if got := changes[ChangeID(a.MachineID(), "settings/codex.toml")].Reaches; len(got) != 0 {
		t.Fatalf("no other machine has Codex, got %v", got)
	}
}
