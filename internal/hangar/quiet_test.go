package hangar

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Auto mode waits the quiet period from when the machine first saw an edit, so an edit
// restored with an old modification time still waits.
func TestAutoModeWaitsForAnEditRestoredWithAnOldTime(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	path := a.path(".claude/skills/review/SKILL.md")
	write(t, path, skill+"Restored from a backup.\n")
	old := a.env.Now().Add(-time.Hour)
	a.must(os.Chtimes(path, old, old))
	a.sync()
	if _, waiting := a.changes()[ChangeID(a.MachineID(), "skills/review")]; !waiting {
		t.Fatal("auto mode accepted the edit the first time it saw it")
	}

	later := a.env.Now().Add(a.env.Quiet + time.Second)
	a.env.Now = func() time.Time { return later }
	a.sync()
	if len(a.changes()) != 0 || !strings.Contains(a.read(".claude/skills/review/SKILL.md"), "Restored from a backup.") {
		t.Fatalf("auto mode should accept the edit once it sat for the quiet period: %+v", a.changes())
	}
}
