package hangar

import (
	"os"
	"runtime"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// Keeping a found skill keeps the copy that was shown. A different copy of it in another
// tool still waits for its own decision, as the problem message promises.
func TestKeepingOneCopyStillOffersADifferentCopyInAnotherTool(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	b.write(".claude/skills/extra/SKILL.md", "---\nname: extra\ndescription: Extra.\n---\nBeta Claude copy.\n")
	b.write(".codex/skills/extra/SKILL.md", "---\nname: extra\ndescription: Extra.\n---\nBeta Codex copy.\n")
	b.sync()
	a.sync()
	id := b.changeID("skills/extra")
	first := a.changes()[id].LiveOn
	a.keep(id)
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
	a, b := newWorld(t).pair()
	const extra = "---\nname: extra\ndescription: Extra.\n---\nBeta's copy.\n"
	b.write(".claude/skills/extra/SKILL.md", extra)
	b.sync()
	a.sync()
	id := b.changeID("skills/extra")
	a.keep(id)
	b.sync()

	b.must(os.Symlink(b.path(".claude"), b.path(".codex")))
	b.sync()
	a.sync()
	a.expectPending(id, false)

	// The library gets the same skill from alpha. Beta's kept copy stays its own.
	a.write(".claude/skills/extra/SKILL.md", extra)
	a.syncAndAccept("skills/extra")
	b.sync()
	testutil.Require(t, !b.isLink(".claude/skills/extra"), "the library's link replaced the kept copy")
}

// Claude Code and Codex each have their own instructions, and the owner keeps both on the
// machine, in either order. Neither comes back, and neither takes the other's name.
func TestKeepingBothToolsInstructionsLeavesNothingWaiting(t *testing.T) {
	codexFile, claudeFile := "instructions/linuxbox-codex.md", defaultRules
	for _, order := range [][2]string{{codexFile, claudeFile}, {claudeFile, codexFile}} {
		t.Run(order[0], func(t *testing.T) {
			w := newWorld(t)
			claude, codex := "# My rules\n", "# Codex rules\n"
			a := w.machine("linuxbox", map[string]string{claudeRules: claude, codexRules: codex})
			a.keep(a.changeID(order[0]))
			a.sync()
			second := a.changeID(order[1])
			if left := a.changes(); len(left) != 1 || left[second].Item == "" {
				t.Fatalf("only %s should wait, under the same name: %+v", order[1], left)
			}
			a.keep(second)
			for range 3 {
				a.sync()
				a.noChanges()
			}
			testutil.Require(t, a.read(claudeRules) == claude && a.read(codexRules) == codex, "a kept file changed")
		})
	}
}

// Both tools had the same text, and one keep kept it on both. An edit to one copy stays
// kept, and neither copy comes back.
func TestAnEditToOneCopyOfASharedKeepStaysKept(t *testing.T) {
	a := newWorld(t).machine("linuxbox", map[string]string{claudeRules: "# Rules\n", codexRules: "# Rules\n"})
	a.keep(a.changeID(defaultRules))
	a.sync()
	a.write(codexRules, "# Rules\nCodex only.\n")
	for range 2 {
		a.sync()
		a.noChanges()
	}
}
