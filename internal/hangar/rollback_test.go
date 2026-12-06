package hangar

import "testing"

// The commit that started the library has nothing before it to go back to, so the owner
// learns that before they are asked to confirm, and the dashboard offers no button.
func TestTheFirstCommitIsRefusedBeforeTheOwnerIsAsked(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	history := a.Overview().History
	first := history[len(history)-1]
	if !first.First || history[0].First {
		t.Fatalf("history should mark only the first commit: %+v", history)
	}
	if a.CanRollBack(first.Commit) == nil {
		t.Fatal("the first commit looked like it could be rolled back")
	}
	if err := a.CanRollBack(history[0].Commit); err != nil {
		t.Fatalf("a later commit was refused: %v", err)
	}
}
