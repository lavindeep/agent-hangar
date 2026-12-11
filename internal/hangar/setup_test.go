package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/manifest"
)

func (w *world) env(name string) Env {
	return Env{
		Home: filepath.Join(w.root, name, "home"), Dir: filepath.Join(w.root, name, "hangar"), Host: name + ".example.net",
		OS: runtime.GOOS, Version: "test", Now: func() time.Time { return time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) },
	}
}

// repository makes a bare repository whose main branch holds files, then runs more git in it.
func (w *world) repository(name string, files map[string]string, then ...[]string) string {
	w.t.Helper()
	seed := filepath.Join(w.root, name+"-seed")
	for path, content := range files {
		write(w.t, filepath.Join(seed, path), content)
	}
	run(w.t, seed, "git", "init", "--quiet", "--initial-branch=main")
	run(w.t, seed, "git", "add", "--all")
	run(w.t, seed, "git", "-c", "user.name=Seed", "-c", "user.email=seed@example.net", "commit", "--quiet", "-m", "seed")
	bare := filepath.Join(w.root, name+".git")
	run(w.t, w.root, "git", "clone", "--quiet", "--bare", seed, bare)
	for _, args := range then {
		run(w.t, bare, "git", args...)
	}
	return bare
}

func TestInitLeavesALibraryFolderFromAnEarlierSetupAlone(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	draft := filepath.Join(a.Folder(), "instructions", "draft.md")
	write(t, draft, "Only copy of a draft.\n")
	if err := os.Remove(filepath.Join(a.env.Dir, "machine.json")); err != nil {
		t.Fatal(err)
	}
	if err := CheckInit(a.env); err == nil || !strings.Contains(err.Error(), a.env.libraryDir()) {
		t.Fatalf("the check before creating a repository should refuse and name the folder, got %v", err)
	}
	if _, err := Init(a.env, w.remote+".missing", ""); err == nil || !strings.Contains(err.Error(), a.env.libraryDir()) {
		t.Fatalf("init should refuse and name the folder, got %v", err)
	}
	if _, err := os.Stat(draft); err != nil {
		t.Fatal("init deleted the library folder an earlier setup left")
	}
	if a.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatal("the tools lost the instructions they read through the old library folder")
	}
}

func TestInitJoinsOnlyALibraryItCanRead(t *testing.T) {
	w := newWorld(t)
	for name, remote := range map[string]string{
		"unrelated": w.repository("unrelated", map[string]string{manifest.File: "[model_aircraft]\nwingspan_mm = 900\n"}),
		"newer":     w.repository("newer", map[string]string{manifest.File: "version = 2\n"}),
		"tag only":  w.repository("tagged", map[string]string{"README.md": "Notes.\n"}, []string{"tag", "only-tag", "main"}, []string{"update-ref", "-d", "refs/heads/main"}),
	} {
		env := w.env(strings.ReplaceAll(name, " ", "-"))
		if _, err := Init(env, remote, ""); err == nil {
			t.Errorf("%s: init joined a repository that isn't a library it can read", name)
		}
		if _, err := os.Stat(env.identityPath()); err == nil {
			t.Errorf("%s: init wrote an identity", name)
		}
		if refs := run(t, remote, "git", "for-each-ref", "refs/hangar", "refs/heads"); strings.Contains(refs, "refs/hangar") || (name == "tag only" && refs != "") {
			t.Errorf("%s: init wrote to the repository:\n%s", name, refs)
		}
	}
}

func TestInitKeepsAGivenNameAsTyped(t *testing.T) {
	w := newWorld(t)
	d, err := Init(w.env("work"), w.remote, "Work.Mac")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name() != "Work.Mac" {
		t.Fatalf("the machine is called %q", d.Name())
	}
}

func TestInitStoresTheAddressGitResolved(t *testing.T) {
	w := newWorld(t)
	env := w.env("relative")
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(here, w.remote)
	if err != nil {
		t.Skip("the checkout and the temporary folder are on different drives")
	}
	d, err := Init(env, relative, "")
	if err != nil {
		t.Fatal(err)
	}
	got := d.Overview().Repo
	stored, errStored := os.Stat(got)
	remote, errRemote := os.Stat(w.remote)
	if !filepath.IsAbs(got) || errStored != nil || errRemote != nil || !os.SameFile(stored, remote) {
		t.Fatalf("hangar status would show %q, which another machine can't use. Want a path to %q", got, w.remote)
	}
}

func TestInitRefusesCredentialsBeforeSavingTheLibraryAddress(t *testing.T) {
	w := newWorld(t)
	for name, base := range map[string]string{
		"token":    "https://example-token@git.example/",
		"password": "ssh://git:example-token@git.example/",
		"query":    "https://git.example/library?token=example-token",
	} {
		env := w.env(name)
		address := fakeSite(t, w.remote, base)
		_, err := Init(env, address, "")
		if err == nil || strings.Contains(err.Error(), "example-token") || !strings.Contains(err.Error(), "credential helper") {
			t.Errorf("%s: expected advice without the credential, got %v", name, err)
		}
		if _, err := os.Stat(env.libraryDir()); !os.IsNotExist(err) {
			t.Errorf("%s: init left a clone with the address on disk", name)
		}
	}
	address := fakeSite(t, w.remote, "ssh://git@git.example/")
	if _, err := Init(w.env("ssh"), address, ""); err != nil {
		t.Fatalf("an SSH user should still work: %v", err)
	}
}
