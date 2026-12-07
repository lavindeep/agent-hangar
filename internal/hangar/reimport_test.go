package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A discard or a rollback of an item the library doesn't keep takes its whole folder, with
// what git leaves such as a .venv, so the item can be imported again. The folder is in
// backup.zip first.
func TestAnUndoneSkillCanBeImportedAgain(t *testing.T) {
	skill := map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}
	clutter := []string{".venv/pyvenv.cfg", "__pycache__/x.cpython-312.pyc"}
	undo := map[string]func(a *machine){
		"discard": func(a *machine) {
			a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
		},
		"rollback": func(a *machine) {
			a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
			a.must(a.Rollback(a.Overview().History[0].Commit))
		},
	}
	for name, undo := range undo {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t).library()
			a.must(a.ImportFiles("skill", "tool", skill))
			a.sync()
			for _, file := range clutter {
				write(t, filepath.Join(a.Folder(), "skills", "tool", filepath.FromSlash(file)), "cache\n")
			}
			undo(a)
			a.sync()
			saved := a.backedUp()
			for _, file := range clutter {
				found := false
				for entry := range saved {
					found = found || strings.HasSuffix(entry, "tool/"+file)
				}
				if !found {
					t.Errorf("%s should be in backup.zip before it goes", file)
				}
			}
			a.must(a.ImportFiles("skill", "tool", skill))
			a.sync()
			if _, waits := a.changes()[ChangeID(a.MachineID(), "skills/tool")]; !waits {
				t.Errorf("the skill imported again should wait, got %+v", a.changes())
			}
		})
	}
}

// A machine where no tool links the item saves the folder itself before it goes.
func TestARollbackSavesAnUnlinkedFolderFirst(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	b := w.machine("beta", map[string]string{})
	write(t, filepath.Join(b.Folder(), "skills", "tool", ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	if _, err := os.Stat(filepath.Join(b.Folder(), "skills", "tool")); !os.IsNotExist(err) {
		t.Errorf("beta's folder for the rolled back skill should go: %v", err)
	}
	if !b.backedUp()["removed/skills/tool/.venv/pyvenv.cfg"] {
		t.Errorf("beta's .venv should be in backup.zip first, which holds %v", b.backedUp())
	}
}

// A sync that stops after the item's tracked files went still takes the rest of its folder
// on the next try.
func TestARollbackThatStoppedFinishesNextSync(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only folder still allows deletes on Windows")
	}
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	b := w.machine("beta", map[string]string{})
	venv := filepath.Join(b.Folder(), "skills", "tool", ".venv")
	write(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(a.Rollback(a.Overview().History[0].Commit))
	if err := os.Chmod(venv, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(venv, 0o700) })
	if report := b.sync(); len(report.Problems) == 0 {
		t.Fatal("the sync should stop while .venv can't be emptied")
	}
	if err := os.Chmod(venv, 0o700); err != nil {
		t.Fatal(err)
	}
	b.sync()
	if _, err := os.Stat(filepath.Join(b.Folder(), "skills", "tool")); !os.IsNotExist(err) {
		t.Errorf("the folder should go on the next sync: %v", err)
	}
}

// The machine that offered a skill finds it again after a stopped sync, though neither
// end of its move has the skill.
func TestAnOfferedSkillThatStoppedFinishesNextSync(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only folder still allows deletes on Windows")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{})
	b.must(b.ImportFiles("skill", "tool", map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}))
	b.sync()
	venv := filepath.Join(b.Folder(), "skills", "tool", ".venv")
	write(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/tool")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.must(os.Chmod(venv, 0o500))
	t.Cleanup(func() { os.Chmod(venv, 0o700) })
	if report := b.sync(); len(report.Problems) == 0 {
		t.Fatal("the sync should stop while .venv can't be emptied")
	}
	b.must(os.Chmod(venv, 0o700))
	b.sync()
	if _, err := os.Stat(filepath.Join(b.Folder(), "skills", "tool")); !os.IsNotExist(err) {
		t.Errorf("the folder should go on the next sync: %v", err)
	}
}

// Only a skill's folder goes whole. A folder of drafts where an agent file was stays.
func TestARollbackLeavesAFolderWhereAnAgentWas(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("agent", "helper.md", map[string][]byte{"helper.md": []byte("---\nname: helper\ndescription: Helps.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "agents/helper.md")}, nil))
	b := w.machine("beta", map[string]string{})
	agent := filepath.Join(b.Folder(), "agents", "helper.md")
	b.must(os.Remove(agent))
	write(t, filepath.Join(agent, "draft.md"), "draft\n")
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	if _, err := os.Stat(filepath.Join(agent, "draft.md")); err != nil {
		t.Errorf("the draft should stay: %v", err)
	}
}

// A skill another machine added and rolled back while this one was off leaves this
// machine's own folder of the same name alone.
func TestARollbackElsewhereLeavesAFolderOfTheSameName(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{})
	venv := filepath.Join(b.Folder(), "skills", "tool", ".venv", "pyvenv.cfg")
	write(t, venv, "home = /usr/bin\n")
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	if _, err := os.Stat(venv); err != nil {
		t.Errorf("beta's own .venv should stay: %v", err)
	}
}

// Rolling back the only skill leaves no skills folder, and the sync still succeeds.
func TestRollingBackTheOnlySkillSucceeds(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{})
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/tool")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))
	if report := a.sync(); len(report.Problems) > 0 {
		t.Errorf("the rollback should apply cleanly, got %v", report.Problems)
	}
}

// A discard that couldn't remove a .venv leaves the skill waiting, so it can be discarded
// again, and then imported again.
func TestADiscardThatStoppedCanBeTriedAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only folder still allows deletes on Windows")
	}
	a := newWorld(t).library()
	skill := map[string][]byte{"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n")}
	a.must(a.ImportFiles("skill", "tool", skill))
	a.sync()
	venv := filepath.Join(a.Folder(), "skills", "tool", ".venv")
	write(t, filepath.Join(venv, "pyvenv.cfg"), "home = /usr/bin\n")
	a.must(os.Chmod(venv, 0o500))
	t.Cleanup(func() { os.Chmod(venv, 0o700) })
	id := ChangeID(a.MachineID(), "skills/tool")
	if err := a.Discard([]string{id}, nil); err == nil {
		t.Fatal("the discard should stop while .venv can't be emptied")
	}
	a.must(os.Chmod(venv, 0o700))
	a.sync()
	a.must(a.Discard([]string{id}, nil))
	a.sync()
	a.must(a.ImportFiles("skill", "tool", skill))
}

// A folder in skills/ that never held a SKILL.md isn't a skill, so only its tracked files go.
func TestADroppedFolderThatWasntASkillKeepsTheRest(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, filepath.Join(a.Folder(), "skills", "notes", "README.md"), "notes\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/notes")}, nil))
	b := w.machine("beta", map[string]string{})
	venv := filepath.Join(b.Folder(), "skills", "notes", ".venv", "pyvenv.cfg")
	write(t, venv, "home = /usr/bin\n")
	a.must(a.Rollback(a.Overview().History[0].Commit))
	b.sync()
	if _, err := os.Stat(venv); err != nil {
		t.Errorf("beta's .venv in a folder that was never a skill should stay: %v", err)
	}
}
