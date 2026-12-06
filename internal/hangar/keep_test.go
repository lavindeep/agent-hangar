package hangar

import (
	"os"
	"runtime"
	"testing"
)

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

// A keep covers the folder itself, so a second tool that reads the same folder neither
// offers it again nor links the library over it.
func TestAKeptSkillStaysKeptInAToolThatReadsTheSameFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const extra = "---\nname: extra\ndescription: Extra.\n---\nBeta's copy.\n"
	write(t, b.path(".claude/skills/extra/SKILL.md"), extra)
	b.sync()
	a.sync()
	id := ChangeID(b.MachineID(), "skills/extra")
	a.must(a.KeepLocal([]string{id}, nil))
	b.sync()

	b.must(os.Symlink(b.path(".claude"), b.path(".codex")))
	b.sync()
	a.sync()
	if _, waiting := a.changes()[id]; waiting {
		t.Fatal("Codex offered the skill that was kept in the same folder")
	}

	// The library gets the same skill from alpha. Beta's kept copy stays its own.
	write(t, a.path(".claude/skills/extra/SKILL.md"), extra)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/extra")}, nil))
	b.sync()
	if b.isLink(".claude/skills/extra") {
		t.Fatal("the library's link replaced the kept copy")
	}
}
