package hangar

import (
	"path/filepath"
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
