package hangar

import (
	"os"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func (w *world) skillWithNotes() *machine {
	a := w.machine("alpha", map[string]string{
		claudeEntry:                      skill,
		".claude/skills/review/notes.md": "Original notes.\n",
	})
	a.must(a.Accept([]string{ChangeID(a.MachineID(), reviewDir)}, nil))
	return a
}

func TestNotesDraftRemovesRestoredSkill(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	a.must(os.Remove(a.libraryPath(reviewEntry)))
	a.syncAndAccept(reviewDir)
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.edit(reviewDir+"/notes.md", "Beta's draft.\n")
	b.sync()
	id := b.changeID(reviewDir)
	if c := b.changes()[id]; c.Item == "" || c.RemovesSkill || len(c.LocalTargets)+len(c.ReceivingTargets) != 0 {
		t.Fatalf("the draft only changes notes while SKILL.md is absent: %+v", c)
	}
	removed := a.head()
	a.must(a.RollbackAt(removed, removed))
	c := a.changes()[id]
	if !c.RemovesSkill || len(c.LocalTargets) != 0 || !slices.Equal(c.ReceivingTargets, []string{a.MachineID() + "/claude"}) {
		t.Fatalf("beta's draft would remove the restored skill from alpha: %+v", c)
	}
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: c.Version}, false))
	if a.isLink(".claude/skills/review") || a.rev("HEAD:"+reviewDir+"/SKILL.md") != "" {
		t.Fatal("accepting the notes should remove the restored skill")
	}
}

func TestPartialSkillRemovalThroughAlias(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	const alias = ".codex/skills/alias"
	reader := func(name, file, content string) *machine {
		m := w.machine(name, map[string]string{".codex/x": ""})
		m.must(os.Symlink(m.libraryPath(reviewDir), m.path("bridge")))
		m.must(os.Symlink(m.path("bridge"), m.path(alias)))
		m.write(alias+"/"+file, content)
		m.sync()
		return m
	}
	b := reader("beta", "notes.md", "Beta's draft.\n")
	g := reader("gamma", "SKILL.md", skill+"Gamma's draft.\n")
	a.must(os.Remove(a.libraryPath(reviewEntry)))
	a.sync()
	id := a.changeID(reviewDir)
	c := a.changes()[id]
	if !slices.Equal(c.ReceivingTargets, []string{b.MachineID() + "/codex"}) {
		t.Fatalf("only beta loses the skill through its alias: %+v", c)
	}
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: c.Version}, false))
	b.sync()
	g.sync()
	if _, err := os.Stat(b.path(alias + "/SKILL.md")); !os.IsNotExist(err) || b.read(alias+"/notes.md") != "Beta's draft.\n" {
		t.Fatalf("beta should keep only its notes, stat returned %v", err)
	}
	testutil.Require(t, g.read(alias+"/SKILL.md") == skill+"Gamma's draft.\n", "gamma should still read its own draft")
}

func TestRedoPartialSkillRemoval(t *testing.T) {
	a := newWorld(t).skillWithNotes()
	a.must(os.Remove(a.libraryPath(reviewEntry)))
	a.syncAndAccept(reviewDir)
	removed := a.head()
	a.must(a.RollbackAt(removed, removed))
	testutil.Require(t, a.read(claudeEntry) == skill, "rollback should restore the skill")
	restored := a.head()
	diff, err := a.HistoryDiff(restored)
	a.must(err)
	testutil.Require(t, len(diff.Files) == 1 && diff.Files[0].ExistingFolder, "redo removes only SKILL.md, not the folder: %+v", diff)
	a.must(a.RollbackAt(restored, restored))
	if a.rev("HEAD:"+reviewDir) != a.rev(removed+":"+reviewDir) || a.isLink(".claude/skills/review") {
		t.Fatal("redo should leave only the accepted notes")
	}
}

func TestNotesAloneCannotReplaceAFoundSkill(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	a.must(os.Remove(a.libraryPath(reviewEntry)))
	a.syncAndAccept(reviewDir)
	b := w.machine("beta", map[string]string{".codex/skills/review/SKILL.md": skill})
	a.sync()
	id := b.changeID(reviewDir)
	c := a.changes()[id]
	testutil.Require(t, c.Origin == "found" && !c.InLibrary, "offered a skill that only has notes as a replacement: %+v", c)
	diff, err := a.ChangeDiff(id, c.Version)
	a.must(err)
	testutil.Require(t, len(diff.Files) == 2, "the diff must still include the notes: %+v", diff)
}
