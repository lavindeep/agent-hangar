package hangar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// A foreign lock lets Git stop the real move at a chosen point. Hangar
// must leave that lock alone, just as it would a git add in progress.
func stopAt(t *testing.T, m *machine, which string) move {
	t.Helper()
	lock := filepath.Join(m.Folder(), ".git", which+".lock")
	write(t, lock, "another git process")
	if _, err := m.Sync(); err == nil {
		t.Fatal("move should stop at " + which)
	}
	testutil.File(t, lock, "another git process")
	m.must(os.Remove(lock))
	var pending move
	m.must(readJSON(m.movePath(), &pending))
	return pending
}

func stopMove(t *testing.T, m *machine) {
	t.Helper()
	pending := stopAt(t, m, "index")
	m.must(m.moveIndex(pending))
}

// acceptEdit has alpha edit the review skill and accept it.
func acceptEdit(a *machine, content string) {
	write(a.t, a.path(claudeEntry), content)
	a.sync()
	id := ChangeID(a.MachineID(), reviewDir)
	a.must(a.Accept([]string{id}, map[string]string{id: a.changes()[id].Version}))
}

func TestAMoveStoppedBeforeItWroteAFileStartsOver(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Then run the tests.\n")
	stopMove(t, b)
	b.sync()
	testutil.Equal(t, b.read(claudeEntry), skill+"Then run the tests.\n")
	b.noChanges()
}

func TestInterruptedNewSkill(t *testing.T) {
	for _, step := range []string{"resume", "local skill before rename", "removed after rename", "edited after rename"} {
		t.Run(step, func(t *testing.T) {
			a, b := newWorld(t).pair()
			a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Ship it.\n---\n")
			a.write(".claude/skills/deploy/notes.md", "Tag first.\n")
			a.sync()
			id := a.changeID("skills/deploy")
			a.acceptListed(id)
			const item = "skills/deploy"
			const path = item + "/SKILL.md"
			if step == "local skill before rename" {
				stopMove(t, b)
				b.must(os.Link(filepath.Join(b.stagePath(), "owner"), filepath.Join(b.stagePath(), "done-0")))
				b.edit(path, skill)
				b.sync()
				testutil.Missing(t, b.libraryPath(item+"/notes.md"))
				return
			}
			stopAt(t, b, "refs/heads/main")
			switch step {
			case "removed after rename":
				b.must(os.RemoveAll(b.libraryPath(item)))
				b.sync()
				testutil.Missing(t, b.libraryPath(item))
				return
			case "edited after rename":
				tmp := b.libraryPath(item + "/save.tmp")
				write(t, tmp, skill+"Atomic save.\n")
				b.must(os.Rename(tmp, b.libraryPath(path)))
				b.sync()
				if data, err := os.ReadFile(b.libraryPath(path)); err != nil || string(data) != skill+"Atomic save.\n" {
					t.Fatalf("lost editor save: %q (%v)", data, err)
				}
				testutil.File(t, b.libraryPath(item+"/notes.md"), "Tag first.\n")
				return
			}
			b.sync()
			testutil.Equal(t, b.read(".claude/skills/deploy/notes.md"), "Tag first.\n")
			b.noChanges()
		})
	}
}

func TestAMoveStoppedBeforeMainMovedCatchesUpWithALaterChange(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Then run the tests.\n")
	stopAt(t, b, "refs/heads/main")
	acceptEdit(a, skill+"Then run every test.\n")
	b.sync()
	testutil.Equal(t, b.read(claudeEntry), skill+"Then run every test.\n")
	b.noChanges()
}

func TestASyncLeavesWhatTheOwnerStagedInTheClone(t *testing.T) {
	a := newWorld(t).library()
	draft := a.libraryPath("instructions/draft.md")
	write(t, draft, "First draft.\n")
	a.git("add", "--", "instructions/draft.md")
	write(t, draft, "Second draft.\n")
	a.sync()
	testutil.Equal(t, a.git("show", ":instructions/draft.md"), "First draft.")
}

func TestInterruptedMovePreservesUnacceptedSkillWithMatchingFile(t *testing.T) {
	a, b := newWorld(t).pair()
	const item = "skills/deploy"
	for _, m := range []*machine{b, a} {
		m.edit(item+"/SKILL.md", "---\nname: deploy\ndescription: "+m.Name()+".\n---\n")
		m.edit(item+"/notes.md", "Shared text.\n")
		m.sync()
	}
	a.accept(a.changeID(item))
	stopMove(t, b)
	b.sync()
	testutil.File(t, b.libraryPath(item+"/notes.md"), "Shared text.\n")
}

func TestMovingTheLibraryKeepsTheIndexDraft(t *testing.T) {
	a, b := newWorld(t).pair()
	const file = defaultRules
	b.edit(file, "Staged draft.\n")
	b.git("add", file)
	b.edit(file, "Working draft.\n")
	acceptEdit(a, skill+"An unrelated edit.\n")
	b.sync()
	testutil.Equal(t, b.git("show", ":"+file), "Staged draft.")
	testutil.Require(t, b.head() == a.head(), "beta did not advance")
}
