package hangar

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func (m *machine) setUp() bool {
	_, err := os.Stat(filepath.Join(m.env.Dir, "machine.json"))
	return err == nil
}

func TestUninstallRecoversAnEditorSaveWhileStopping(t *testing.T) {
	for _, kind := range []string{"interrupted", "finished"} {
		t.Run(kind, func(t *testing.T) {
			a, b := newWorld(t).pair()
			root, err := os.OpenRoot(b.Folder())
			b.must(err)
			old, err := root.OpenFile(filepath.FromSlash(reviewEntry), os.O_WRONLY|os.O_APPEND, 0)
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
			if b.read(claudeEntry) != draft || !b.backupHolds(draft) {
				t.Error("the last editor save should be in both the tool and the backup")
			}
			if problems, err := b.Uninstall(false); err != nil || len(problems) != 0 || b.setUp() {
				t.Fatalf("couldn't retry cleanup: %v %v", problems, err)
			}
		})
	}
}

func TestUninstallCanFinishOnThisMachineWhenTheRepositoryIsGone(t *testing.T) {
	w, a := testLibrary(t)
	testutil.NoError(t, os.RemoveAll(w.remote))
	problems, err := a.Uninstall(false)
	if !errors.Is(err, ErrUnreachable) || len(problems) != 0 {
		t.Fatalf("uninstall should stop at the missing repository, got %v %v", problems, err)
	}
	testutil.Require(t, a.setUp(), "a stopped uninstall removed the machine's identity, so it can't be run again")
	problems, err = a.Uninstall(true)
	testutil.Require(t, err == nil && len(problems) == 0, "uninstall on this machine only: %v %v", err, problems)
	if a.setUp() || a.isLink(claudeRules) || a.read(claudeRules) != "Be brief.\n" {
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
	a := newWorld(t).library()
	a.edit(".gitignore", "*.local\n")
	a.edit("instructions/notes.local", "Only copy of my notes.\n")
	a.edit("node_modules/left-pad/index.js", "clutter\n")
	exclude := a.libraryPath(".git/info/exclude")
	data, err := os.ReadFile(exclude)
	testutil.NoError(t, err)
	write(t, exclude, string(data)+"private.md\n")
	a.edit("private.md", "Kept out by the owner's own exclude rule.\n")
	a.cleanUninstall()
	saved := a.backupFiles()
	testutil.Equal(t, saved["library/instructions/notes.local"], "Only copy of my notes.\n")
	testutil.Equal(t, saved["library/private.md"], "Kept out by the owner's own exclude rule.\n")
	_, clutter := saved["library/node_modules/left-pad/index.js"]
	testutil.Require(t, !clutter, "clutter Agent Hangar excludes itself shouldn't fill the backup")
}

func TestUninstallKeepsALibraryFolderThatHoldsAStashOrAStagedVersion(t *testing.T) {
	for _, keep := range [][]string{{"add", "notes.txt"}, {"stash", "push", "--include-untracked"}, {"commit", "--quiet", "-m", "Draft"}} {
		t.Run(keep[0], func(t *testing.T) { uninstallKeeps(t, keep) })
	}
}

// uninstallKeeps writes a first draft in the clone, hides it from the files on disk with git,
// then checks that uninstall keeps it.
func uninstallKeeps(t *testing.T, hide []string) {
	a := newWorld(t).library()
	notes := filepath.Join(a.Folder(), "notes.txt")
	write(t, notes, "First draft.\n")
	if hide[0] == "commit" {
		run(t, a.Folder(), "git", "add", "notes.txt")
	}
	run(t, a.Folder(), "git", append([]string{"-c", "user.name=Alpha", "-c", "user.email=alpha@example.net"}, hide...)...)
	where := "stash@{0}^3:notes.txt"
	switch hide[0] {
	case "add":
		write(t, notes, "Second draft.\n")
		where = ":notes.txt"
	case "commit":
		where = "HEAD:notes.txt"
	}
	a.cleanUninstall()
	if _, err := os.Stat(a.KeptFolder()); err != nil {
		t.Fatalf("git %s: the library folder wasn't kept, so the first draft is gone", hide[0])
	}
	testutil.Equal(t, run(t, a.KeptFolder(), "git", "show", where), "First draft.")
}

func TestUninstallStopsBeforeChangingToolsWhenLocalJSONIsUnreadable(t *testing.T) {
	a := newWorld(t).library()
	extra := filepath.Join(a.home, "work-claude")
	testutil.NoError(t, os.MkdirAll(extra, 0o755))
	if _, err := a.AddTarget("claude", extra, "Work"); err != nil {
		t.Fatal(err)
	}
	a.sync()
	testutil.Require(t, a.isLink("work-claude/CLAUDE.md"), "the added folder should read the library's instructions")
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
	if !a.setUp() || !a.isLink(claudeRules) || a.read("work-claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("uninstall changed things before it stopped")
	}
}

func TestUninstallLeavesHooksBehindALinkedAntigravityConfigFolder(t *testing.T) {
	w := newWorld(t)
	home := filepath.Join(w.root, "linked", "home")
	dotfiles := filepath.Join(w.root, "dotfiles", "gemini-config")
	hooks := `{"owner-hook": {"enabled": true}, "hangar": {"enabled": true}}` + "\n"
	write(t, filepath.Join(dotfiles, "hooks.json"), hooks)
	testutil.NoError(t, os.MkdirAll(filepath.Join(home, ".gemini"), 0o755))
	testutil.NoError(t, os.Symlink(dotfiles, filepath.Join(home, ".gemini", "config")))
	m := w.machine("linked", nil)
	m.cleanUninstall()
	if got, _ := os.ReadFile(filepath.Join(dotfiles, "hooks.json")); string(got) != hooks {
		t.Fatalf("uninstall wrote through a link sync leaves alone:\n%s", got)
	}
}
