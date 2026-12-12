package hangar

import (
	"os"
	"slices"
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

func TestMatchingTextOnTwoNewMachinesHasOneDeliveryPlan(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/review/SKILL.md": skill})
	crlf := strings.ReplaceAll(skill, "\n", "\r\n")
	b := w.machine("beta", map[string]string{".claude/skills/review/SKILL.md": crlf})
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	changes := a.changes()
	first, second := changes[id], changes[ChangeID(b.MachineID(), "skills/review")]
	if first.Version == second.Version || first.Comparison == "" || first.Comparison != second.Comparison {
		t.Fatal("an action must still name the exact bytes")
	}
	if len(first.Reaches) != 1 || first.Reaches[0] != b.MachineID() || len(second.Reaches) != 1 || second.Reaches[0] != a.MachineID() {
		t.Fatalf("either copy should reach the other machine: %v, %v", first.Reaches, second.Reaches)
	}
	a.must(a.Accept([]string{id}, map[string]string{id: first.Version}))
	if _, stillWaiting := a.changes()[second.ID]; stillWaiting {
		t.Error("the matching copy should not come back as a conflict while beta is catching up")
	}
	b.sync()
	if !b.isLink(".claude/skills/review") || b.backupOf(".claude/skills/review/SKILL.md") != crlf || len(b.changes()) != 0 {
		t.Fatal("beta should save the original bytes, link the shared skill and have nothing to review")
	}
}

func TestLegacyCopyUsesTheDigestOfItsExactMatch(t *testing.T) {
	w := newWorld(t)
	// Git and WalkDir visit notes.md and notes/a.md in opposite orders.
	const dir = ".claude/skills/review/"
	files := func(content string) map[string]string {
		return map[string]string{dir + "SKILL.md": content, dir + "notes.md": "One", dir + "notes/a.md": "Two"}
	}
	a := w.machine("alpha", files(skill))
	b := w.machine("beta", files(skill))
	g := w.machine("gamma", files(strings.ReplaceAll(skill, "\n", "\r\n")))
	a.sync()
	var old machineState
	a.must(readJSON(a.statePath(), &old))
	old.Pending[0].Comparison = ""
	a.must(writeJSON(a.statePath(), old))

	changes := a.changes()
	legacy := changes[ChangeID(a.MachineID(), "skills/review")]
	lf := changes[ChangeID(b.MachineID(), "skills/review")]
	crlf := changes[ChangeID(g.MachineID(), "skills/review")]
	content := func(version string) string { value, _, _ := strings.Cut(version, ":"); return value }
	if content(legacy.Version) != content(lf.Version) || content(legacy.Version) == content(crlf.Version) || legacy.Comparison == "" || legacy.Comparison != crlf.Comparison {
		t.Fatalf("the three copies should share a comparison but keep their versions: %+v", changes)
	}
	if !legacy.Unverified || !slices.Contains(legacy.Reaches, g.MachineID()) || slices.Contains(crlf.Reaches, a.MachineID()) {
		t.Fatalf("the older machine can supply the files but can't confirm its folder can link: %v, %v", legacy.Reaches, crlf.Reaches)
	}
}

func TestSkillWithAnExtraLinkStillWaitsWhenItsFilesMatch(t *testing.T) {
	for _, ending := range []string{"LF", "CRLF"} {
		t.Run(ending, func(t *testing.T) {
			w := newWorld(t)
			const dir = ".claude/skills/review"
			a := w.machine("alpha", map[string]string{dir + "/SKILL.md": skill})
			content := skill
			if ending == "CRLF" {
				content = strings.ReplaceAll(skill, "\n", "\r\n")
			}
			b := w.machine("beta", map[string]string{dir + "/SKILL.md": content})
			b.must(os.Symlink("SKILL.md", b.path(dir+"/alias")))
			b.sync()
			a.sync()
			id := ChangeID(a.MachineID(), "skills/review")
			other := ChangeID(b.MachineID(), "skills/review")
			changes := a.changes()
			if len(changes[id].Reaches) != 0 || changes[other].Comparison != "" || !changes[other].Incomplete {
				t.Fatalf("the snapshot omits beta's link, so beta cannot receive alpha's copy: %+v", changes)
			}
			a.must(a.Accept([]string{id}, nil))
			if _, waiting := a.changes()[other]; !waiting {
				t.Fatal("beta's copy disappeared before it synced")
			}
			b.sync()
			a.sync()
			if !a.changes()[other].Incomplete || b.isLink(dir) || !b.isLink(dir+"/alias") {
				t.Fatal("beta's own folder with its extra link should still wait after sync")
			}
			_, _, err := a.Offered(other)
			a.must(err)
		})
	}
}

func TestOlderOfferComparedWithAnUploadedTextCopy(t *testing.T) {
	w := newWorld(t)
	const item = "skills/review"
	const file = ".claude/skills/review/SKILL.md"
	a := w.machine("alpha", map[string]string{".claude/x": ""})
	b := w.machine("beta", map[string]string{file: skill})
	g := w.machine("gamma", map[string]string{file: strings.ReplaceAll(skill, "\n", "\r\n")})
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Pending[0].Comparison = ""
	l, err := b.loadLocal()
	b.must(err)
	b.must(b.report(survey{State: old, Snapshot: old.Snapshot}, &l))
	a.sync()
	c := a.changes()[ChangeID(b.MachineID(), item)]
	if !c.Unverified || !slices.Contains(c.Reaches, g.MachineID()) {
		t.Fatalf("the uploaded text should match gamma's copy: %+v", c)
	}
	a.must(a.AcceptAt(a.head(), []string{c.ID}, map[string]string{c.ID: c.Version}, false))
	if _, waiting := a.changes()[ChangeID(g.MachineID(), item)]; waiting {
		t.Fatal("the matching text returned as a conflict")
	}
}
