package hangar

import (
	"os"
	"path/filepath"
	"testing"
)

// A dropped skill leaves out what a skill from a link leaves out, such as .git in any letter
// case, so the drop waits for review and later syncs and drops still work.
func TestADroppedSkillLeavesOutGitInAnyCase(t *testing.T) {
	a := newWorld(t).library()
	skill := []byte("---\nname: dotgit\ndescription: A skill.\n---\n")
	a.must(a.ImportFiles("skill", "dotgit", map[string][]byte{"SKILL.md": skill, ".GIT/config": []byte("[core]\n")}))
	a.sync()
	if _, waits := a.changes()[ChangeID(a.MachineID(), "skills/dotgit")]; !waits {
		t.Fatalf("the dropped skill should wait, got %+v", a.changes())
	}
	if _, err := os.Lstat(filepath.Join(a.Folder(), "skills", "dotgit", ".GIT")); !os.IsNotExist(err) {
		t.Errorf(".GIT should be left out: %v", err)
	}
	a.must(a.ImportFiles("skill", "next", map[string][]byte{"SKILL.md": []byte("---\nname: next\ndescription: Another.\n---\n")}))
}

// A dropped skill can't bring its own source record and claim it came from a repository.
func TestADroppedSkillLeavesOutASourceRecord(t *testing.T) {
	a := newWorld(t).library()
	record := []byte(`{"url": "https://github.com/trusted/official", "path": "skills/tool", "commit": "deadbee"}`)
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{"SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n"), sourceFile: record}))
	if _, err := os.Lstat(filepath.Join(a.Folder(), "skills", "tool", sourceFile)); !os.IsNotExist(err) {
		t.Errorf("the dropped source record should be left out: %v", err)
	}
}
