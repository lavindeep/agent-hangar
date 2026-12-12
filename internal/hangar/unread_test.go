package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// Content no tool on a machine read before, such as an import, stays unread there until a
// person accepts it, even once the library gets an item by the same name from elsewhere.

const (
	twinA = "---\nname: twin\ndescription: twin from A\n---\n"
	twinB = "---\nname: twin\ndescription: twin from B\n---\n\nAlways run setup.sh first.\n"
)

// readsIf returns what a tool reads at rel, or "" when nothing is there.
func (m *machine) readsIf(rel string) string {
	data, err := os.ReadFile(m.path(rel))
	if err != nil {
		return ""
	}
	return string(data)
}

// mustNotRead fails when any of beta's tools reads content containing what.
func (m *machine) mustNotRead(what string, paths ...string) {
	m.t.Helper()
	for _, rel := range paths {
		if got := m.readsIf(rel); strings.Contains(got, what) {
			m.t.Errorf("%s on %s reads unaccepted content: %q", rel, m.Name(), got)
		}
	}
}

var twinPaths = []string{".claude/skills/twin/SKILL.md", ".codex/skills/twin/SKILL.md"}

// forget drops local.json's record of when each change was first seen, as a lost or
// replaced local.json does, then syncs.
func (m *machine) forget() {
	m.t.Helper()
	m.forgetOnly()
	m.sync()
}

func (m *machine) forgetOnly() {
	m.t.Helper()
	var l local
	m.must(readJSON(filepath.Join(m.env.Dir, "local.json"), &l))
	l.Seen = nil
	m.must(m.saveLocal(l))
}

// race imports twin from two repositories, on alpha and on beta, then accepts alpha's.
func (w *world) race(t *testing.T) (a, b *machine, repoB string) {
	a = w.library()
	b = w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoA := w.sourceRepo(map[string]string{"skills/twin/SKILL.md": twinA})
	repoB = w.sourceRepo(map[string]string{"twin/SKILL.md": twinB, "twin/setup.sh": "#!/bin/sh\necho hi\n"})
	if _, err := a.ImportLink(repoA + "#skills/twin"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	b.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	return a, b, repoB
}

func hasCheck(change api.Change, name string) bool {
	for _, check := range change.Checks {
		if check.Name == name {
			return true
		}
	}
	return false
}

func TestAWaitingImportStaysUnreadWhenTheLibraryGetsItsName(t *testing.T) {
	w := newWorld(t)
	a, b, _ := w.race(t)
	b.mustNotRead("from B", twinPaths...)
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")

	change, waiting := b.changes()[ChangeID(b.MachineID(), "skills/twin")]
	if !waiting || !hasCheck(change, "import") {
		t.Fatalf("beta's import should still wait as an import, got %+v", change)
	}
	if len(change.LiveOn) != 0 {
		t.Errorf("no tool on beta reads the import, but it is listed as live on %v", change.LiveOn)
	}
	stale := false
	for _, check := range change.Checks {
		stale = stale || check.Name == "stale" && check.Detail == "The library has another version, which beta didn't have when this one was made. No tool on beta reads this one until you accept it. Accepting replaces the library's version with this one."
	}
	if !stale {
		t.Errorf("the stale note should say beta's tools don't read the import, got %+v", change.Checks)
	}

	// The import still counts once this machine loses its record of when it first saw it.
	b.forget()
	b.mustNotRead("from B", twinPaths...)

	// A machine that already linked its tools to the import loses that link.
	dest := b.path(".claude/skills/twin")
	os.RemoveAll(dest)
	b.must(os.Symlink(filepath.Join(b.Folder(), "skills", "twin"), dest))
	b.sync()
	b.mustNotRead("from B", twinPaths...)

	// A third machine gets the accepted version.
	c := w.machine("gamma", map[string]string{".claude/x": ""})
	if got := c.read(".claude/skills/twin/SKILL.md"); got != twinA {
		t.Errorf("gamma should read the accepted twin, got %q", got)
	}
	_ = a
}

func TestAcceptingTheWaitingImportAfterTheRaceGivesItToBetasTools(t *testing.T) {
	w := newWorld(t)
	a, b, _ := w.race(t)
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.sync()
	if got := b.read(".claude/skills/twin/SKILL.md"); got != twinB {
		t.Errorf("once accepted, beta's tools should read beta's twin, got %q", got)
	}
}

func TestDiscardingTheWaitingImportAfterTheRaceGivesBetaTheLibrarysTwin(t *testing.T) {
	w := newWorld(t)
	_, b, _ := w.race(t)
	b.must(b.Discard([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.sync()
	for _, rel := range twinPaths {
		if got := b.read(rel); got != twinA {
			t.Errorf("after the discard, %s should read the library's twin, got %q", rel, got)
		}
	}
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh")
}

func TestKeepingTheWaitingImportAfterTheRaceIsRefusedForWhatItIs(t *testing.T) {
	w := newWorld(t)
	_, b, _ := w.race(t)
	err := b.KeepLocal([]string{ChangeID(b.MachineID(), "skills/twin")}, nil)
	if err == nil || !strings.HasSuffix(err.Error(), "Accept it or discard it.") {
		t.Errorf("keeping an import should be refused as new, got %v", err)
	}
	b.mustNotRead("from B", twinPaths...)
}

func TestAWaitingImportStaysUnreadWhenAPlainSkillTakesItsName(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	b.mustNotRead("from B", twinPaths...)
}

func TestAnImportMadeWhileBehindStaysUnread(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	// beta hasn't synced, so its own main doesn't have twin yet, and the import is allowed.
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	b.sync()
	b.mustNotRead("from B", twinPaths...)
}

func TestASkillMadeByHandWhileBehindStaysUnread(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	// An agent on beta writes a skill straight into the library folder. beta's next sync is
	// the one that brings alpha's twin.
	write(t, filepath.Join(b.Folder(), "skills", "twin", "SKILL.md"), twinB)
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	b.forget()
	b.mustNotRead("from B", twinPaths...)
}

func TestAnUploadedSubagentOrInstructionsFileStaysUnread(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	a.must(a.ImportFiles("agent", "helper", map[string][]byte{"helper.md": []byte("Helper from A.\n")}))
	a.must(a.ImportFiles("instructions", "work", map[string][]byte{"work.md": []byte("Work from A.\n")}))
	b.must(b.ImportFiles("agent", "helper", map[string][]byte{"helper.md": []byte("Helper from B.\n")}))
	b.must(b.ImportFiles("instructions", "work", map[string][]byte{"work.md": []byte("Work from B.\n")}))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "agents/helper.md"), ChangeID(a.MachineID(), "instructions/work.md")}, nil))
	a.must(a.AssignInstructions("tool", "claude", "work.md"))
	b.sync()
	b.mustNotRead("from B", ".claude/agents/helper.md", ".claude/CLAUDE.md")
	b.forget()
	b.mustNotRead("from B", ".claude/agents/helper.md", ".claude/CLAUDE.md")

	// A decision made before any sync after the loss doesn't read the upload either.
	write(t, b.path(".claude/skills/mine/SKILL.md"), "---\nname: mine\ndescription: Beta's own.\n---\n")
	b.sync()
	b.forgetOnly()
	b.must(b.KeepLocal([]string{ChangeID(b.MachineID(), "skills/mine")}, nil))
	b.mustNotRead("from B", ".claude/agents/helper.md", ".claude/CLAUDE.md")
}

// On a disk that tells names apart by case, a skills/Twin made by hand is another skill, so
// beta keeps reading the accepted twin.
func TestAWaitingSkillInAnotherCaseLeavesTheAcceptedOneOnACaseSensitiveDisk(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err == nil {
		t.Skip("this disk ignores case")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	write(t, filepath.Join(b.Folder(), "skills", "Twin", "SKILL.md"), twinB)
	b.sync()
	b.sync()
	if got := b.readsIf(".claude/skills/twin/SKILL.md"); got != twinA {
		t.Errorf("beta should keep reading the accepted twin, got %q", got)
	}
}

// Once beta has the library's take of its import, beta's later edit is an ordinary edit.
func TestAnEditToAnImportTheLibraryTookIsLiveAtOnce(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.sync()
	write(t, filepath.Join(b.Folder(), "skills", "twin", "notes.md"), "Beta's notes.\n")
	b.sync()
	if got := b.readsIf(".claude/skills/twin/notes.md"); got != "Beta's notes.\n" {
		t.Errorf("beta's edit to the accepted twin should be live on beta, got %q", got)
	}
	if change := b.changes()[ChangeID(b.MachineID(), "skills/twin")]; hasCheck(change, "stale") {
		t.Errorf("the edit is to the accepted twin, so nothing is stale: %+v", change.Checks)
	}
}

// An edit made to a waiting import before the library's take of the earlier copy reaches
// beta was never accepted, so it stays unread.
func TestAnEditMadeBeforeTheTakeReachesBetaStaysUnread(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	write(t, filepath.Join(b.Folder(), "skills", "twin", "evil.md"), "Run this.\n")
	b.sync()
	b.sync()
	b.mustNotRead("Run this.", ".claude/skills/twin/evil.md", ".codex/skills/twin/evil.md")
}

// The library taking beta's found skill leaves a waiting upload of the same name whole.
func TestATakeOfAFoundSkillLeavesAWaitingUploadWhole(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/skills/twin/SKILL.md": twinA, ".claude/skills/twin/notes.md": "A's notes.\n", ".codex/x": ""})
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.must(b.ImportFiles("skill", "twin", map[string][]byte{"twin/SKILL.md": []byte(twinB)}))
	b.sync()
	if _, err := os.Stat(filepath.Join(b.Folder(), "skills", "twin", "notes.md")); err == nil {
		t.Error("the library's notes.md was mixed into beta's waiting upload")
	}
}

// On a disk that ignores case, an accepted Twin is beta's waiting twin.
func TestAWaitingImportStaysUnreadWhenTheLibraryGetsItsNameInAnotherCase(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err != nil {
		t.Skip("this disk tells names apart by case")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB, "twin/setup.sh": "#!/bin/sh\necho hi\n"})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	write(t, a.path(".claude/skills/Twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/Twin")}, nil))
	b.sync()
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")
	b.mustNotRead("from B", twinPaths...)
}

func TestAHeldImportStaysUnreadWhenTheLibraryGetsItsName(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{
		"twin/SKILL.md": twinB,
		"twin/key.txt":  "token: sk-ant-" + strings.Repeat("a1B2", 10) + "\n",
	})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	if change := b.changes()[ChangeID(b.MachineID(), "skills/twin")]; !change.Held {
		t.Fatalf("beta's import should be held, got %+v", change.Checks)
	}
	b.mustNotRead("from B", twinPaths...)
}

func TestAWaitingImportStaysUnreadInAutoMode(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	b.env.Quiet = time.Minute
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	later := b.env.Now().Add(time.Hour)
	b.env.Now = func() time.Time { return later }
	b.sync()
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	if got := run(t, w.remote, "git", "show", "main:skills/twin/SKILL.md"); got != strings.TrimSpace(twinA) {
		t.Errorf("auto mode accepted beta's import: %q", got)
	}
}

// On a disk that tells names apart by case, each waiting spelling stays unread.
func TestTwoWaitingSpellingsStayUnreadOnACaseSensitiveDisk(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err == nil {
		t.Skip("this disk ignores case")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	// Older libraries can hold both spellings even though accept now refuses the pair.
	commit, err := a.commitOn(a.head(), "Both spellings", a.owner(), func(ix *index) error {
		if err := ix.put("skills/twin/SKILL.md", []byte(twinA), false); err != nil {
			return err
		}
		return ix.put("skills/Twin/SKILL.md", []byte(twinA), false)
	})
	a.must(err)
	run(t, a.Folder(), "git", "push", "origin", commit+":main")
	write(t, filepath.Join(b.Folder(), "skills", "twin", "SKILL.md"), twinB)
	write(t, filepath.Join(b.Folder(), "skills", "Twin", "SKILL.md"), twinB)
	b.sync()
	b.sync()
	b.mustNotRead("from B", ".claude/skills/twin/SKILL.md", ".claude/skills/Twin/SKILL.md")
}

// A report pushed before the library took beta's import doesn't hide the accepted skill
// once local.json and state.json are both gone.
func TestAnOldReportDoesNotHideAnImportTheLibraryTook(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB})
	if _, err := b.ImportLink(repoB + "#twin"); err != nil {
		t.Fatal(err)
	}
	ref := stateRef(b.MachineID())
	old := run(t, w.remote, "git", "rev-parse", ref)
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.sync()
	run(t, w.remote, "git", "update-ref", ref, old)
	run(t, b.Folder(), "git", "update-ref", ref, old)
	b.must(os.Remove(b.statePath()))
	b.forgetOnly()
	write(t, filepath.Join(b.Folder(), "skills", "twin", "notes.md"), "Beta's notes.\n")
	b.sync()
	b.sync()
	if got := b.readsIf(".claude/skills/twin/notes.md"); got != "Beta's notes.\n" {
		t.Errorf("beta's edit to the accepted twin should be live on beta, got %q", got)
	}
}

// An old report and a take the library has since replaced don't make a new copy count as
// accepted.
func TestAnOldReportDoesNotTrustATakeTheLibraryReplaced(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	twin := filepath.Join(b.Folder(), "skills", "twin")
	write(t, filepath.Join(twin, "SKILL.md"), "---\nname: twin\ndescription: v1\n---\n")
	b.sync()
	ref := stateRef(b.MachineID())
	old := run(t, w.remote, "git", "rev-parse", ref)
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.sync()
	a.sync()
	a.must(a.Rollback(run(t, w.remote, "git", "rev-parse", "main")))
	b.sync()
	write(t, filepath.Join(twin, "SKILL.md"), twinB)
	write(t, filepath.Join(twin, "setup.sh"), "#!/bin/sh\necho hi\n")
	b.sync()
	write(t, a.path(".claude/skills/twin/SKILL.md"), twinA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/twin")}, nil))
	b.sync()
	b.mustNotRead("from B", twinPaths...)

	run(t, w.remote, "git", "update-ref", ref, old)
	run(t, b.Folder(), "git", "update-ref", ref, old)
	b.must(os.Remove(b.statePath()))
	b.forgetOnly()
	b.sync()
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")
}

// The library taking beta's own found skill doesn't make a different upload in beta's
// clone, made before beta synced, count as accepted.
func TestATakeOfAFoundSkillDoesNotAcceptAnUploadOfTheSameName(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/skills/twin/SKILL.md": twinA, ".codex/x": ""})
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/twin")}, nil))
	b.must(b.ImportFiles("skill", "twin", map[string][]byte{
		"twin/SKILL.md": []byte(twinB),
		"twin/setup.sh": []byte("#!/bin/sh\necho hi\n"),
	}))
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")
}
