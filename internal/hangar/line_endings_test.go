package hangar

import (
	"strings"
	"testing"
)

func TestJoiningLinksMatchingTextAndSavesTheOriginalLineEndings(t *testing.T) {
	w := newWorld(t)
	w.library()
	windowsSkill := strings.ReplaceAll(skill, "\n", "\r\n")
	b := w.machine("beta", map[string]string{
		".claude/CLAUDE.md":             "Be brief.\r\n",
		".codex/skills/review/SKILL.md": windowsSkill,
		".gemini/GEMINI.md":             "A real edit.\r\n",
	})
	if !b.isLink(".claude/CLAUDE.md") || !b.isLink(".codex/skills/review") ||
		b.read(".claude/CLAUDE.md") != "Be brief.\n" || b.read(".codex/skills/review/SKILL.md") != skill {
		t.Fatal("the matching instructions and skill should be links to the library's copies")
	}
	if b.backupOf(".claude/CLAUDE.md") != "Be brief.\r\n" || b.backupOf(".codex/skills/review/SKILL.md") != windowsSkill {
		t.Fatal("the backup should keep the original bytes")
	}
	changes := b.changes()
	if len(changes) != 1 || changes[ChangeID(b.MachineID(), "instructions/default.md")].Origin != "found" ||
		b.isLink(".gemini/GEMINI.md") || b.read(".gemini/GEMINI.md") != "A real edit.\r\n" {
		t.Fatalf("only the different instructions should wait: %+v", changes)
	}
}

func TestQueuedKeepWinsWhenTheLibraryGetsTheSameText(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/review/SKILL.md": skill})
	crlf := strings.ReplaceAll(skill, "\n", "\r\n")
	b := w.machine("beta", map[string]string{".claude/skills/review/SKILL.md": crlf})
	a.sync()
	a.must(a.KeepLocal([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
	b.sync()
	b.sync()
	if b.isLink(".claude/skills/review") || b.read(".claude/skills/review/SKILL.md") != crlf || len(b.changes()) != 0 {
		t.Fatal("the queued Keep should leave beta's original copy in place")
	}
}
