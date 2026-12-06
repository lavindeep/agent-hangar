package hangar

import "testing"

// Keeping a found skill keeps the copy that was shown. A different copy of it in another
// tool still waits for its own decision, as the problem message promises.
func TestKeepingOneCopyStillOffersADifferentCopyInAnotherTool(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	write(t, b.path(".claude/skills/extra/SKILL.md"), "---\nname: extra\ndescription: Extra.\n---\nBeta Claude copy.\n")
	write(t, b.path(".codex/skills/extra/SKILL.md"), "---\nname: extra\ndescription: Extra.\n---\nBeta Codex copy.\n")
	b.sync()
	a.sync()
	id := ChangeID(b.MachineID(), "skills/extra")
	first := a.changes()[id].LiveOn
	a.must(a.KeepLocal([]string{id}, nil))
	b.sync()
	a.sync()
	change, waiting := a.changes()[id]
	if !waiting || len(change.LiveOn) != 1 || change.LiveOn[0] == first[0] {
		t.Fatalf("the other copy should wait after %v was kept: %v %+v", first, waiting, change.LiveOn)
	}
}
