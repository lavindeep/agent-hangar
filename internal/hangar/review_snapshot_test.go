package hangar

import (
	"errors"
	"os"
	"slices"
	"testing"
)

func TestReviewedBatchRefusesChangedSharing(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.libraryPath("skills/review/SKILL.md"), skill+"Draft.\n")
	write(t, a.libraryPath("instructions/default.md"), "Another draft.\n")
	a.sync()
	review := a.Overview()
	versions := map[string]string{}
	var ids []string
	for _, c := range review.Changes {
		if c.Machine == a.MachineID() {
			ids = append(ids, c.ID)
			versions[c.ID] = c.Version
			if !slices.Contains(c.Reaches, b.MachineID()) {
				t.Fatalf("%s should reach beta before the rule changes", c.Item)
			}
		}
	}
	if len(ids) != 2 {
		t.Fatalf("waiting = %v", ids)
	}
	b.must(b.AssignOnly("skill", "review", []string{"machine:" + a.MachineID()}))
	after := b.head()
	var stale *StaleChangeError
	if err := a.AcceptAt(review.History[0].Commit, ids, versions, false); !errors.As(err, &stale) {
		t.Fatalf("expected a stale review with no published changes, got %v", err)
	}
	b.sync()
	if b.head() != after || b.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("the stale batch published part of the selection")
	}
}

func TestDiscardPreviewNamesToolsWithNoReplacement(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
	const file = ".codex/skills/review/SKILL.md"
	b := w.machine("beta", map[string]string{file: skill + "Local.\n"})
	a.sync()
	id := ChangeID(b.MachineID(), "skills/review")
	check := func(queued bool) {
		t.Helper()
		change := a.changes()[id]
		if (change.Request != nil) != queued || !slices.Equal(change.Unassigned, []string{b.MachineID() + "/codex"}) {
			t.Fatalf("expected Codex to be excluded before and after queuing: %+v", change)
		}
	}
	check(false)
	a.must(a.Discard([]string{id}, nil))
	check(true)
	b.sync()
	if _, err := os.Lstat(b.path(file)); !os.IsNotExist(err) || b.backupOf(file) != skill+"Local.\n" {
		t.Fatalf("excluded copy should have moved to the backup: %v", err)
	}
}

func TestReviewedCopyRequiresTheSameTools(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	const copy = skill + "Local.\n"
	b := w.machine("beta", map[string]string{".claude/skills/review/SKILL.md": copy})
	a.sync()
	id := ChangeID(b.MachineID(), item)
	head := a.head()
	version := a.changes()[id].Version
	write(t, b.path(".codex/skills/review/SKILL.md"), copy)
	b.sync()

	if err := a.AcceptAt(head, []string{id}, map[string]string{id: version}, false); err == nil {
		t.Fatal("accepted a copy after a new tool started using it")
	}
	if err := a.KeepLocal([]string{id}, map[string]string{id: version}); err == nil {
		t.Fatal("kept the copy in a tool the owner never reviewed")
	}
	if a.head() != head || a.read(".claude/skills/review/SKILL.md") != skill {
		t.Fatal("the stale review changed the library")
	}
}

func TestQueuedKeepNeedsTheSameToolsAndBlocksAccept(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const file = "skills/review/SKILL.md"
	b := w.machine("beta", map[string]string{".claude/" + file: skill + "Draft.\n"})
	a.sync()
	id := ChangeID(b.MachineID(), "skills/review")
	a.must(a.KeepLocal([]string{id}, map[string]string{id: a.changes()[id].Version}))
	queued := a.changes()[id]
	if queued.Request == nil || a.AcceptAt(a.head(), []string{id}, map[string]string{id: queued.Version}, false) == nil {
		t.Fatal("a pending Keep should prevent accepting the same offer")
	}
	write(t, b.path(".codex/"+file), skill+"Draft.\n")
	b.sync()
	if c := b.changes()[id]; c.Request != nil || len(c.LiveOn) != 2 {
		t.Fatalf("both copies should wait for a new decision: %+v", c)
	}
}

func TestQueuedRemovalCannotTurnIntoAReplacement(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const item = "instructions/extra.md"
	write(t, b.libraryPath(item), "Draft.\n")
	b.sync()
	a.sync()
	id := ChangeID(b.MachineID(), item)
	a.must(a.Discard([]string{id}, map[string]string{id: a.changes()[id].Version}))
	write(t, a.libraryPath(item), "Published elsewhere.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	b.sync()
	data, err := os.ReadFile(b.libraryPath(item))
	b.must(err)
	if string(data) != "Draft.\n" || b.changes()[id].Request != nil {
		t.Fatal("the replacement needs a new decision")
	}
}

func TestUseLibraryCopyCannotTurnIntoRemoval(t *testing.T) {
	for _, step := range []string{"before review arrives", "while queued", "new link"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			const item = "skills/review"
			const dir = ".codex/skills/review"
			const draft = skill + "Local.\n"
			b := w.machine("beta", map[string]string{dir + "/SKILL.md": draft})
			a.sync()
			id := ChangeID(b.MachineID(), item)
			versions := map[string]string{id: a.changes()[id].Version}
			if step == "before review arrives" {
				a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
				if err := a.Discard([]string{id}, versions); err == nil {
					t.Fatal("the outdated replacement was sent")
				}
			} else {
				a.must(a.Discard([]string{id}, versions))
				if step == "new link" {
					b.must(os.Symlink("SKILL.md", b.path(dir+"/alias")))
				} else {
					a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
				}
			}
			b.sync()
			if b.isLink(dir) || b.read(dir+"/SKILL.md") != draft || len(b.readRequests(b.MachineID())) != 0 {
				t.Fatal("a changed copy or assignment needs a new decision")
			}
			if c := b.changes()[id]; c.Item == "" || c.Request != nil {
				t.Fatal("the local draft should wait for review again")
			}
		})
	}
}

func TestProposalReviewedFromARecipientAfterItsLocalCopyAppears(t *testing.T) {
	w := newWorld(t)
	const file = ".claude/skills/review/SKILL.md"
	a := w.machine("alpha", map[string]string{file: skill})
	b := w.machine("beta", map[string]string{".claude/x": ""})
	b.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	change := b.changes()[id]
	if !slices.Contains(change.Reaches, b.MachineID()) {
		t.Fatalf("expected the original preview to include beta: %+v", change)
	}
	before := b.head()
	write(t, b.path(file), skill+"My own work.\n")
	var stale *StaleChangeError
	err := b.AcceptAt(before, []string{id}, map[string]string{id: change.Version}, false)
	if !errors.As(err, &stale) {
		t.Errorf("expected stale, got %v, library moved %v, tool linked %v", err, b.head() != before, b.isLink(".claude/skills/review"))
	}
	if b.read(file) != skill+"My own work.\n" || b.head() != before {
		t.Fatal("changed the library or local file despite a changed recipient list")
	}
}
