package hangar

import (
	"os"
	"slices"
	"testing"
)

func (w *world) skillWithNotes() *machine {
	a := w.machine("alpha", map[string]string{
		".claude/skills/review/SKILL.md": skill,
		".claude/skills/review/notes.md": "Original notes.\n",
	})
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	return a
}

func TestNotesDraftRemovesRestoredSkill(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	const item = "skills/review"
	a.must(os.Remove(a.libraryPath(item + "/SKILL.md")))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	b := w.machine("beta", map[string]string{".codex/x": ""})
	write(t, b.libraryPath(item+"/notes.md"), "Beta's draft.\n")
	b.sync()
	id := ChangeID(b.MachineID(), item)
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
	if a.isLink(".claude/skills/review") || a.rev("HEAD:"+item+"/SKILL.md") != "" {
		t.Fatal("accepting the notes should remove the restored skill")
	}
}

func TestPartialSkillRemovalThroughAlias(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	const item = "skills/review"
	const alias = ".codex/skills/alias"
	reader := func(name, file, content string) *machine {
		m := w.machine(name, map[string]string{".codex/x": ""})
		m.must(os.Symlink(m.libraryPath(item), m.path("bridge")))
		m.must(os.Symlink(m.path("bridge"), m.path(alias)))
		write(t, m.path(alias+"/"+file), content)
		m.sync()
		return m
	}
	b := reader("beta", "notes.md", "Beta's draft.\n")
	g := reader("gamma", "SKILL.md", skill+"Gamma's draft.\n")
	a.must(os.Remove(a.libraryPath(item + "/SKILL.md")))
	a.sync()
	id := ChangeID(a.MachineID(), item)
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
	if g.read(alias+"/SKILL.md") != skill+"Gamma's draft.\n" {
		t.Fatal("gamma should still read its own draft")
	}
}

func TestRedoPartialSkillRemoval(t *testing.T) {
	a := newWorld(t).skillWithNotes()
	const item = "skills/review"
	a.must(os.Remove(a.libraryPath(item + "/SKILL.md")))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	removed := a.head()
	a.must(a.RollbackAt(removed, removed))
	if a.read(".claude/skills/review/SKILL.md") != skill {
		t.Fatal("rollback should restore the skill")
	}
	restored := a.head()
	diff, err := a.HistoryDiff(restored)
	a.must(err)
	if len(diff.Files) != 1 || !diff.Files[0].ExistingFolder {
		t.Fatalf("redo removes only SKILL.md, not the folder: %+v", diff)
	}
	a.must(a.RollbackAt(restored, restored))
	if a.rev("HEAD:"+item) != a.rev(removed+":"+item) || a.isLink(".claude/skills/review") {
		t.Fatal("redo should leave only the accepted notes")
	}
}

func TestNotesAloneCannotReplaceAFoundSkill(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	const item = "skills/review"
	a.must(os.Remove(a.libraryPath(item + "/SKILL.md")))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	b := w.machine("beta", map[string]string{".codex/skills/review/SKILL.md": skill})
	a.sync()
	id := ChangeID(b.MachineID(), item)
	c := a.changes()[id]
	if c.Origin != "found" || c.InLibrary {
		t.Fatalf("offered a skill that only has notes as a replacement: %+v", c)
	}
	diff, err := a.ChangeDiff(id, c.Version)
	a.must(err)
	if len(diff.Files) != 2 {
		t.Fatalf("the diff must still include the notes: %+v", diff)
	}
}
