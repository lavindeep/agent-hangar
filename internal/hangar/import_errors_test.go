package hangar

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAnImportErrorSaysWhatToDoNext(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	nested := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/docx/SKILL.md": "---\nname: docx\ndescription: Read Word files.\n---\n",
	})
	one := w.sourceRepo(map[string]string{"template/SKILL.md": "---\nname: template\ndescription: A start.\n---\n"})
	spaced := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: Root Skill\ndescription: At the top.\n---\n"})
	reserved := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: aux\ndescription: At the top.\n---\n"})

	for link, want := range map[string]string{
		filepath.Join(t.TempDir(), "missing"): "git on this machine can clone it",
		nested:                                "holds 2 skills: skills/docx, skills/pdf",
		one:                                   "is in template. Paste a link to that folder",
		spaced:                                `names it "Root Skill". A name starts with an ASCII letter or digit, then may also hold dots, dashes and underscores. In a copy of the repository, put such a name on the name: line of its SKILL.md`,
		reserved:                              `"aux" is reserved on Windows. Pick another name. In a copy of the repository, put that name on the name: line of its SKILL.md`,
	} {
		if _, err := a.ImportLink(link); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("importing %s: got %v, want it to say %q", link, err, want)
		}
	}
}
