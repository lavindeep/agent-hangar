package hangar

import (
	"os"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestARolledBackDeletionBringsTheSkillBack(t *testing.T) {
	for _, mode := range []string{"review", "auto"} {
		t.Run(mode, func(t *testing.T) {
			w := newWorld(t)
			a, b := w.pair()
			b.must(os.RemoveAll(b.libraryPath(reviewDir)))
			b.sync()

			// Alpha accepts the deletion and rolls it back before beta syncs again.
			a.sync()
			a.accept(b.changeID(reviewDir))
			a.must(a.Rollback(a.Overview().History[0].Commit))
			if mode == "auto" {
				a.must(a.SetMode("auto"))
			}
			for range 2 {
				b.elapse(b.env.Quiet)
				b.sync()
			}
			testutil.File(t, b.libraryPath(reviewEntry), skill)
			b.noChanges()
			testutil.Equal(t, w.git("show", "main:"+reviewEntry)+"\n", skill)
		})
	}
}

// The owner deletes a skill while an update to it is stopped. The rest of the update must not
// bring back a part of it.
func TestASkillDeletedDuringAStoppedUpdateStaysDeleted(t *testing.T) {
	a, b := newWorld(t).pair()
	a.edit(reviewDir+"/extra.md", "New notes.\n")
	acceptEdit(a, skill+"Updated.\n")
	stopAt(t, b, "index")
	b.must(os.RemoveAll(b.libraryPath(reviewDir)))
	b.sync()
	if _, err := os.Stat(b.libraryPath(reviewDir)); !os.IsNotExist(err) {
		t.Fatalf("the update brought part of the deleted skill back: %v", err)
	}
	b.expectPending(b.changeID(reviewDir), true)
}
