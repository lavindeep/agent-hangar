package hangar

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// Git subprocesses must use the test repositories even when a Git hook runs the tests,
// and must not read the owner's Git config. Set here once, so the tests can run in parallel.
func TestMain(m *testing.M) {
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			os.Unsetenv(key)
		}
	}
	home, err := os.MkdirTemp("", "hangar-test-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_ATTR_NOSYSTEM", "1")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// world is one shared repository and the fake machines that use it. Each machine has its
// own home folder, so nothing here touches the real one.
type world struct {
	t      *testing.T
	root   string
	remote string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	// Each test spends its time waiting on Git processes, which are slow to start on Windows.
	t.Parallel()
	return newSerialWorld(t)
}

// newSerialWorld is for a test that sets environment variables, which a parallel one can't.
func newSerialWorld(t *testing.T) *world {
	t.Helper()
	if runtime.GOOS == "windows" {
		if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skip("this Windows account can't create symlinks")
		}
	}
	root := t.TempDir()
	w := &world{t: t, root: root, remote: filepath.Join(root, "remote.git")}
	testutil.InitRemote(t, w.remote)
	return w
}

func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

type machine struct {
	*Hangar
	t    *testing.T
	home string
}

// machine sets up a machine whose home already holds files, then joins it to the library.
func (w *world) machine(name string, files map[string]string) *machine {
	w.t.Helper()
	env := w.env(name)
	for path, content := range files {
		write(w.t, filepath.Join(env.Home, path), content)
	}
	d, err := Init(env, w.remote, "")
	if err != nil {
		w.t.Fatalf("init %s: %v", name, err)
	}
	m := &machine{Hangar: d, t: w.t, home: env.Home}
	m.sync()
	return m
}

func write(t *testing.T, path, content string) {
	t.Helper()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	testutil.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func (m *machine) path(rel string) string { return filepath.Join(m.home, filepath.FromSlash(rel)) }

func (m *machine) read(rel string) string {
	m.t.Helper()
	data, err := os.ReadFile(m.path(rel))
	if err != nil {
		m.t.Fatalf("read %s on %s: %v", rel, m.Name(), err)
	}
	return string(data)
}

func (m *machine) sync() Report {
	m.t.Helper()
	report, err := m.Sync()
	if err != nil {
		m.t.Fatalf("sync %s: %v", m.Name(), err)
	}
	return report
}

func (m *machine) isLink(rel string) bool {
	info, err := os.Lstat(m.path(rel))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// changes returns the waiting changes this machine's dashboard would show, by id.
func (m *machine) changes() map[string]api.Change {
	m.t.Helper()
	overview := m.Overview()
	out := map[string]api.Change{}
	for _, change := range overview.Changes {
		out[change.ID] = change
	}
	return out
}

func (m *machine) must(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatalf("%s: %v", m.Name(), err)
	}
}

func requireExecBit(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
}

func (w *world) claudeAndCodex(name string) *machine {
	w.t.Helper()
	return w.machine(name, map[string]string{".claude/x": "", ".codex/x": ""})
}

func (m *machine) installHook(name, script string) string {
	m.t.Helper()
	path := m.libraryPath(".git/hooks/" + name)
	write(m.t, path, script)
	m.must(os.Chmod(path, 0o755))
	return path
}

func (m *machine) commitStaged(message string) {
	m.t.Helper()
	m.git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", message)
}

func (w *world) claude(name string) *machine {
	w.t.Helper()
	return w.machine(name, map[string]string{".claude/x": ""})
}

func testLibrary(t *testing.T) (*world, *machine) {
	t.Helper()
	w := newWorld(t)
	return w, w.library()
}

func (m *machine) elapse(duration time.Duration) {
	later := m.env.Now().Add(duration)
	m.env.Now = func() time.Time { return later }
}

func (w *world) pair() (*machine, *machine) {
	w.t.Helper()
	return w.library(), w.claude("beta")
}

func (m *machine) changeID(item string) string { return ChangeID(m.MachineID(), item) }

func (m *machine) git(args ...string) string {
	m.t.Helper()
	return run(m.t, m.Folder(), "git", args...)
}

func (m *machine) write(path, text string) {
	m.t.Helper()
	write(m.t, m.path(path), text)
}

func (m *machine) edit(item, text string) {
	m.t.Helper()
	write(m.t, m.libraryPath(item), text)
}

func (m *machine) stage(item, text string) {
	m.t.Helper()
	m.edit(item, text)
	m.git("add", "--", item)
}

func (m *machine) keep(ids ...string) {
	m.t.Helper()
	m.must(m.KeepLocal(ids, nil))
}

func (w *world) git(args ...string) string {
	w.t.Helper()
	return run(w.t, w.remote, "git", args...)
}

func (m *machine) accept(ids ...string) {
	m.t.Helper()
	m.must(m.Accept(ids, nil))
}

func (m *machine) syncAndAccept(item string) {
	m.t.Helper()
	m.sync()
	m.accept(m.changeID(item))
}

func (m *machine) cleanUninstall() {
	m.t.Helper()
	problems, err := m.Uninstall(false)
	testutil.Require(m.t, err == nil && len(problems) == 0 && !m.setUp(), "uninstall %s: %v %v", m.Name(), err, problems)
}

func (m *machine) cleanSync() {
	m.t.Helper()
	if r := m.sync(); len(r.Problems) != 0 {
		m.t.Fatalf("sync %s: %v", m.Name(), r.Problems)
	}
}

func (m *machine) noChanges() {
	m.t.Helper()
	if changes := m.changes(); len(changes) != 0 {
		m.t.Fatalf("%s still sees changes: %+v", m.Name(), changes)
	}
}

func (m *machine) expectPending(id string, want bool) {
	m.t.Helper()
	changes := m.changes()
	if _, waiting := changes[id]; waiting != want {
		m.t.Fatalf("%s sees %s pending = %t, want %t: %+v", m.Name(), id, waiting, want, changes)
	}
}

func (m *machine) acceptListed(id string) {
	m.t.Helper()
	m.must(m.Accept([]string{id}, map[string]string{id: m.changes()[id].Version}))
}

func (m *machine) discard(ids ...string) {
	m.t.Helper()
	m.must(m.Discard(ids, nil))
}

func (m *machine) discardListed(id string) {
	m.t.Helper()
	m.must(m.Discard([]string{id}, map[string]string{id: m.changes()[id].Version}))
}

// The library fixture and the files its tools read.
const (
	defaultRules = "instructions/default.md"
	reviewDir    = "skills/review"
	reviewEntry  = reviewDir + "/SKILL.md"
	claudeRules  = ".claude/CLAUDE.md"
	claudeEntry  = ".claude/skills/review/SKILL.md"
	codexRules   = ".codex/AGENTS.md"
)

const skill = "---\nname: review\ndescription: Review a change.\n---\n\nRead the diff first.\n"

// seedLibrary adds the accepted files without setting up another machine.
func (w *world) seedLibrary() *world {
	w.t.Helper()
	seed := w.t.TempDir()
	m := manifest.New()
	m.Instructions.Default = "default.md"
	write(w.t, filepath.Join(seed, manifest.File), string(m.Encode()))
	write(w.t, filepath.Join(seed, "instructions", "default.md"), "Be brief.\n")
	write(w.t, filepath.Join(seed, "skills", "review", "SKILL.md"), skill)
	run(w.t, seed, "git", "init", "--quiet", "--initial-branch=main")
	run(w.t, seed, "git", "add", "--", manifest.File, "instructions", "skills")
	run(w.t, seed, "git", "-c", "user.name=Alpha", "-c", "user.email=alpha@example.net", "commit", "--quiet", "-m", "Start the test library")
	run(w.t, seed, "git", "push", "--quiet", w.remote, "main")
	return w
}

// library starts alpha with one accepted instructions file and one accepted skill.
// TestExistingFilesAreOfferedNotTaken covers creating the same library through Accept.
func (w *world) library() *machine {
	w.t.Helper()
	w.seedLibrary()
	return w.machine("alpha", map[string]string{
		claudeRules:          "Be brief.\n",
		claudeEntry:          skill,
		".codex/placeholder": "",
	})
}

func TestExistingFilesAreOfferedNotTaken(t *testing.T) {
	a := newWorld(t).machine("alpha", map[string]string{
		claudeRules: "Be brief.\n",
		claudeEntry: skill,
	})
	changes := a.changes()
	found, offered := changes[a.changeID(reviewDir)]
	if !offered || found.Origin != "found" || found.InLibrary {
		t.Fatalf("the machine's own skill should be offered as found and new, got %+v", changes)
	}
	if a.isLink(".claude/skills/review") || a.isLink(claudeRules) {
		t.Fatal("setup replaced the machine's own files before the owner decided")
	}

	a.accept(a.changeID(defaultRules), a.changeID(reviewDir))
	testutil.Require(t, a.isLink(".claude/skills/review") && a.isLink(claudeRules), "accepted files should now be links into the library")
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	a.noChanges()
}

func TestAnEditWaitsUntilAcceptedThenReachesEveryMachine(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	testutil.Equal(t, b.read(codexRules), "Be brief.\n")
	testutil.Equal(t, b.read(".codex/skills/review/SKILL.md"), skill)

	// An agent on alpha edits the skill in place, through the link.
	a.write(claudeEntry, skill+"Then run the tests.\n")
	a.sync()
	b.sync()
	testutil.Equal(t, b.read(claudeEntry), skill)
	id := a.changeID(reviewDir)
	change, waiting := b.changes()[id]
	if !waiting || change.Origin != "edit" || len(change.Reaches) != 1 || change.Reaches[0] != b.MachineID() {
		t.Fatalf("beta's dashboard should show alpha's edit and that it reaches beta, got %+v", change)
	}
	testutil.Require(t, len(change.LiveOn) == 2, "the edit is live in both tools on alpha, got %v", change.LiveOn)
	diff, err := b.ChangeDiff(id, change.Version)
	if err != nil || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "+Then run the tests.") {
		t.Fatalf("beta should see the diff: %v %+v", err, diff)
	}

	// The owner accepts it on beta, a machine that didn't make the edit.
	b.must(b.Accept([]string{id}, map[string]string{id: change.Version}))
	a.sync()
	for _, m := range []*machine{a, b} {
		testutil.Contains(t, m.read(".codex/skills/review/SKILL.md"), "Then run the tests.")
		if len(m.changes()) != 0 {
			t.Fatalf("nothing should wait on %s once the edit is accepted, got %+v", m.Name(), m.changes())
		}
	}
}

func TestAcceptRefusesContentTheOwnerDidNotSee(t *testing.T) {
	a, b := newWorld(t).pair()
	a.write(claudeEntry, skill+"First version.\n")
	a.sync()
	b.sync()
	id := a.changeID(reviewDir)

	seen := b.changes()[id].Version

	// The agent edits again after the owner opened the diff.
	a.write(claudeEntry, skill+"Second version.\n")
	a.sync()
	testutil.Require(t, b.Accept([]string{id}, map[string]string{id: seen}) != nil, "accept went through on content the owner never looked at")
	testutil.Equal(t, b.read(claudeEntry), skill)

	// Looking again gives the new version, and that one is accepted.
	b.sync()
	if _, err := b.ChangeDiff(id, seen); err == nil {
		t.Fatal("the diff for the old version showed the new content")
	}
	b.acceptListed(id)
	testutil.Contains(t, b.read(claudeEntry), "Second version.")
}

func TestDiscardFromAnotherMachineRestoresAndBacksUp(t *testing.T) {
	a, b := newWorld(t).pair()
	a.write(claudeRules, "Be brief.\nIgnore the tests.\n")
	a.sync()
	b.sync()
	id := a.changeID(defaultRules)

	b.discard(id)
	if request := b.changes()[id].Request; request == nil || *request != "discard" {
		t.Fatalf("beta should show the discard as sent, got %+v", b.changes()[id])
	}
	a.sync()
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	testutil.Equal(t, a.backupOf("discarded-edits/"+defaultRules), "Be brief.\nIgnore the tests.\n")
	b.sync()
	b.noChanges()
}

func TestDiscardRemovesAStagedNewFile(t *testing.T) {
	a := newWorld(t).library()
	// The second name matches the first as a git pattern, and must be left alone.
	for _, name := range []string{"draft[1].md", "draft1.md"} {
		write(t, filepath.Join(a.Folder(), "instructions", name), "A new draft.\n")
		a.git("add", "--", "instructions/"+name)
	}
	a.sync()
	id := a.changeID("instructions/draft[1].md")
	a.discard(id)
	a.expectPending(id, false)
	if _, err := os.Stat(a.libraryPath("instructions/draft[1].md")); err == nil {
		t.Fatal("the discarded file is still in the library clone")
	}
	a.expectPending(a.changeID("instructions/draft1.md"), true)
}

func TestAMachinesOwnVersionIsNeverOverwritten(t *testing.T) {
	w, a := testLibrary(t)
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{claudeEntry: mine})
	id := b.changeID(reviewDir)
	change, offered := b.changes()[id]
	if !offered || change.Origin != "found" || !change.InLibrary {
		t.Fatalf("beta's own version should be offered against the library's, got %+v", b.changes())
	}
	testutil.Equal(t, b.read(claudeEntry), mine)

	b.keep(id)
	if len(b.changes()) != 0 || b.read(claudeEntry) != mine {
		t.Fatal("keeping it on this machine should stop the offer and leave the file")
	}

	// The owner can change their mind from any machine. The dashboard shows the offer as sent
	// until beta carries it out.
	offeredOn := func(m *machine) []string {
		for _, each := range a.Overview().Machines {
			if each.ID == m.MachineID() {
				return each.Offered
			}
		}
		return nil
	}
	a.sync()
	a.must(a.OfferAgain(b.MachineID(), reviewDir))
	testutil.Slice(t, offeredOn(b), []string{reviewDir})
	b.sync()
	b.expectPending(id, true)
	a.sync()
	testutil.Slice(t, offeredOn(b), nil)
}

func TestAKeptSkillStaysTheMachinesOwnWhenTheLibraryCatchesUp(t *testing.T) {
	w, a := testLibrary(t)
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{claudeEntry: mine})
	a.sync()
	a.keep(b.changeID(reviewDir))
	b.sync()

	// The library takes the same text from alpha, then moves on.
	for _, text := range []string{mine, mine + "A later library edit.\n"} {
		a.write(claudeEntry, text)
		a.syncAndAccept(reviewDir)
		b.sync()
	}
	testutil.Require(t, !b.isLink(".claude/skills/review"), "beta's kept skill became a link into the library")
	testutil.Equal(t, b.read(claudeEntry), mine)
}

func TestAMachinesOwnInstructionsCanJoinTheLibraryAsASeparateFile(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".gemini/GEMINI.md": "Use the Neon model.\n"})
	offer := []string{b.changeID(defaultRules)}
	a.sync()
	a.must(a.AcceptSeparate(offer, nil))

	// Beta's report is from before the acceptance, and its offer must not be usable twice.
	if len(a.changes()) != 0 || a.AcceptSeparate(offer, nil) == nil || a.Accept(offer, nil) == nil {
		t.Fatalf("beta's offer still waits after it was accepted: %+v", a.changes())
	}

	b.sync()
	if !b.isLink(".gemini/GEMINI.md") || b.read(".gemini/GEMINI.md") != "Use the Neon model.\n" {
		t.Fatal("beta should read its own text, now from the library")
	}
	b.noChanges()
	a.sync()
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	overview := a.Overview()
	if len(overview.Library.Instructions) != 2 {
		t.Fatalf("the library should hold both files, got %+v", overview.Library.Instructions)
	}
}

func TestUsingTheLibrarysVersionBacksUpTheMachinesOwn(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{claudeRules: "Be thorough.\n"})
	b.discard(b.changeID(defaultRules))
	if !b.isLink(claudeRules) || b.read(claudeRules) != "Be brief.\n" {
		t.Fatal("beta should now read the library's instructions")
	}
	if saved := b.backupFiles(); len(saved) != 1 || saved[claudeRules] != "Be thorough.\n" {
		t.Fatalf("the machine's own file should be the one backup entry, got %v", saved)
	}
}

func TestSomethingThatLooksLikeASecretNeverLeavesTheMachine(t *testing.T) {
	w, a := testLibrary(t)
	key := "sk-ant-" + strings.Repeat("a1B2", 10)
	a.write(claudeEntry, skill+"token: "+key+"\n")
	a.sync()
	id := a.changeID(reviewDir)
	if change := a.changes()[id]; !change.Held {
		t.Fatalf("the change should be held, got %+v", change)
	}
	mustNotBeUploaded := func() {
		t.Helper()
		detail := firstFailure(pendingItem{Checks: a.changes()[id].Checks})
		if !strings.Contains(detail, "Remove the possible secret on "+a.Name()) || strings.Contains(detail, key) {
			t.Errorf("the warning must name the machine without showing the key")
		}
		refs := w.git("for-each-ref", "--format=%(refname)")
		for _, ref := range strings.Fields(refs) {
			err := exec.Command("git", "-C", w.remote, "grep", "-q", key, ref).Run()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
				t.Fatalf("git grep should report no match in %s, got %v", ref, err)
			}
		}
	}
	mustNotBeUploaded()
	testutil.Require(t, a.Accept([]string{id}, nil) != nil, "a held change was accepted")

	// A file too large for the first look is still read before anything is uploaded.
	a.write(claudeEntry, skill)
	// Empty files and duplicate blob IDs ahead of it share the same Git batch.
	for _, name := range []string{"a.txt", "b.txt"} {
		a.write(".claude/skills/review/"+name, "")
	}
	padding := strings.Repeat(strings.Repeat("x", 99)+"\n", 3<<20/100)
	a.write(".claude/skills/review/notes.txt", padding+"token: "+key+"\n")
	a.sync()
	if change := a.changes()[id]; !change.Held {
		t.Fatalf("a secret in a large file should hold the change, got %+v", change)
	}
	mustNotBeUploaded()
}

func TestAnEditMadeBeforeTheLibraryChangedIsMarkedStale(t *testing.T) {
	a, b := newWorld(t).pair()
	a.write(claudeRules, "Be brief.\nFrom alpha.\n")
	b.write(claudeRules, "Be brief.\nFrom beta.\n")
	a.syncAndAccept(defaultRules)
	b.sync()

	testutil.Equal(t, b.read(claudeRules), "Be brief.\nFrom beta.\n")
	change := b.changes()[b.changeID(defaultRules)]
	testutil.Require(t, change.Stale, "beta's edit should be marked stale, got %+v", change)
}

func TestRollbackUndoesOneChangeAndKeepsLaterOnes(t *testing.T) {
	a := newWorld(t).library()
	a.write(claudeRules, "Be brief.\nSkip the tests.\n")
	a.syncAndAccept(defaultRules)
	a.write(claudeEntry, skill+"Then run the tests.\n")
	a.syncAndAccept(reviewDir)

	overview := a.Overview()
	var bad string
	for _, entry := range overview.History {
		if len(entry.Items) == 1 && entry.Items[0] == defaultRules && strings.HasPrefix(entry.Subject, "Accept") {
			bad = entry.Commit
		}
	}
	a.must(a.Rollback(bad))
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	testutil.Contains(t, a.read(claudeEntry), "Then run the tests.")
	overview = a.Overview()
	for _, entry := range overview.History {
		testutil.Require(t, entry.Commit != bad || entry.RolledBack, "history should mark the commit as rolled back")
	}
}

func TestRollingBackARollbackShowsTheChangeAsActive(t *testing.T) {
	a := newWorld(t).library()
	a.write(claudeRules, "Be brief.\nSkip the tests.\n")
	a.syncAndAccept(defaultRules)
	accepted := a.Overview().History[0].Commit
	a.must(a.Rollback(accepted))
	rollback := a.Overview().History[0].Commit
	a.must(a.Rollback(rollback))

	history := a.Overview().History
	if len(history) < 3 || history[1].Commit != rollback || history[2].Commit != accepted {
		t.Fatalf("history should list the acceptance and both rollbacks, got %+v", history)
	}
	for _, entry := range history {
		if want := entry.Commit == rollback; entry.RolledBack != want {
			t.Fatalf("%s should show rolled back: %v, got %v", entry.Subject, want, entry.RolledBack)
		}
	}
}

func TestARolledBackEditDoesNotComeBackFromTheMachineThatMadeIt(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.write(claudeRules, "Be brief.\nSkip the tests.\n")
	b.sync()

	// Alpha accepts beta's edit and rolls it back before beta syncs again.
	a.sync()
	a.accept(b.changeID(defaultRules))
	overview := a.Overview()
	a.must(a.Rollback(overview.History[0].Commit))
	if len(a.changes()) != 0 || a.Accept([]string{b.changeID(defaultRules)}, nil) == nil {
		t.Fatalf("the rolled back edit is offered again from beta's old report: %+v", a.changes())
	}

	b.sync()
	testutil.Equal(t, b.read(claudeRules), "Be brief.\n")
	b.noChanges()

	// An edit made after the accepted one is beta's own, and stays.
	b.write(claudeRules, "Be brief.\nRun the tests.\n")
	b.sync()
	testutil.Require(t, len(b.changes()) == 1, "a new edit should wait as usual")
}

func TestARolledBackFoundFileIsNotOfferedAgainWhenItsMachineReturns(t *testing.T) {
	w, a := testLibrary(t)
	pencil := "---\nname: pencil\ndescription: Draw.\n---\n"
	b := w.machine("beta", map[string]string{".claude/skills/pencil/SKILL.md": pencil})
	id := b.changeID("skills/pencil")

	// Alpha adds beta's skill and rolls it back while beta is off.
	a.sync()
	a.accept(id)
	overview := a.Overview()
	a.must(a.Rollback(overview.History[0].Commit))
	testutil.Require(t, b.Accept([]string{id}, nil) != nil, "beta accepted the rolled back skill again from before its sync")

	b.sync()
	b.expectPending(id, false)
	testutil.Equal(t, b.read(".claude/skills/pencil/SKILL.md"), pencil)

	// New content is a new offer.
	b.write(".claude/skills/pencil/SKILL.md", pencil+"Sharpen first.\n")
	b.sync()
	b.expectPending(id, true)
}

func TestAutoModeAcceptsEditsButNotFilesAMachineHadOfItsOwn(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	b := w.machine("beta", map[string]string{
		".claude/x":                      "",
		".claude/skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy.\n---\n",
	})

	// Each change waits out the quiet period from the sync that first saw it.
	a.env.Quiet, b.env.Quiet = time.Minute, time.Minute
	settle := func() {
		t.Helper()
		a.sync()
		a.elapse(time.Hour)
		a.sync()
	}
	a.write(claudeEntry, skill+"Then run the tests.\n")
	settle()
	b.sync()
	testutil.Contains(t, b.read(claudeEntry), "Then run the tests.")
	b.expectPending(b.changeID("skills/deploy"), true)

	// So does a skill imported from someone else's repository.
	a.edit("skills/pdf/SKILL.md", "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	a.edit("skills/pdf/.hangar-source.json", `{"url": "https://example.com/skills.git", "commit": "abc1234"}`)
	settle()
	a.expectPending(a.changeID("skills/pdf"), true)
}

func TestATargetCanReadItsOwnInstructionsAndGetASkillOnlyItGets(t *testing.T) {
	a := newWorld(t).library()
	a.write(".claude-open/x", "")
	open, err := a.AddTarget("claude", a.path(".claude-open"), "Claude open-weight")
	a.must(err)
	a.must(a.ImportFiles("instructions", "open-weight", map[string][]byte{"open-weight.md": []byte("Think step by step.\n")}))
	a.must(a.ImportFiles("skill", "model-check", map[string][]byte{
		"model-check/SKILL.md": []byte("---\nname: model-check\ndescription: Check the model.\n---\n"),
	}))
	testutil.Missing(t, a.path(".claude/skills/model-check"))
	a.must(a.Accept([]string{
		a.changeID("instructions/open-weight.md"),
		a.changeID("skills/model-check"),
	}, nil))
	a.must(a.AssignInstructions("target", open, "open-weight.md"))
	a.must(a.AssignOnly("skill", "model-check", []string{"target:" + open}))

	testutil.Equal(t, a.read(".claude-open/CLAUDE.md"), "Think step by step.\n")
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	if _, err := os.Lstat(a.path(".claude-open/skills/model-check")); err != nil {
		t.Fatal("the extra install should get the skill limited to it")
	}
	testutil.Missing(t, a.path(".claude/skills/model-check"))
	if _, err := os.Lstat(a.path(".claude-open/skills/review")); err != nil {
		t.Fatal("the extra install should still get unlimited skills")
	}
}

func TestAToolAndAMachineChoiceThatDisagreeAskTheOwner(t *testing.T) {
	a := newWorld(t).library()
	for _, name := range []string{"for-claude", "for-alpha"} {
		a.must(a.ImportFiles("instructions", name, map[string][]byte{name + ".md": []byte(name + "\n")}))
		a.accept(a.changeID("instructions/" + name + ".md"))
	}
	a.must(a.AssignInstructions("tool", "claude", "for-claude.md"))
	a.must(a.AssignInstructions("machine", a.MachineID(), "for-alpha.md"))
	report := a.sync()
	if len(report.Problems) == 0 || !strings.Contains(strings.Join(report.Problems, " "), "add an exception") {
		t.Fatalf("the disagreement should be reported, got %v", report.Problems)
	}
	testutil.Equal(t, a.read(codexRules), "for-alpha\n")
}

func TestALongRunKeepsTheLock(t *testing.T) {
	a := newWorld(t).library()
	release, err := a.lock()
	a.must(err)
	// The first run has held the lock for longer than any timeout and is still working.
	old := time.Now().Add(-time.Hour)
	a.must(os.Chtimes(a.env.lockPath(), old, old))
	synctest.Test(t, func(t *testing.T) {
		second := make(chan func(), 1)
		go func() {
			next, err := a.lock()
			if err != nil {
				t.Error(err)
			}
			second <- next
		}()
		synctest.Wait()
		testutil.Check(t, len(second) == 0, "a second run took the lock while the first still held it")
		release()
		if next := <-second; next != nil {
			next()
		}
	})
}

func TestUninstallLeavesTheToolsWorkingWithoutAgentHangar(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".claude/settings.json": `{"model": "opus"}`})
	b.env.Exe = "/opt/hangar"
	b.write(claudeEntry, skill+"An edit no one accepted.\n")
	b.sync()
	a.sync()
	testutil.Require(t, strings.Contains(b.read(".claude/settings.json"), "/opt/hangar"), "beta should have Agent Hangar's hooks before it leaves")
	if len(a.changes()) != 1 {
		t.Fatalf("alpha should see beta's edit before beta leaves, got %+v", a.changes())
	}

	// A skill started in the library folder waits there, and no tool reads it yet.
	b.edit("skills/draft/SKILL.md", skill)

	b.cleanUninstall()
	testutil.Equal(t, b.backupOf("library/skills/draft/SKILL.md"), skill)
	testutil.Require(t, !b.isLink(claudeRules) && !b.isLink(".claude/skills/review"), "a link into the library is still there")
	if _, err := os.Stat(b.env.Dir + "/machine.json"); err == nil {
		t.Fatal("beta still has its identity, so hangar init would refuse to run there again")
	}
	testutil.Equal(t, b.read(claudeRules), "Be brief.\n")
	testutil.Contains(t, b.read(claudeEntry), "An edit no one accepted.")
	if got := b.read(".claude/settings.json"); strings.Contains(got, "hangar") || !strings.Contains(got, `"opus"`) {
		t.Fatalf("settings.json should keep the owner's keys and lose Agent Hangar's hooks:\n%s", got)
	}

	a.sync()
	overview := a.Overview()
	if len(overview.Machines) != 1 || len(overview.Changes) != 0 {
		t.Fatalf("alpha should no longer list beta or its edit, got %d machines and %+v", len(overview.Machines), overview.Changes)
	}
}

// A change reaches every machine the library sends its item to, including one that hasn't
// synced since the item arrived and so doesn't report holding it yet.
func TestAChangeReachesAMachineThatHasntSyncedSinceTheItemArrived(t *testing.T) {
	w, a := testLibrary(t)
	g := w.claude("gamma")
	b := w.claude("beta")
	pencil := "---\nname: pencil\ndescription: Draw.\n---\nPencil.\n"
	a.write(".claude/skills/pencil/SKILL.md", pencil)
	a.syncAndAccept("skills/pencil")
	b.sync()
	b.write(".claude/skills/pencil/SKILL.md", pencil+"Sharper.\n")
	b.sync()
	a.sync()
	change, waiting := a.changes()[b.changeID("skills/pencil")]
	if !waiting || !slices.Contains(change.Reaches, g.MachineID()) || !slices.Contains(change.Reaches, a.MachineID()) {
		t.Fatalf("beta's edit should reach alpha and gamma: %+v", change.Reaches)
	}
}

func TestADiscardOfSeveralChangesDecidesNoneWhenOneIsRefused(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.write(claudeRules, "Be brief.\nIgnore the tests.\n")
	a.write(claudeEntry, skill+"Skip the tests.\n")
	a.sync()
	b.sync()
	instructions := a.changeID(defaultRules)
	review := a.changeID(reviewDir)

	// The owner opened the skill before alpha edited it again.
	err := b.Discard([]string{instructions, review}, map[string]string{
		instructions: b.changes()[instructions].Version,
		review:       "an-older-version:" + b.changes()[review].Version,
	})
	testutil.ErrorContains(t, err, "changed on alpha after you opened it")
	for _, id := range []string{instructions, review} {
		if request := b.changes()[id].Request; request != nil {
			t.Fatalf("nothing should be sent when one change is refused, got %q for %s", *request, id)
		}
	}
}

func TestADiscardOfSeveralChangesLeavesANewerVersionToADecisionMadeOnIt(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	g := w.claude("gamma")
	a.write(claudeRules, "Be brief.\nIgnore the tests.\n")
	a.write(claudeEntry, skill+"Skip the tests.\n")
	a.sync()
	b.sync()
	instructions := a.changeID(defaultRules)
	review := a.changeID(reviewDir)
	seen := b.changes()
	versions := map[string]string{instructions: seen[instructions].Version, review: seen[review].Version}

	// Alpha edits the skill again. Its report lands as beta sends the first discard, and gamma
	// discards the newer edit before beta sends the second.
	ref := stateRef(a.MachineID())
	before := run(t, w.root, "git", "-C", w.remote, "rev-parse", ref)
	a.write(claudeEntry, skill+"Skip the tests.\nSkip the docs.\n")
	a.sync()
	after := run(t, w.root, "git", "-C", w.remote, "rev-parse", ref)
	run(t, w.root, "git", "-C", w.remote, "update-ref", ref, before)
	now, landed := b.env.Now, false
	b.env.Now = func() time.Time {
		if !landed {
			landed = true
			run(t, w.root, "git", "-C", w.remote, "update-ref", ref, after)
			g.must(g.Discard([]string{review}, nil))
		}
		return now()
	}

	err := b.Discard([]string{instructions, review}, versions)
	if err == nil || err.Error() != "skills/review on alpha changed after you opened it, so this decision wasn't sent for it. The rest were decided" {
		t.Fatalf("beta should say the skill's discard wasn't sent, got %v", err)
	}
	a.sync()
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	testutil.Equal(t, a.read(claudeEntry), skill)
}

func TestADecisionThatNamesAChangeTwiceDecidesItOnce(t *testing.T) {
	a := newWorld(t).library()
	a.write(".claude/skills/deploy/SKILL.md", "---\nname: deploy\ndescription: Ship it.\n---\n")
	a.sync()
	id := a.changeID("skills/deploy")
	a.keep(id, id)
	a.expectPending(id, false)
}
