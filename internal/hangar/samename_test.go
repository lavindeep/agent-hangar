package hangar

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAcceptingASkillThatAnotherMachineAddedFirstReplacesItWhole(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":    []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/one-only.py": []byte("print('alpha')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n"),
	}))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	b.sync()

	b.must(b.Accept([]string{ChangeID(b.MachineID(), "skills/pdf")}, nil))
	if b.rev("origin/main:skills/pdf/one-only.py") != "" {
		t.Fatal("the library mixes alpha's skill into beta's")
	}
}

func TestASkillAddedHereStaysWholeAcrossLaterSyncs(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From alpha.\n---\n")}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n")}))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	b.sync()
	write(t, filepath.Join(a.Folder(), "skills", "pdf", "extra.py"), "print('alpha')\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	b.sync()

	b.must(b.Accept([]string{ChangeID(b.MachineID(), "skills/pdf")}, nil))
	if b.rev("origin/main:skills/pdf/extra.py") != "" {
		t.Fatal("a later file of alpha's mixed into beta's skill")
	}
}

func TestAMachineFollowsTheLibraryOnceItsAdditionWasTaken(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":    []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/one-only.py": []byte("print('alpha')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/pdf")}, nil))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	b.sync()

	if _, waiting := b.changes()[ChangeID(b.MachineID(), "skills/pdf")]; waiting {
		t.Fatal("beta still offers a skill the library already took from it")
	}
}

func TestTwoMachinesCannotAddTheSameSkillInDifferentCase(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "twin", map[string][]byte{"SKILL.md": []byte(twinA)}))
	b.must(b.ImportFiles("skill", "Twin", map[string][]byte{"SKILL.md": []byte(twinB)}))
	a.sync()
	first := ChangeID(a.MachineID(), "skills/twin")
	second := ChangeID(b.MachineID(), "skills/Twin")
	before := a.head()
	if err := a.Accept([]string{first, second}, nil); err == nil || run(t, w.remote, "git", "rev-parse", "main") != before {
		t.Fatalf("the selection should be refused whole: %v", err)
	}
	a.must(a.Accept([]string{first}, nil))
	if err := a.Accept([]string{second}, nil); err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Fatalf("the second name should still be refused on its own: %v", err)
	}
}
