package hangar

import (
	"os"
	"path/filepath"
	"testing"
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
	if data, err := os.ReadFile(lock); err != nil || string(data) != "another git process" {
		t.Fatal("touched someone else's Git lock")
	}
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
	write(a.t, a.path(".claude/skills/review/SKILL.md"), content)
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	a.must(a.Accept([]string{id}, map[string]string{id: a.changes()[id].Version}))
}

func TestAMoveStoppedBeforeItWroteAFileStartsOver(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Then run the tests.\n")
	stopMove(t, b)
	b.sync()
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill+"Then run the tests.\n" {
		t.Fatalf("beta should read the accepted skill, got %q", got)
	}
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("beta's old copy must not wait as an edit, got %+v", changes)
	}
}

func TestInterruptedNewSkill(t *testing.T) {
	for _, step := range []string{"resume", "local skill before rename", "removed after rename", "edited after rename"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			write(t, a.path(".claude/skills/deploy/SKILL.md"), "---\nname: deploy\ndescription: Ship it.\n---\n")
			write(t, a.path(".claude/skills/deploy/notes.md"), "Tag first.\n")
			a.sync()
			id := ChangeID(a.MachineID(), "skills/deploy")
			a.must(a.Accept([]string{id}, map[string]string{id: a.changes()[id].Version}))
			const item = "skills/deploy"
			const path = item + "/SKILL.md"
			if step == "local skill before rename" {
				stopMove(t, b)
				b.must(os.Link(filepath.Join(b.stagePath(), "owner"), filepath.Join(b.stagePath(), "done-0")))
				write(t, b.libraryPath(path), skill)
				b.sync()
				if _, err := os.Lstat(b.libraryPath(item + "/notes.md")); !os.IsNotExist(err) {
					t.Fatalf("the incoming notes were mixed into a local skill: %v", err)
				}
				return
			}
			stopAt(t, b, "refs/heads/main")
			switch step {
			case "removed after rename":
				b.must(os.RemoveAll(b.libraryPath(item)))
				b.sync()
				if _, err := os.Lstat(b.libraryPath(item)); !os.IsNotExist(err) {
					t.Fatalf("retry recreated a skill deleted during checkout: %v", err)
				}
				return
			case "edited after rename":
				tmp := b.libraryPath(item + "/save.tmp")
				write(t, tmp, skill+"Atomic save.\n")
				b.must(os.Rename(tmp, b.libraryPath(path)))
				b.sync()
				if data, err := os.ReadFile(b.libraryPath(path)); err != nil || string(data) != skill+"Atomic save.\n" {
					t.Fatalf("lost editor save: %q (%v)", data, err)
				}
				if data, err := os.ReadFile(b.libraryPath(item + "/notes.md")); err != nil || string(data) != "Tag first.\n" {
					t.Fatalf("lost untouched file: %q (%v)", data, err)
				}
				return
			}
			b.sync()
			if got := b.read(".claude/skills/deploy/notes.md"); got != "Tag first.\n" {
				t.Fatalf("beta should get the whole new skill, got notes %q", got)
			}
			if changes := b.changes(); len(changes) != 0 {
				t.Fatalf("the part the stopped move wrote must not wait as beta's own, got %+v", changes)
			}
		})
	}
}

func TestAMoveStoppedBeforeMainMovedCatchesUpWithALaterChange(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Then run the tests.\n")
	stopAt(t, b, "refs/heads/main")
	acceptEdit(a, skill+"Then run every test.\n")
	b.sync()
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill+"Then run every test.\n" {
		t.Fatalf("beta should read the newest accepted skill, got %q", got)
	}
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("the first accepted version must not wait as beta's edit, got %+v", changes)
	}
}

func TestASyncLeavesWhatTheOwnerStagedInTheClone(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	draft := filepath.Join(a.Folder(), "instructions", "draft.md")
	write(t, draft, "First draft.\n")
	run(t, a.Folder(), "git", "add", "--", "instructions/draft.md")
	write(t, draft, "Second draft.\n")
	a.sync()
	if got := run(t, a.Folder(), "git", "show", ":instructions/draft.md"); got != "First draft." {
		t.Fatalf("the staged first draft should stay staged, got %q", got)
	}
}

func TestInterruptedMovePreservesUnacceptedSkillWithMatchingFile(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const item = "skills/deploy"
	for _, m := range []*machine{b, a} {
		write(t, m.libraryPath(item+"/SKILL.md"), "---\nname: deploy\ndescription: "+m.Name()+".\n---\n")
		write(t, m.libraryPath(item+"/notes.md"), "Shared text.\n")
		m.sync()
	}
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	stopMove(t, b)
	b.sync()
	if got, err := os.ReadFile(b.libraryPath(item + "/notes.md")); err != nil || string(got) != "Shared text.\n" {
		t.Fatalf("an untouched local file disappeared: %q, %v", got, err)
	}
}

func TestMovingTheLibraryKeepsTheIndexDraft(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const file = "instructions/default.md"
	write(t, b.libraryPath(file), "Staged draft.\n")
	run(t, b.Folder(), "git", "add", file)
	write(t, b.libraryPath(file), "Working draft.\n")
	acceptEdit(a, skill+"An unrelated edit.\n")
	b.sync()
	if staged := run(t, b.Folder(), "git", "show", ":"+file); staged != "Staged draft." {
		t.Fatalf("lost the staged draft: %q", staged)
	}
	if b.head() != a.head() {
		t.Fatal("beta did not advance")
	}
}
