package hangar

import (
	"archive/zip"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/manifest"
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
	if runtime.GOOS == "windows" {
		if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skip("this Windows account can't create symlinks")
		}
	}
	root := t.TempDir()
	w := &world{t: t, root: root, remote: filepath.Join(root, "remote.git")}
	run(t, root, "git", "init", "--quiet", "--bare", "--initial-branch=main", w.remote)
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
	home := filepath.Join(w.root, name, "home")
	for path, content := range files {
		write(w.t, filepath.Join(home, path), content)
	}
	env := Env{
		Home: home, Dir: filepath.Join(w.root, name, "hangar"), Host: name + ".example.net", OS: runtime.GOOS,
		Version: "test", Now: func() time.Time { return time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) },
	}
	d, err := Init(env, w.remote, "")
	if err != nil {
		w.t.Fatalf("init %s: %v", name, err)
	}
	m := &machine{Hangar: d, t: w.t, home: home}
	m.sync()
	return m
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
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

const skill = "---\nname: review\ndescription: Review a change.\n---\n\nRead the diff first.\n"

// library starts alpha with one accepted instructions file and one accepted skill.
// TestExistingFilesAreOfferedNotTaken covers creating the same library through Accept.
func (w *world) library() *machine {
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
	return w.machine("alpha", map[string]string{
		".claude/CLAUDE.md":              "Be brief.\n",
		".claude/skills/review/SKILL.md": skill,
		".codex/placeholder":             "",
	})
}

func TestExistingFilesAreOfferedNotTaken(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{
		".claude/CLAUDE.md":              "Be brief.\n",
		".claude/skills/review/SKILL.md": skill,
	})
	changes := a.changes()
	found, offered := changes[ChangeID(a.MachineID(), "skills/review")]
	if !offered || found.Origin != "found" || found.InLibrary {
		t.Fatalf("the machine's own skill should be offered as found and new, got %+v", changes)
	}
	if a.isLink(".claude/skills/review") || a.isLink(".claude/CLAUDE.md") {
		t.Fatal("setup replaced the machine's own files before the owner decided")
	}

	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md"), ChangeID(a.MachineID(), "skills/review")}, nil))
	if !a.isLink(".claude/skills/review") || !a.isLink(".claude/CLAUDE.md") {
		t.Fatal("accepted files should now be links into the library")
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("content changed on accept: %q", got)
	}
	if len(a.changes()) != 0 {
		t.Fatalf("nothing should wait after accepting, got %+v", a.changes())
	}
}

func TestAnEditWaitsUntilAcceptedThenReachesEveryMachine(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	if got := b.read(".codex/AGENTS.md"); got != "Be brief.\n" {
		t.Fatalf("a new machine should get the library's instructions, got %q", got)
	}
	if got := b.read(".codex/skills/review/SKILL.md"); got != skill {
		t.Fatalf("a new machine should get the library's skill in every tool, got %q", got)
	}

	// An agent on alpha edits the skill in place, through the link.
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Then run the tests.\n")
	a.sync()
	b.sync()
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill {
		t.Fatal("the edit reached another machine before it was accepted")
	}
	id := ChangeID(a.MachineID(), "skills/review")
	change, waiting := b.changes()[id]
	if !waiting || change.Origin != "edit" || len(change.Reaches) != 1 || change.Reaches[0] != b.MachineID() {
		t.Fatalf("beta's dashboard should show alpha's edit and that it reaches beta, got %+v", change)
	}
	if len(change.LiveOn) != 2 {
		t.Fatalf("the edit is live in both tools on alpha, got %v", change.LiveOn)
	}
	diff, err := b.ChangeDiff(id, change.Version)
	if err != nil || len(diff.Files) != 1 || !strings.Contains(diff.Files[0].Patch, "+Then run the tests.") {
		t.Fatalf("beta should see the diff: %v %+v", err, diff)
	}

	// The owner accepts it on beta, a machine that didn't make the edit.
	b.must(b.Accept([]string{id}, map[string]string{id: change.Version}))
	a.sync()
	for _, m := range []*machine{a, b} {
		if got := m.read(".codex/skills/review/SKILL.md"); !strings.Contains(got, "Then run the tests.") {
			t.Fatalf("%s doesn't have the accepted edit: %q", m.Name(), got)
		}
		if len(m.changes()) != 0 {
			t.Fatalf("nothing should wait on %s once the edit is accepted, got %+v", m.Name(), m.changes())
		}
	}
}

func TestAcceptRefusesContentTheOwnerDidNotSee(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"First version.\n")
	a.sync()
	b.sync()
	id := ChangeID(a.MachineID(), "skills/review")

	seen := b.changes()[id].Version

	// The agent edits again after the owner opened the diff.
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Second version.\n")
	a.sync()
	if err := b.Accept([]string{id}, map[string]string{id: seen}); err == nil {
		t.Fatal("accept went through on content the owner never looked at")
	}
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill {
		t.Fatalf("a refused accept changed beta: %q", got)
	}

	// Looking again gives the new version, and that one is accepted.
	b.sync()
	if _, err := b.ChangeDiff(id, seen); err == nil {
		t.Fatal("the diff for the old version showed the new content")
	}
	b.must(b.Accept([]string{id}, map[string]string{id: b.changes()[id].Version}))
	if got := b.read(".claude/skills/review/SKILL.md"); !strings.Contains(got, "Second version.") {
		t.Fatalf("beta didn't get the accepted edit: %q", got)
	}
}

func TestDiscardFromAnotherMachineRestoresAndBacksUp(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nIgnore the tests.\n")
	a.sync()
	b.sync()
	id := ChangeID(a.MachineID(), "instructions/default.md")

	b.must(b.Discard([]string{id}, nil))
	if request := b.changes()[id].Request; request == nil || *request != "discard" {
		t.Fatalf("beta should show the discard as sent, got %+v", b.changes()[id])
	}
	a.sync()
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("alpha should be back on the accepted version, got %q", got)
	}
	archive, err := zip.OpenReader(filepath.Join(w.root, "alpha", "hangar", "backup.zip"))
	if err != nil {
		t.Fatalf("the discarded edit should be in the backup: %v", err)
	}
	archive.Close()
	b.sync()
	if len(b.changes()) != 0 {
		t.Fatalf("nothing should wait after the discard ran, got %+v", b.changes())
	}
}

func TestDiscardRemovesAStagedNewFile(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	// The second name matches the first as a git pattern, and must be left alone.
	for _, name := range []string{"draft[1].md", "draft1.md"} {
		write(t, filepath.Join(a.Folder(), "instructions", name), "A new draft.\n")
		run(t, a.Folder(), "git", "add", "--", "instructions/"+name)
	}
	a.sync()
	id := ChangeID(a.MachineID(), "instructions/draft[1].md")
	a.must(a.Discard([]string{id}, nil))
	if _, waiting := a.changes()[id]; waiting {
		t.Fatal("the discarded file still waits")
	}
	if _, err := os.Stat(filepath.Join(a.Folder(), "instructions", "draft[1].md")); err == nil {
		t.Fatal("the discarded file is still in the library clone")
	}
	if _, waiting := a.changes()[ChangeID(a.MachineID(), "instructions/draft1.md")]; !waiting {
		t.Fatal("discarding one file removed another")
	}
}

func TestAMachinesOwnVersionIsNeverOverwritten(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{".claude/skills/review/SKILL.md": mine})
	id := ChangeID(b.MachineID(), "skills/review")
	change, offered := b.changes()[id]
	if !offered || change.Origin != "found" || !change.InLibrary {
		t.Fatalf("beta's own version should be offered against the library's, got %+v", b.changes())
	}
	if got := b.read(".claude/skills/review/SKILL.md"); got != mine {
		t.Fatal("beta's own version was overwritten")
	}

	b.must(b.KeepLocal([]string{id}, nil))
	if len(b.changes()) != 0 || b.read(".claude/skills/review/SKILL.md") != mine {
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
	a.must(a.OfferAgain(b.MachineID(), "skills/review"))
	if got := offeredOn(b); !slices.Equal(got, []string{"skills/review"}) {
		t.Fatalf("the offer should show as sent until beta runs it, got %v", got)
	}
	b.sync()
	if _, offered := b.changes()[id]; !offered {
		t.Fatal("offering it again should bring the choice back")
	}
	a.sync()
	if got := offeredOn(b); len(got) != 0 {
		t.Fatalf("the offer should stop showing as sent once beta ran it, got %v", got)
	}
}

func TestAKeptSkillStaysTheMachinesOwnWhenTheLibraryCatchesUp(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	mine := strings.Replace(skill, "Read the diff first.", "Read the tests first.", 1)
	b := w.machine("beta", map[string]string{".claude/skills/review/SKILL.md": mine})
	a.sync()
	a.must(a.KeepLocal([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	b.sync()

	// The library takes the same text from alpha, then moves on.
	for _, text := range []string{mine, mine + "A later library edit.\n"} {
		write(t, a.path(".claude/skills/review/SKILL.md"), text)
		a.sync()
		a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))
		b.sync()
	}
	if b.isLink(".claude/skills/review") {
		t.Fatal("beta's kept skill became a link into the library")
	}
	if got := b.read(".claude/skills/review/SKILL.md"); got != mine {
		t.Fatalf("beta's kept skill changed: %q", got)
	}
}

func TestAMachinesOwnInstructionsCanJoinTheLibraryAsASeparateFile(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".gemini/GEMINI.md": "Use the Neon model.\n"})
	offer := []string{ChangeID(b.MachineID(), "instructions/default.md")}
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
	if len(b.changes()) != 0 {
		t.Fatalf("nothing should wait any more, got %+v", b.changes())
	}
	a.sync()
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("the library's default changed for alpha: %q", got)
	}
	overview := a.Overview()
	if len(overview.Library.Instructions) != 2 {
		t.Fatalf("the library should hold both files, got %+v", overview.Library.Instructions)
	}
}

func TestUsingTheLibrarysVersionBacksUpTheMachinesOwn(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{".claude/CLAUDE.md": "Be thorough.\n"})
	b.must(b.Discard([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	if !b.isLink(".claude/CLAUDE.md") || b.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("beta should now read the library's instructions")
	}
	archive, err := zip.OpenReader(filepath.Join(w.root, "beta", "hangar", "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != ".claude/CLAUDE.md" {
		t.Fatalf("the machine's own file should be the one backup entry, got %v", archive.File)
	}
}

func TestSomethingThatLooksLikeASecretNeverLeavesTheMachine(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	key := "sk-ant-" + strings.Repeat("a1B2", 10)
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"token: "+key+"\n")
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	if change := a.changes()[id]; !change.Held {
		t.Fatalf("the change should be held, got %+v", change)
	}
	mustNotBeUploaded := func() {
		t.Helper()
		refs := run(t, w.remote, "git", "for-each-ref", "--format=%(refname)")
		for _, ref := range strings.Fields(refs) {
			if out, _ := exec.Command("git", "-C", w.remote, "grep", "-c", key, ref).CombinedOutput(); strings.TrimSpace(string(out)) != "" {
				t.Fatalf("the key reached the repository in %s: %s", ref, out)
			}
		}
	}
	mustNotBeUploaded()
	if err := a.Accept([]string{id}, nil); err == nil {
		t.Fatal("a held change was accepted")
	}

	// A file too large for the first look is still read before anything is uploaded.
	write(t, a.path(".claude/skills/review/SKILL.md"), skill)
	// Empty files and duplicate blob IDs ahead of it share the same Git batch.
	for _, name := range []string{"a.txt", "b.txt"} {
		write(t, a.path(".claude/skills/review/"+name), "")
	}
	padding := strings.Repeat(strings.Repeat("x", 99)+"\n", 3<<20/100)
	write(t, a.path(".claude/skills/review/notes.txt"), padding+"token: "+key+"\n")
	a.sync()
	if change := a.changes()[id]; !change.Held {
		t.Fatalf("a secret in a large file should hold the change, got %+v", change)
	}
	mustNotBeUploaded()
}

func TestAnEditMadeBeforeTheLibraryChangedIsMarkedStale(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nFrom alpha.\n")
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nFrom beta.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	b.sync()

	if got := b.read(".claude/CLAUDE.md"); got != "Be brief.\nFrom beta.\n" {
		t.Fatalf("beta's edit should survive the library moving on, got %q", got)
	}
	change := b.changes()[ChangeID(b.MachineID(), "instructions/default.md")]
	if !change.Stale {
		t.Fatalf("beta's edit should be marked stale, got %+v", change)
	}
}

func TestRollbackUndoesOneChangeAndKeepsLaterOnes(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nSkip the tests.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Then run the tests.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	overview := a.Overview()
	var bad string
	for _, entry := range overview.History {
		if len(entry.Items) == 1 && entry.Items[0] == "instructions/default.md" && strings.HasPrefix(entry.Subject, "Accept") {
			bad = entry.Commit
		}
	}
	a.must(a.Rollback(bad))
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("the rolled back edit is still there: %q", got)
	}
	if got := a.read(".claude/skills/review/SKILL.md"); !strings.Contains(got, "Then run the tests.") {
		t.Fatal("rolling back one change undid a later one")
	}
	overview = a.Overview()
	for _, entry := range overview.History {
		if entry.Commit == bad && !entry.RolledBack {
			t.Fatal("history should mark the commit as rolled back")
		}
	}
}

func TestRollingBackARollbackShowsTheChangeAsActive(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nSkip the tests.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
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
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nSkip the tests.\n")
	b.sync()

	// Alpha accepts beta's edit and rolls it back before beta syncs again.
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil))
	overview := a.Overview()
	a.must(a.Rollback(overview.History[0].Commit))
	if len(a.changes()) != 0 || a.Accept([]string{ChangeID(b.MachineID(), "instructions/default.md")}, nil) == nil {
		t.Fatalf("the rolled back edit is offered again from beta's old report: %+v", a.changes())
	}

	b.sync()
	if got := b.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("beta still runs the rolled back edit: %q", got)
	}
	if len(b.changes()) != 0 {
		t.Fatalf("the rolled back edit waits again: %+v", b.changes())
	}

	// An edit made after the accepted one is beta's own, and stays.
	write(t, b.path(".claude/CLAUDE.md"), "Be brief.\nRun the tests.\n")
	b.sync()
	if len(b.changes()) != 1 {
		t.Fatal("a new edit should wait as usual")
	}
}

func TestARolledBackFoundFileIsNotOfferedAgainWhenItsMachineReturns(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	pencil := "---\nname: pencil\ndescription: Draw.\n---\n"
	b := w.machine("beta", map[string]string{".claude/skills/pencil/SKILL.md": pencil})
	id := ChangeID(b.MachineID(), "skills/pencil")

	// Alpha adds beta's skill and rolls it back while beta is off.
	a.sync()
	a.must(a.Accept([]string{id}, nil))
	overview := a.Overview()
	a.must(a.Rollback(overview.History[0].Commit))
	if b.Accept([]string{id}, nil) == nil {
		t.Fatal("beta accepted the rolled back skill again from before its sync")
	}

	b.sync()
	if _, waiting := b.changes()[id]; waiting {
		t.Fatal("the rolled back skill is offered again")
	}
	if got := b.read(".claude/skills/pencil/SKILL.md"); got != pencil {
		t.Fatalf("beta's own skill changed: %q", got)
	}

	// New content is a new offer.
	write(t, b.path(".claude/skills/pencil/SKILL.md"), pencil+"Sharpen first.\n")
	b.sync()
	if _, waiting := b.changes()[id]; !waiting {
		t.Fatal("a changed skill should be offered again")
	}
}

func TestAutoModeAcceptsEditsButNotFilesAMachineHadOfItsOwn(t *testing.T) {
	w := newWorld(t)
	a := w.library()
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
		later := a.env.Now().Add(time.Hour)
		a.env.Now = func() time.Time { return later }
		a.sync()
	}
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Then run the tests.\n")
	settle()
	b.sync()
	if got := b.read(".claude/skills/review/SKILL.md"); !strings.Contains(got, "Then run the tests.") {
		t.Fatal("auto mode should have accepted the edit and sent it to beta")
	}
	if _, waiting := b.changes()[ChangeID(b.MachineID(), "skills/deploy")]; !waiting {
		t.Fatal("a skill beta had of its own should still wait for a person in auto mode")
	}

	// So does a skill imported from someone else's repository.
	write(t, filepath.Join(a.Folder(), "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	write(t, filepath.Join(a.Folder(), "skills", "pdf", ".hangar-source.json"), `{"url": "https://example.com/skills.git", "commit": "abc1234"}`)
	settle()
	if _, waiting := a.changes()[ChangeID(a.MachineID(), "skills/pdf")]; !waiting {
		t.Fatal("an imported skill should wait for a person in auto mode")
	}
}

func TestATargetCanReadItsOwnInstructionsAndGetASkillOnlyItGets(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude-open/x"), "")
	open, err := a.AddTarget("claude", a.path(".claude-open"), "Claude open-weight")
	a.must(err)
	a.must(a.ImportFiles("instructions", "open-weight", map[string][]byte{"open-weight.md": []byte("Think step by step.\n")}))
	a.must(a.ImportFiles("skill", "model-check", map[string][]byte{
		"model-check/SKILL.md": []byte("---\nname: model-check\ndescription: Check the model.\n---\n"),
	}))
	if _, err := os.Lstat(a.path(".claude/skills/model-check")); err == nil {
		t.Fatal("an imported skill was linked into a tool before it was accepted")
	}
	a.must(a.Accept([]string{
		ChangeID(a.MachineID(), "instructions/open-weight.md"),
		ChangeID(a.MachineID(), "skills/model-check"),
	}, nil))
	a.must(a.AssignInstructions("target", open, "open-weight.md"))
	a.must(a.AssignOnly("skill", "model-check", []string{"target:" + open}))

	if got := a.read(".claude-open/CLAUDE.md"); got != "Think step by step.\n" {
		t.Fatalf("the extra install should read its own instructions, got %q", got)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("the standard install should keep the default, got %q", got)
	}
	if _, err := os.Lstat(a.path(".claude-open/skills/model-check")); err != nil {
		t.Fatal("the extra install should get the skill limited to it")
	}
	if _, err := os.Lstat(a.path(".claude/skills/model-check")); err == nil {
		t.Fatal("the standard install got a skill limited to another target")
	}
	if _, err := os.Lstat(a.path(".claude-open/skills/review")); err != nil {
		t.Fatal("the extra install should still get unlimited skills")
	}
}

func TestAToolAndAMachineChoiceThatDisagreeAskTheOwner(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	for _, name := range []string{"for-claude", "for-alpha"} {
		a.must(a.ImportFiles("instructions", name, map[string][]byte{name + ".md": []byte(name + "\n")}))
		a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/"+name+".md")}, nil))
	}
	a.must(a.AssignInstructions("tool", "claude", "for-claude.md"))
	a.must(a.AssignInstructions("machine", a.MachineID(), "for-alpha.md"))
	report := a.sync()
	if len(report.Problems) == 0 || !strings.Contains(strings.Join(report.Problems, " "), "add an exception") {
		t.Fatalf("the disagreement should be reported, got %v", report.Problems)
	}
	if got := a.read(".codex/AGENTS.md"); got != "for-alpha\n" {
		t.Fatalf("a target with only one choice should follow it, got %q", got)
	}
}

func TestALongRunKeepsTheLock(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	release, err := a.lock()
	a.must(err)
	// The first run has held the lock for longer than any timeout and is still working.
	old := time.Now().Add(-time.Hour)
	a.must(os.Chtimes(a.env.lockPath(), old, old))
	second := make(chan func())
	go func() {
		next, err := a.lock()
		if err != nil {
			t.Error(err)
		}
		second <- next
	}()
	select {
	case next := <-second:
		next()
		release()
		t.Fatal("a second run took the lock while the first still held it")
	case <-time.After(time.Second):
	}
	release()
	select {
	case next := <-second:
		next()
	case <-time.After(10 * time.Second):
		t.Fatal("the second run didn't get the lock after the first let go")
	}
}

func TestUninstallLeavesTheToolsWorkingWithoutAgentHangar(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/settings.json": `{"model": "opus"}`})
	b.env.Exe = "/opt/hangar"
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"An edit no one accepted.\n")
	b.sync()
	a.sync()
	if !strings.Contains(b.read(".claude/settings.json"), "/opt/hangar") {
		t.Fatal("beta should have Agent Hangar's hooks before it leaves")
	}
	if len(a.changes()) != 1 {
		t.Fatalf("alpha should see beta's edit before beta leaves, got %+v", a.changes())
	}

	// A skill started in the library folder waits there, and no tool reads it yet.
	write(t, filepath.Join(b.Folder(), "skills", "draft", "SKILL.md"), skill)

	problems, err := b.Uninstall(false)
	if err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	archive, err := zip.OpenReader(filepath.Join(b.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	saved := false
	for _, file := range archive.File {
		saved = saved || file.Name == "library/skills/draft/SKILL.md"
	}
	archive.Close()
	if !saved {
		t.Fatal("the skill that waited in the library folder wasn't saved before the folder went")
	}
	if b.isLink(".claude/CLAUDE.md") || b.isLink(".claude/skills/review") {
		t.Fatal("a link into the library is still there")
	}
	if _, err := os.Stat(b.env.Dir + "/machine.json"); err == nil {
		t.Fatal("beta still has its identity, so hangar init would refuse to run there again")
	}
	if _, err := os.Stat(b.env.lockPath()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the uninstall left the lock file: %v", err)
	}
	// A run that opened beta before the uninstall and waited for the lock finds nothing to do.
	if _, err := b.lock(); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("a run after the uninstall should find beta not set up, got %v", err)
	}
	if _, err := os.Stat(b.env.lockPath()); err == nil {
		t.Fatal("the lock file stayed, so Agent Hangar's folder can't be removed")
	}
	if got := b.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("the instructions didn't survive deleting Agent Hangar's folder: %q", got)
	}
	if got := b.read(".claude/skills/review/SKILL.md"); !strings.Contains(got, "An edit no one accepted.") {
		t.Fatalf("the skill should keep the version the tool was reading: %q", got)
	}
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
	w := newWorld(t)
	a := w.library()
	g := w.machine("gamma", map[string]string{".claude/x": ""})
	b := w.machine("beta", map[string]string{".claude/x": ""})
	pencil := "---\nname: pencil\ndescription: Draw.\n---\nPencil.\n"
	write(t, a.path(".claude/skills/pencil/SKILL.md"), pencil)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/pencil")}, nil))
	b.sync()
	write(t, b.path(".claude/skills/pencil/SKILL.md"), pencil+"Sharper.\n")
	b.sync()
	a.sync()
	change, waiting := a.changes()[ChangeID(b.MachineID(), "skills/pencil")]
	if !waiting || !slices.Contains(change.Reaches, g.MachineID()) || !slices.Contains(change.Reaches, a.MachineID()) {
		t.Fatalf("beta's edit should reach alpha and gamma: %+v", change.Reaches)
	}
}

func TestADiscardOfSeveralChangesDecidesNoneWhenOneIsRefused(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nIgnore the tests.\n")
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Skip the tests.\n")
	a.sync()
	b.sync()
	instructions := ChangeID(a.MachineID(), "instructions/default.md")
	review := ChangeID(a.MachineID(), "skills/review")

	// The owner opened the skill before alpha edited it again.
	err := b.Discard([]string{instructions, review}, map[string]string{
		instructions: b.changes()[instructions].Version,
		review:       "an-older-version:" + b.changes()[review].Version,
	})
	if err == nil || !strings.Contains(err.Error(), "changed on alpha after you opened it") {
		t.Fatalf("the discard should be refused for the skill, got %v", err)
	}
	for _, id := range []string{instructions, review} {
		if request := b.changes()[id].Request; request != nil {
			t.Fatalf("nothing should be sent when one change is refused, got %q for %s", *request, id)
		}
	}
}

func TestADiscardOfSeveralChangesLeavesANewerVersionToADecisionMadeOnIt(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	g := w.machine("gamma", map[string]string{".claude/x": ""})
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nIgnore the tests.\n")
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Skip the tests.\n")
	a.sync()
	b.sync()
	instructions := ChangeID(a.MachineID(), "instructions/default.md")
	review := ChangeID(a.MachineID(), "skills/review")
	seen := b.changes()
	versions := map[string]string{instructions: seen[instructions].Version, review: seen[review].Version}

	// Alpha edits the skill again. Its report lands as beta sends the first discard, and gamma
	// discards the newer edit before beta sends the second.
	ref := stateRef(a.MachineID())
	before := run(t, w.root, "git", "-C", w.remote, "rev-parse", ref)
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Skip the tests.\nSkip the docs.\n")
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
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("alpha should discard the instructions edit, got %q", got)
	}
	if got := a.read(".claude/skills/review/SKILL.md"); got != skill {
		t.Fatalf("gamma's discard of the newer skill edit should be carried out, got %q", got)
	}
}

func TestADecisionThatNamesAChangeTwiceDecidesItOnce(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, a.path(".claude/skills/deploy/SKILL.md"), "---\nname: deploy\ndescription: Ship it.\n---\n")
	a.sync()
	id := ChangeID(a.MachineID(), "skills/deploy")
	a.must(a.KeepLocal([]string{id, id}, nil))
	if _, waiting := a.changes()[id]; waiting {
		t.Fatal("the kept skill still waits")
	}
}
