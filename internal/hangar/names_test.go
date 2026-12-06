package hangar

import (
	"strings"
	"testing"
)

func TestAnImportRefusesNamesWindowsOrMacOSCantHold(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	skillFile := []byte("---\nname: x\ndescription: X.\n---\n")
	for name, want := range map[string]string{
		"notes.": "ends with a dot",
		"aux":    "reserved",
		"Con":    "reserved",
		"COM1":   "reserved",
		"REVIEW": "letter case", // the library has skills/review
	} {
		err := a.ImportFiles("skill", name, map[string][]byte{"SKILL.md": skillFile})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("importing %q: got %v, want an error that says %q", name, err, want)
		}
	}

	// A skill that waits on this machine is only on disk, not yet in the library.
	a.must(a.ImportFiles("skill", "notes", map[string][]byte{"SKILL.md": skillFile}))
	if err := a.ImportFiles("skill", "Notes", map[string][]byte{"SKILL.md": skillFile}); err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Errorf("importing Notes beside a waiting notes: got %v", err)
	}
}
