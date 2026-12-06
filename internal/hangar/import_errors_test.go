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

	for link, want := range map[string]string{
		filepath.Join(t.TempDir(), "missing"): "git on this machine can clone it",
		nested:                                "holds 2 skills: skills/docx, skills/pdf",
		one:                                   "is in template. Paste a link to that folder",
		spaced:                                `"Root Skill"`,
	} {
		if _, err := a.ImportLink(link); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("importing %s: got %v, want it to say %q", link, err, want)
		}
	}
}
