package hangar

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func (m *machine) backedUp() map[string]bool {
	m.t.Helper()
	archive, err := zip.OpenReader(filepath.Join(m.env.Dir, "backup.zip"))
	if err != nil {
		m.t.Fatal(err)
	}
	defer archive.Close()
	names := map[string]bool{}
	for _, file := range archive.File {
		names[file.Name] = true
	}
	return names
}

func (m *machine) setUp() bool {
	_, err := os.Stat(filepath.Join(m.env.Dir, "machine.json"))
	return err == nil
}

func TestUninstallRecoversAnEditorSaveWhileStopping(t *testing.T) {
	for _, kind := range []string{"interrupted", "finished"} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			root, err := os.OpenRoot(b.Folder())
			b.must(err)
			old, err := root.OpenFile(filepath.FromSlash("skills/review/SKILL.md"), os.O_WRONLY|os.O_APPEND, 0)
			b.must(root.Close())
			b.must(err)
			defer old.Close()
			acceptEdit(a, skill+"Incoming.\n")
			if kind == "finished" {
				b.sync()
			} else {
				stopAt(t, b, "refs/heads/main")
			}

			const save = "Saved while stopping.\n"
			const draft = skill + save
			stop := func() error {
				_, err := old.WriteString(save)
				return errors.Join(err, old.Close())
			}
			interrupted := errors.New("cleanup interrupted")
			problems, err := b.UninstallWith(false, stop, func() (func(), error) {
				return nil, interrupted
			})
			if !errors.Is(err, interrupted) || len(problems) != 0 {
				t.Fatalf("expected an interruption after removing the clone, got %v %v", problems, err)
			}
			for _, path := range []string{b.Folder(), b.movePath()} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("%s should be gone before cleanup, got %v", path, err)
				}
			}
			if b.read(".claude/skills/review/SKILL.md") != draft || !b.backupHolds(draft) {
				t.Error("the last editor save should be in both the tool and the backup")
			}
			if problems, err := b.Uninstall(false); err != nil || len(problems) != 0 || b.setUp() {
				t.Fatalf("couldn't retry cleanup: %v %v", problems, err)
			}
		})
	}
}

func TestUninstallCanFinishOnThisMachineWhenTheRepositoryIsGone(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	if err := os.RemoveAll(w.remote); err != nil {
		t.Fatal(err)
	}
	problems, err := a.Uninstall(false)
	if !errors.Is(err, ErrUnreachable) || len(problems) != 0 {
		t.Fatalf("uninstall should stop at the missing repository, got %v %v", problems, err)
	}
	if !a.setUp() {
		t.Fatal("a stopped uninstall removed the machine's identity, so it can't be run again")
	}
	problems, err = a.Uninstall(true)
	if err != nil || len(problems) != 0 {
		t.Fatalf("uninstall on this machine only: %v %v", err, problems)
	}
	if a.setUp() || a.isLink(".claude/CLAUDE.md") || a.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("uninstall on this machine only should leave the tools working without Agent Hangar")
	}
	if _, err := os.Stat(filepath.Join(a.KeptFolder(), ".git")); err != nil {
		t.Fatal("with the repository gone, the clone may be the only copy of the library, and it wasn't kept")
	}
	if _, err := os.Stat(a.env.libraryDir()); err == nil {
		t.Fatal("the kept clone is still where a later hangar init replaces it")
	}
}

func TestUninstallBacksUpFilesGitIgnoresInTheLibraryFolder(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, filepath.Join(a.Folder(), ".gitignore"), "*.local\n")
	write(t, filepath.Join(a.Folder(), "instructions", "notes.local"), "Only copy of my notes.\n")
	write(t, filepath.Join(a.Folder(), "node_modules", "left-pad", "index.js"), "clutter\n")
	exclude := filepath.Join(a.Folder(), ".git", "info", "exclude")
	data, err := os.ReadFile(exclude)
	if err != nil {
		t.Fatal(err)
	}
	write(t, exclude, string(data)+"private.md\n")
	write(t, filepath.Join(a.Folder(), "private.md"), "Kept out by the owner's own exclude rule.\n")
	if problems, err := a.Uninstall(false); err != nil || len(problems) != 0 {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	saved := a.backedUp()
	if !saved["library/instructions/notes.local"] {
		t.Fatalf("a file the library's .gitignore hides was deleted without a backup: %v", saved)
	}
	if !saved["library/private.md"] {
		t.Fatalf("a file the owner excluded in the clone was deleted without a backup: %v", saved)
	}
	if saved["library/node_modules/left-pad/index.js"] {
		t.Fatal("clutter Agent Hangar excludes itself shouldn't fill the backup")
	}
}

func TestUninstallKeepsALibraryFolderThatHoldsAStashOrAStagedVersion(t *testing.T) {
	for _, keep := range [][]string{{"add", "notes.txt"}, {"stash", "push", "--include-untracked"}} {
		t.Run(keep[0], func(t *testing.T) { uninstallKeeps(t, keep) })
	}
}

// uninstallKeeps writes a first draft in the clone, hides it from the files on disk with git,
// then checks that uninstall keeps it.
func uninstallKeeps(t *testing.T, hide []string) {
	w := newWorld(t)
	a := w.library()
	notes := filepath.Join(a.Folder(), "notes.txt")
	write(t, notes, "First draft.\n")
	run(t, a.Folder(), "git", append([]string{"-c", "user.name=Alpha", "-c", "user.email=alpha@example.net"}, hide...)...)
	where := "stash@{0}^3:notes.txt"
	if hide[0] == "add" {
		write(t, notes, "Second draft.\n")
		where = ":notes.txt"
	}
	if problems, err := a.Uninstall(false); err != nil || len(problems) != 0 || a.setUp() {
		t.Fatalf("uninstall: %v %v", err, problems)
	}
	if _, err := os.Stat(a.KeptFolder()); err != nil {
		t.Fatalf("git %s: the library folder wasn't kept, so the first draft is gone", hide[0])
	}
	if found := run(t, a.KeptFolder(), "git", "show", where); found != "First draft." {
		t.Fatalf("git %s: the kept folder doesn't hold the first draft, got %q", hide[0], found)
	}
}

func TestUninstallStopsBeforeChangingToolsWhenLocalJSONIsUnreadable(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	extra := filepath.Join(a.home, "work-claude")
	if err := os.MkdirAll(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddTarget("claude", extra, "Work"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if !a.isLink("work-claude/CLAUDE.md") {
		t.Fatal("the added folder should read the library's instructions")
	}
	path := filepath.Join(a.env.Dir, "local.json")
	write(t, path, "{")
	if _, err := a.Sync(); err == nil {
		t.Error("sync ignored a broken local.json")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Errorf("sync replaced the broken local.json: %s %v", data, err)
	}
	stop := func() error {
		t.Fatal("uninstall stopped the background program without a readable local.json")
		return nil
	}
	if _, err := a.UninstallWith(false, stop, nil); err == nil {
		t.Error("uninstall missed the unreadable local.json")
	}
	a.must(os.Remove(path))
	if _, err := a.Sync(); err == nil {
		t.Error("sync forgot the added folder when local.json went missing")
	}
	if _, err := a.UninstallWith(false, stop, nil); err == nil {
		t.Fatal("uninstall went ahead without knowing every folder it links into")
	}
	if !a.setUp() || !a.isLink(".claude/CLAUDE.md") || a.read("work-claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("uninstall changed things before it stopped")
	}
}
