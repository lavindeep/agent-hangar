package hangar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAScriptThatIsExecutableOnlyHereIsTheMachinesOwnVersion(t *testing.T) {
	requireExecBit(t)
	w, a := testLibrary(t)
	script := "#!/bin/sh\necho OK\n"
	a.write(".claude/skills/pencil/SKILL.md", skill)
	a.write(".claude/skills/pencil/run.sh", script)
	a.syncAndAccept("skills/pencil")

	// Beta had the same skill before it joined, with the script executable.
	home := filepath.Join(w.root, "beta", "home")
	write(t, filepath.Join(home, ".claude/skills/pencil/SKILL.md"), skill)
	write(t, filepath.Join(home, ".claude/skills/pencil/run.sh"), script)
	testutil.NoError(t, os.Chmod(filepath.Join(home, ".claude/skills/pencil/run.sh"), 0o755))
	b := w.machine("beta", nil)
	testutil.Require(t, !b.isLink(".claude/skills/pencil"), "beta's executable script was replaced by the library's plain one")
	b.expectPending(b.changeID("skills/pencil"), true)
}

func TestASkillWithAnEmptyFolderFinishesJoiningTheLibrary(t *testing.T) {
	a := newWorld(t).library()
	a.write(".claude/skills/pencil/SKILL.md", skill)
	testutil.NoError(t, os.Mkdir(a.path(".claude/skills/pencil/templates"), 0o755))
	a.syncAndAccept("skills/pencil")
	a.sync()
	if !a.isLink(".claude/skills/pencil") || len(a.changes()) != 0 {
		t.Fatalf("the accepted skill should be a link with nothing waiting, got %+v", a.changes())
	}
	_, saved := a.backupFiles()[".claude/skills/pencil/templates/"]
	testutil.Require(t, saved, "the empty folder git can't hold should be in the backup")
}

func TestASkillThatHoldsALinkIsTheMachinesOwnVersion(t *testing.T) {
	w, a := testLibrary(t)
	a.write(".claude/skills/review/notes.md", "Notes.\n")
	a.syncAndAccept(reviewDir)

	// Beta had the skill before it joined, with notes.md a link to a file of its own.
	home := filepath.Join(w.root, "beta", "home")
	write(t, filepath.Join(home, claudeEntry), skill)
	write(t, filepath.Join(home, "notes.md"), "Notes.\n")
	testutil.NoError(t, os.Symlink(filepath.Join(home, "notes.md"), filepath.Join(home, ".claude/skills/review/notes.md")))
	b := w.machine("beta", nil)
	testutil.Require(t, !b.isLink(".claude/skills/review"), "beta's skill, which holds a link, was replaced with no backup")
	testutil.Require(t, b.isLink(".claude/skills/review/notes.md"), "beta's link inside the skill is gone")
}

func TestExecutableInstructionsWithTheLibrarysTextWaitForReview(t *testing.T) {
	requireExecBit(t)
	w, a := testLibrary(t)
	const file = claudeRules
	path := filepath.Join(w.root, "beta", "home", file)
	write(t, path, "Be brief.\n")
	a.must(os.Chmod(path, 0o755))
	b := w.machine("beta", nil)
	id := b.changeID(defaultRules)
	change := b.changes()[id]
	info, err := os.Lstat(path)
	b.must(err)
	if !info.Mode().IsRegular() || info.Mode()&0o100 == 0 || b.read(file) != "Be brief.\n" || change.Origin != "found" {
		t.Fatalf("beta should keep its executable instructions until review, got %v and %+v", info.Mode(), change)
	}
	diff, err := b.ChangeDiff(id, change.Version)
	b.must(err)
	if len(diff.Files) != 1 || diff.Files[0].Mode != "+x" || diff.Files[0].Patch != "" {
		t.Fatalf("expected only the executable bit to change: %+v", diff.Files)
	}
	a.sync()
	a.must(a.AcceptSeparate([]string{id}, nil))
	b.sync()
	info, err = os.Stat(path)
	b.must(err)
	if !b.isLink(file) || info.Mode()&0o100 == 0 || b.read(file) != "Be brief.\n" || len(b.changes()) != 0 {
		t.Fatalf("beta should link to its executable copy, got %v and %+v", info.Mode(), b.changes())
	}
	info, err = os.Stat(a.path(file))
	a.must(err)
	testutil.Require(t, info.Mode()&0o100 == 0, "adding a separate file changed the default instructions")
}
