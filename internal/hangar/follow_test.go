package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAnOfflineEditIsNotTakenForOneTheLibraryGotElsewhere(t *testing.T) {
	w, a := testLibrary(t)
	c := w.claude("gamma")
	c.write(claudeEntry, skill+"From gamma.\n")
	c.sync()
	c.write(claudeRules, "Gamma draft.\n")

	// Alpha writes the same text on its own, then accepts gamma's skill edit.
	a.write(claudeRules, "Gamma draft.\n")
	a.syncAndAccept(defaultRules)
	a.accept(c.changeID(reviewDir))
	a.write(claudeRules, "Later.\n")
	a.syncAndAccept(defaultRules)

	c.sync()
	testutil.Equal(t, c.read(claudeRules), "Gamma draft.\n")
}

func TestAModeEditSurvivesAnUnrelatedAccept(t *testing.T) {
	requireExecBit(t)
	a := newWorld(t).library()
	script := a.libraryPath(reviewEntry)
	a.must(os.Chmod(script, 0o755))
	a.write(claudeRules, "Be brief.\nAnd kind.\n")
	a.syncAndAccept(defaultRules)
	info, err := os.Stat(script)
	a.must(err)
	if info.Mode()&0o111 == 0 {
		t.Fatalf("the unaccepted chmod +x was undone: %v", info.Mode())
	}
}

func TestARolledBackModeEditDoesNotComeBack(t *testing.T) {
	requireExecBit(t)
	a, b := newWorld(t).pair()
	script := b.libraryPath(reviewEntry)
	b.must(os.Chmod(script, 0o755))
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	info, err := os.Stat(script)
	b.must(err)
	if info.Mode()&0o111 != 0 || len(b.changes()) != 0 {
		t.Fatalf("beta kept the rolled back chmod +x: %v, waiting %+v", info.Mode(), b.changes())
	}
}

// A clone on a file system that doesn't keep the execute bit, such as FAT, has
// core.fileMode false, and its files can all look executable. Only the content counts there.
func TestARolledBackEditFollowsTheLibraryWhereGitIgnoresTheExecuteBit(t *testing.T) {
	requireExecBit(t)
	a, b := newWorld(t).pair()
	b.git("config", "core.fileMode", "false")
	script := b.libraryPath(reviewEntry)
	b.must(os.Chmod(script, 0o755))
	b.write(claudeEntry, skill+"From beta.\n")
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	if got := b.read(claudeEntry); got != skill || len(b.changes()) != 0 {
		t.Fatalf("beta kept the rolled back edit: %q, waiting %+v", got, b.changes())
	}
}

func TestALinkWithTheRolledBackContentIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	a, b := newWorld(t).pair()
	b.git("config", "core.fileMode", "false")
	script := b.libraryPath(reviewEntry)
	write(t, script, skill+"From beta.\n")
	b.sync()
	a.sync()
	a.accept(b.changeID(reviewDir))

	// Offline, beta swaps the file for a link to the same text.
	elsewhere := filepath.Join(t.TempDir(), "SKILL.md")
	write(t, elsewhere, skill+"From beta.\n")
	b.must(os.Remove(script))
	b.must(os.Symlink(elsewhere, script))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	if target, err := os.Readlink(script); err != nil || target != elsewhere {
		t.Fatalf("beta's link was replaced: %q, %v", target, err)
	}
}

func TestAcceptingASkillThatAnotherMachineAddedFirstReplacesItWhole(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":    []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/one-only.py": []byte("print('alpha')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n"),
	}))
	a.accept(a.changeID("skills/pdf"))
	b.sync()

	b.accept(b.changeID("skills/pdf"))
	testutil.Require(t, b.rev("origin/main:skills/pdf/one-only.py") == "", "the library mixes alpha's skill into beta's")
}

func TestASkillAddedHereStaysWholeAcrossLaterSyncs(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From alpha.\n---\n")}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n")}))
	a.accept(a.changeID("skills/pdf"))
	b.sync()
	a.edit("skills/pdf/extra.py", "print('alpha')\n")
	a.syncAndAccept("skills/pdf")
	b.sync()

	b.accept(b.changeID("skills/pdf"))
	testutil.Require(t, b.rev("origin/main:skills/pdf/extra.py") == "", "a later file of alpha's mixed into beta's skill")
}

func TestAMachineFollowsTheLibraryOnceItsAdditionWasTaken(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "pdf", map[string][]byte{
		"pdf/SKILL.md":    []byte("---\nname: pdf\ndescription: From alpha.\n---\n"),
		"pdf/one-only.py": []byte("print('alpha')\n"),
	}))
	b.must(b.ImportFiles("skill", "pdf", map[string][]byte{"pdf/SKILL.md": []byte("---\nname: pdf\ndescription: From beta.\n---\n")}))
	a.sync()
	a.accept(b.changeID("skills/pdf"))
	a.accept(a.changeID("skills/pdf"))
	b.sync()

	b.expectPending(b.changeID("skills/pdf"), false)
}

func TestTwoMachinesCannotAddTheSameSkillInDifferentCase(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	a.must(a.ImportFiles("skill", "twin", map[string][]byte{"SKILL.md": []byte(twinA)}))
	b.must(b.ImportFiles("skill", "Twin", map[string][]byte{"SKILL.md": []byte(twinB)}))
	a.sync()
	first := a.changeID("skills/twin")
	second := b.changeID("skills/Twin")
	before := a.head()
	if err := a.Accept([]string{first, second}, nil); err == nil || w.git("rev-parse", "main") != before {
		t.Fatalf("the selection should be refused whole: %v", err)
	}
	a.accept(first)
	testutil.ErrorContains(t, a.Accept([]string{second}, nil), "letter case")
}

func TestEditsAcceptedTogetherEachFollowTheirOwnRollback(t *testing.T) {
	const agent = "---\nname: helper\ndescription: Helps.\n---\n"
	a, b := newWorld(t).pair()
	for _, name := range []string{"edited", "edited-again", "deleted", "deleted-kept"} {
		a.edit("agents/"+name+".md", agent)
		a.syncAndAccept("agents/" + name + ".md")
	}
	b.sync()

	b.edit("agents/edited.md", agent+"From beta.\n")
	b.edit("agents/edited-again.md", agent+"From beta.\n")
	b.edit("agents/added.md", agent)
	b.edit("agents/added-kept.md", agent)
	b.must(os.Remove(b.libraryPath("agents/deleted.md")))
	b.must(os.Remove(b.libraryPath("agents/deleted-kept.md")))
	modes := runtime.GOOS != "windows"
	if modes {
		b.must(os.Chmod(b.libraryPath(reviewEntry), 0o755))
	}
	b.sync()
	a.sync()
	var ids []string
	for id := range a.changes() {
		ids = append(ids, id)
	}
	a.accept(ids...)

	undo := map[string]bool{"agents/edited.md": true, "agents/edited-again.md": true, "agents/added.md": true, "agents/deleted.md": true, reviewDir: true}
	for _, entry := range a.Overview().History[:len(ids)] {
		if undo[entry.Items[0]] {
			a.must(a.Rollback(entry.Commit))
		}
	}
	// Beta hasn't synced since the accept, and edits one file again.
	b.edit("agents/edited-again.md", agent+"Newer.\n")
	b.sync()

	for name, want := range map[string]string{
		"edited": agent, "edited-again": agent + "Newer.\n", "added": "", "added-kept": agent, "deleted": agent, "deleted-kept": "",
	} {
		got, err := os.ReadFile(b.libraryPath("agents/" + name + ".md"))
		if string(got) != want || (err != nil) != (want == "") {
			t.Errorf("agents/%s.md is %q, %v, want %q", name, got, err, want)
		}
	}
	if modes {
		info, err := os.Stat(b.libraryPath(reviewEntry))
		b.must(err)
		testutil.Require(t, info.Mode()&0o111 == 0, "the rolled back chmod +x stayed: %v", info.Mode())
	}
	changes := b.changes()
	if _, waiting := changes[b.changeID("agents/edited-again.md")]; !waiting || len(changes) != 1 {
		t.Errorf("only beta's newer edit should wait, got %+v", changes)
	}
}
