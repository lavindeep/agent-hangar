package hangar

import (
	"path/filepath"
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
