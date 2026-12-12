package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/testutil"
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

func (w *world) importTwin(b *machine) {
	w.t.Helper()
	b.importLink(w.sourceRepo(map[string]string{"twin/SKILL.md": twinB}) + "#twin")
}

func (a *machine) addTwin() {
	a.t.Helper()
	a.write(".claude/skills/twin/SKILL.md", twinA)
	a.syncAndAccept("skills/twin")
}

// race imports twin from two repositories, on alpha and on beta, then accepts alpha's.
func (w *world) race() (a, b *machine, repoB string) {
	a = w.library()
	b = w.claudeAndCodex("beta")
	repoA := w.sourceRepo(map[string]string{"skills/twin/SKILL.md": twinA})
	repoB = w.sourceRepo(map[string]string{"twin/SKILL.md": twinB, "twin/setup.sh": "#!/bin/sh\necho hi\n"})
	a.importLink(repoA + "#skills/twin")
	b.importLink(repoB + "#twin")
	a.sync()
	b.sync()
	a.accept(a.changeID("skills/twin"))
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
	_, b, _ := w.race()
	b.mustNotRead("from B", twinPaths...)
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")

	change, waiting := b.changes()[b.changeID("skills/twin")]
	testutil.Require(t, waiting && hasCheck(change, "import"), "beta's import should still wait as an import, got %+v", change)
	testutil.Check(t, len(change.LiveOn) == 0, "no tool on beta reads the import, but it is listed as live on %v", change.LiveOn)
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
	b.must(os.Symlink(b.libraryPath("skills/twin"), dest))
	b.sync()
	b.mustNotRead("from B", twinPaths...)

	// A third machine gets the accepted version.
	c := w.claude("gamma")
	testutil.CheckEqual(t, c.read(".claude/skills/twin/SKILL.md"), twinA)
}

func TestAcceptingTheWaitingImportAfterTheRaceGivesItToBetasTools(t *testing.T) {
	a, b, _ := newWorld(t).race()
	a.accept(b.changeID("skills/twin"))
	b.sync()
	testutil.CheckEqual(t, b.read(".claude/skills/twin/SKILL.md"), twinB)
}

func TestDiscardingTheWaitingImportAfterTheRaceGivesBetaTheLibrarysTwin(t *testing.T) {
	_, b, _ := newWorld(t).race()
	b.discard(b.changeID("skills/twin"))
	b.sync()
	for _, rel := range twinPaths {
		testutil.CheckEqual(t, b.read(rel), twinA)
	}
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh")
}

func TestKeepingTheWaitingImportAfterTheRaceIsRefusedForWhatItIs(t *testing.T) {
	_, b, _ := newWorld(t).race()
	err := b.KeepLocal([]string{b.changeID("skills/twin")}, nil)
	if err == nil || !strings.HasSuffix(err.Error(), "Accept it or discard it.") {
		t.Errorf("keeping an import should be refused as new, got %v", err)
	}
	b.mustNotRead("from B", twinPaths...)
}

func TestAWaitingImportStaysUnreadWhenAPlainSkillTakesItsName(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	w.importTwin(b)
	a.addTwin()
	b.sync()
	b.mustNotRead("from B", twinPaths...)
}

func TestAnImportMadeWhileBehindStaysUnread(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	a.addTwin()
	// beta hasn't synced, so its own main doesn't have twin yet, and the import is allowed.
	w.importTwin(b)
	b.sync()
	b.mustNotRead("from B", twinPaths...)
}

func TestASkillMadeByHandWhileBehindStaysUnread(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	a.addTwin()
	// An agent on beta writes a skill straight into the library folder. beta's next sync is
	// the one that brings alpha's twin.
	b.edit("skills/twin/SKILL.md", twinB)
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	b.forget()
	b.mustNotRead("from B", twinPaths...)
}

func TestAnUploadedSubagentOrInstructionsFileStaysUnread(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	a.must(a.ImportFiles("agent", "helper", map[string][]byte{"helper.md": []byte("Helper from A.\n")}))
	a.must(a.ImportFiles("instructions", "work", map[string][]byte{"work.md": []byte("Work from A.\n")}))
	b.must(b.ImportFiles("agent", "helper", map[string][]byte{"helper.md": []byte("Helper from B.\n")}))
	b.must(b.ImportFiles("instructions", "work", map[string][]byte{"work.md": []byte("Work from B.\n")}))
	a.accept(a.changeID("agents/helper.md"), a.changeID("instructions/work.md"))
	a.must(a.AssignInstructions("tool", "claude", "work.md"))
	b.sync()
	b.mustNotRead("from B", ".claude/agents/helper.md", claudeRules)
	b.forget()
	b.mustNotRead("from B", ".claude/agents/helper.md", claudeRules)

	// A decision made before any sync after the loss doesn't read the upload either.
	b.write(".claude/skills/mine/SKILL.md", "---\nname: mine\ndescription: Beta's own.\n---\n")
	b.sync()
	b.forgetOnly()
	b.keep(b.changeID("skills/mine"))
	b.mustNotRead("from B", ".claude/agents/helper.md", claudeRules)
}

// On a disk that tells names apart by case, a skills/Twin made by hand is another skill, so
// beta keeps reading the accepted twin.
func TestAWaitingSkillInAnotherCaseLeavesTheAcceptedOneOnACaseSensitiveDisk(t *testing.T) {
	distinguishesCase(t)
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	a.addTwin()
	b.sync()
	b.edit("skills/Twin/SKILL.md", twinB)
	b.sync()
	b.sync()
	testutil.CheckEqual(t, b.readsIf(".claude/skills/twin/SKILL.md"), twinA)
}

// Once beta has the library's take of its import, beta's later edit is an ordinary edit.
// Beta has yet to sync the accepted version.
func acceptTwinFromBeta(t *testing.T) *machine {
	t.Helper()
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	w.importTwin(b)
	a.sync()
	a.accept(b.changeID("skills/twin"))
	return b
}

func TestAnEditToAnImportTheLibraryTookIsLiveAtOnce(t *testing.T) {
	b := acceptTwinFromBeta(t)
	b.sync()
	b.edit("skills/twin/notes.md", "Beta's notes.\n")
	b.sync()
	testutil.CheckEqual(t, b.readsIf(".claude/skills/twin/notes.md"), "Beta's notes.\n")
	if change := b.changes()[b.changeID("skills/twin")]; hasCheck(change, "stale") {
		t.Errorf("the edit is to the accepted twin, so nothing is stale: %+v", change.Checks)
	}
}

// An edit made to a waiting import before the library's take of the earlier copy reaches
// beta was never accepted, so it stays unread.
func TestAnEditMadeBeforeTheTakeReachesBetaStaysUnread(t *testing.T) {
	b := acceptTwinFromBeta(t)
	b.edit("skills/twin/evil.md", "Run this.\n")
	b.sync()
	b.sync()
	b.mustNotRead("Run this.", ".claude/skills/twin/evil.md", ".codex/skills/twin/evil.md")
}

// On a disk that ignores case, an accepted Twin is beta's waiting twin.
func TestAWaitingImportStaysUnreadWhenTheLibraryGetsItsNameInAnotherCase(t *testing.T) {
	foldsCase(t)
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	repoB := w.sourceRepo(map[string]string{"twin/SKILL.md": twinB, "twin/setup.sh": "#!/bin/sh\necho hi\n"})
	b.importLink(repoB + "#twin")
	a.write(".claude/skills/Twin/SKILL.md", twinA)
	a.syncAndAccept("skills/Twin")
	b.sync()
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")
	b.mustNotRead("from B", twinPaths...)
}

func TestAHeldImportStaysUnreadWhenTheLibraryGetsItsName(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	repoB := w.sourceRepo(map[string]string{
		"twin/SKILL.md": twinB,
		"twin/key.txt":  "token: sk-ant-" + strings.Repeat("a1B2", 10) + "\n",
	})
	b.importLink(repoB + "#twin")
	a.addTwin()
	b.sync()
	if change := b.changes()[b.changeID("skills/twin")]; !change.Held {
		t.Fatalf("beta's import should be held, got %+v", change.Checks)
	}
	b.mustNotRead("from B", twinPaths...)
}

func TestAWaitingImportStaysUnreadInAutoMode(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	b := w.claudeAndCodex("beta")
	b.env.Quiet = time.Minute
	w.importTwin(b)
	a.addTwin()
	b.elapse(time.Hour)
	b.sync()
	b.sync()
	b.mustNotRead("from B", twinPaths...)
	testutil.CheckEqual(t, w.git("show", "main:skills/twin/SKILL.md"), strings.TrimSpace(twinA))
}

// On a disk that tells names apart by case, each waiting spelling stays unread.
func TestTwoWaitingSpellingsStayUnreadOnACaseSensitiveDisk(t *testing.T) {
	distinguishesCase(t)
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	// Older libraries can hold both spellings even though accept now refuses the pair.
	commit, err := a.commitOn(a.head(), "Both spellings", a.owner(), func(ix *index) error {
		if err := ix.put("skills/twin/SKILL.md", []byte(twinA), false); err != nil {
			return err
		}
		return ix.put("skills/Twin/SKILL.md", []byte(twinA), false)
	})
	a.must(err)
	a.git("push", "origin", commit+":main")
	b.edit("skills/twin/SKILL.md", twinB)
	b.edit("skills/Twin/SKILL.md", twinB)
	b.sync()
	b.sync()
	b.mustNotRead("from B", ".claude/skills/twin/SKILL.md", ".claude/skills/Twin/SKILL.md")
}

// A report pushed before the library took beta's import doesn't hide the accepted skill
// once local.json and state.json are both gone.
func TestAnOldReportDoesNotHideAnImportTheLibraryTook(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	w.importTwin(b)
	ref := stateRef(b.MachineID())
	old := w.git("rev-parse", ref)
	a.sync()
	a.accept(b.changeID("skills/twin"))
	b.sync()
	w.git("update-ref", ref, old)
	b.git("update-ref", ref, old)
	b.must(os.Remove(b.statePath()))
	b.forgetOnly()
	b.edit("skills/twin/notes.md", "Beta's notes.\n")
	b.sync()
	b.sync()
	testutil.CheckEqual(t, b.readsIf(".claude/skills/twin/notes.md"), "Beta's notes.\n")
}

// An old report and a take the library has since replaced don't make a new copy count as
// accepted.
func TestAnOldReportDoesNotTrustATakeTheLibraryReplaced(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	twin := b.libraryPath("skills/twin")
	write(t, filepath.Join(twin, "SKILL.md"), "---\nname: twin\ndescription: v1\n---\n")
	b.sync()
	ref := stateRef(b.MachineID())
	old := w.git("rev-parse", ref)
	a.sync()
	a.accept(b.changeID("skills/twin"))
	b.sync()
	a.sync()
	a.must(a.Rollback(w.git("rev-parse", "main")))
	b.sync()
	write(t, filepath.Join(twin, "SKILL.md"), twinB)
	write(t, filepath.Join(twin, "setup.sh"), "#!/bin/sh\necho hi\n")
	b.sync()
	a.addTwin()
	b.sync()
	b.mustNotRead("from B", twinPaths...)

	w.git("update-ref", ref, old)
	b.git("update-ref", ref, old)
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
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".claude/skills/twin/SKILL.md": twinA, ".claude/skills/twin/notes.md": "A's notes.\n", ".codex/x": ""})
	a.sync()
	a.accept(b.changeID("skills/twin"))
	b.must(b.ImportFiles("skill", "twin", map[string][]byte{
		"twin/SKILL.md": []byte(twinB),
		"twin/setup.sh": []byte("#!/bin/sh\necho hi\n"),
	}))
	b.sync()
	testutil.Missing(t, b.libraryPath("skills/twin/notes.md"))
	b.mustNotRead("from B", twinPaths...)
	b.mustNotRead("echo hi", ".claude/skills/twin/setup.sh", ".codex/skills/twin/setup.sh")
}
