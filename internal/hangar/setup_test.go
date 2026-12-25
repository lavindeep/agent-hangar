package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/testutil"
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
	w, a := testLibrary(t)
	draft := a.libraryPath("instructions/draft.md")
	write(t, draft, "Only copy of a draft.\n")
	testutil.NoError(t, os.Remove(filepath.Join(a.env.Dir, "machine.json")))
	if err := CheckInit(a.env); err == nil || !strings.Contains(err.Error(), a.env.libraryDir()) {
		t.Fatalf("the check before creating a repository should refuse and name the folder, got %v", err)
	}
	if _, err := Init(a.env, w.remote+".missing", ""); err == nil || !strings.Contains(err.Error(), a.env.libraryDir()) {
		t.Fatalf("init should refuse and name the folder, got %v", err)
	}
	if _, err := os.Stat(draft); err != nil {
		t.Fatal("init deleted the library folder an earlier setup left")
	}
	testutil.Require(t, a.read(claudeRules) == "Be brief.\n", "the tools lost the instructions they read through the old library folder")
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
	testutil.NoError(t, err)
	if d.Name() != "Work.Mac" {
		t.Fatalf("the machine is called %q", d.Name())
	}
}

func TestInitStoresTheAddressGitResolved(t *testing.T) {
	w := newWorld(t)
	env := w.env("relative")
	here, err := os.Getwd()
	testutil.NoError(t, err)
	relative, err := filepath.Rel(here, w.remote)
	if err != nil {
		t.Skip("the checkout and the temporary folder are on different drives")
	}
	d, err := Init(env, relative, "")
	testutil.NoError(t, err)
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

// When git can't reach the repository, the error names the fix for the cause in git's
// stderr, even when that cause isn't the line the error shows.
func TestAGitAccessFailureNamesItsFix(t *testing.T) {
	for _, c := range []struct{ address, stderr, want string }{
		{"git@github.com:sam/library.git", "Host key verification failed.\nfatal: Could not read from remote repository.\n", "ssh -T git@github.com"},
		{"ssh://git@example.org:2222/team/library.git", "Host key verification failed.\n", "ssh -T -p 2222 git@example.org"},
		{"git@github.com:sam/library.git", "@@@@@@@@@@@\n@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\n@@@@@@@@@@@\nHost key verification failed.\n", "Confirm the new key"},
		{"git@github.com:sam/library.git", "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.\n", "Add this machine's SSH key"},
		{"https://github.com/sam/library", "fatal: could not read Username for 'https://github.com': terminal prompts disabled\n", "couldn't sign in over https"},
		{"https://sam@github.com/sam/library", "fatal: could not read Password for 'https://sam@github.com': terminal prompts disabled\n", "couldn't sign in over https"},
		{"https://gitlab.com/sam/library", "fatal: could not read Username for 'https://gitlab.com': terminal prompts disabled\n", "Set up a git credential helper"},
		{"https://github.com/sam/library", "remote: Repository not found.\nfatal: repository 'https://github.com/sam/library/' not found\n", "Check the address"},
		{"git@github.com:sam/library.git", "ERROR: Repository not found.\nfatal: Could not read from remote repository.\n", "Check the address"},
	} {
		err := withAccessHint(&gitx.ExitError{Args: []string{"clone"}, Code: 128, Stderr: c.stderr}, c.address)
		if !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "..") {
			t.Errorf("%s with %q should say %q, got: %v", c.address, c.stderr, c.want, err)
		}
	}
	other := &gitx.ExitError{Args: []string{"clone"}, Code: 128, Stderr: "fatal: early EOF\n"}
	if err := withAccessHint(other, "https://github.com/sam/library"); err != other {
		t.Errorf("another failure should pass through unchanged, got: %v", err)
	}
}

func TestInitNamesTheFixWhenTheRepositoryIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the path is a Unix one")
	}
	root := t.TempDir()
	env := Env{Home: filepath.Join(root, "home"), Dir: filepath.Join(root, "hangar"), Host: "alpha.example.net", OS: runtime.GOOS,
		Version: "test", Now: func() time.Time { return time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC) }}
	_, err := Init(env, filepath.Join(root, "missing.git"), "")
	testutil.Check(t, err != nil && strings.Contains(err.Error(), "Check the address"), "a missing repository should name the fix, got: %v", err)
}

// An address keeps what git needs to connect and loses what could be a secret.
func TestCleanURLKeepsAnSSHUserAndDropsTokens(t *testing.T) {
	for raw, want := range map[string]string{
		"ssh://git@github.com/you/library.git":         "ssh://git@github.com/you/library.git",
		"ssh://git:secret@example.org/you/library.git": "ssh://git@example.org/you/library.git",
		"https://ghp_token@github.com/you/library":     "https://github.com/you/library",
		"https://you:secret@github.com/you/library":    "https://github.com/you/library",
		"ftps://token@example.org/you/library.git":     "ftps://example.org/you/library.git",
		"git+ssh://git:secret@example.org/library.git": "git+ssh://git@example.org/library.git",
		"git@github.com:you/library.git":               "git@github.com:you/library.git",
		"https://git.example/team/repo?token=secret":   "https://git.example/team/repo",
		"ssh://git@git.example/team/library#secret":    "ssh://git@git.example/team/library",
		"https://github.com/you/library":               "https://github.com/you/library",
	} {
		testutil.CheckEqual(t, cleanURL(raw), want)
	}
}

// A template that only shares hooks gives a clone no info folder, and a clone can name its remote
// something other than origin.
func TestInitWorksWithTheOwnersCloneSettings(t *testing.T) {
	w := newSerialWorld(t).seedLibrary()
	config := filepath.Join(w.root, "clone.gitconfig")
	write(t, filepath.Join(w.root, "template", "hooks", "x"), "")
	write(t, config, "[init]\n\ttemplateDir = "+filepath.ToSlash(filepath.Join(w.root, "template"))+"\n[clone]\n\tdefaultRemoteName = upstream\n")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	a := w.claude("alpha")
	a.cleanSync()
	data, err := os.ReadFile(a.libraryPath(".git/info/exclude"))
	testutil.NoError(t, err)
	testutil.CheckContains(t, string(data), "node_modules/")
}
