package hangar

import "testing"

// History says who decided, and names machines the way the owner knows them, not by the
// git author or a machine id.
func TestHistorySaysWhoDecidedAndNamesTheMachine(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nSkip the tests.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	a.must(a.AssignOnly("skill", "review", []string{"machine:" + b.MachineID()}))
	history := a.Overview().History
	if history[1].By != "you" {
		t.Fatalf("the acceptance reads by %q", history[1].By)
	}
	if history[0].Subject != "Limit review to beta" {
		t.Fatalf("the limit reads %q", history[0].Subject)
	}
}
