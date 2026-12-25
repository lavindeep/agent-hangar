package gitx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// The test binary stands in for git when it runs under that name, and for the helper that
// git leaves behind with its output pipes open.
func TestMain(m *testing.M) {
	dir := os.Getenv("GITX_STAND_IN")
	if dir == "" {
		os.Exit(m.Run())
	}
	hold := func(limit time.Duration) {
		for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, "hold")); err != nil {
				os.Exit(0)
			}
		}
	}
	stall := os.Args[len(os.Args)-1] == "stall"
	if os.Getenv("GITX_HELPER") != "" {
		if stall {
			hold(10 * time.Second)
		} else {
			hold(2 * time.Second)
		}
		os.Stdout.WriteString("helper finished")
		os.WriteFile(filepath.Join(dir, "helper-finished"), nil, 0o600)
		os.Exit(0)
	}
	helper := exec.Command(os.Args[0], os.Args[1:]...)
	helper.Env = append(os.Environ(), "GITX_HELPER=1")
	helper.Stdout, helper.Stderr = os.Stdout, os.Stderr
	if err := helper.Start(); err != nil {
		panic(err)
	}
	os.Stdout.WriteString("git finished, ")
	if stall {
		hold(time.Minute)
	}
	os.Exit(0)
}

// When a connection goes silent, git's http or ssh helper outlives git and keeps its output
// pipes open. Git must still end at the limit. A git that succeeded must stay a success with
// its whole output, however long a program it started holds the pipes.
func TestGitEndsAtTheLimitWhileItsHelperHoldsThePipes(t *testing.T) {
	exe, err := os.Executable()
	testutil.NoError(t, err)
	program, err := os.ReadFile(exe)
	testutil.NoError(t, err)
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	run := func(ctx context.Context, command string, limit time.Duration) (out string, err error, helperFinished bool) {
		dir := t.TempDir()
		hold := filepath.Join(dir, "hold")
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, name), program, 0o755))
		testutil.NoError(t, os.WriteFile(hold, nil, 0o600))
		t.Setenv("PATH", dir)
		t.Setenv("GITX_STAND_IN", dir)
		defer func(limit time.Duration) { timeout = limit }(timeout)
		timeout = limit
		out, err = Repo{}.RunWith(Cmd{Context: ctx}, command)
		_, missing := os.Stat(filepath.Join(dir, "helper-finished"))
		testutil.NoError(t, os.Remove(hold))
		return out, err, missing == nil
	}

	_, err, helperFinished := run(nil, "stall", time.Second)
	testutil.CheckEqual(t, Code(err), 124)
	testutil.Check(t, !helperFinished, "git's caller waited for the helper")

	limited, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, ctx := range []context.Context{nil, limited} {
		out, err, _ := run(ctx, "finish", timeout)
		testutil.NoError(t, err)
		testutil.CheckEqual(t, out, "git finished, helper finished")
	}
}

func TestOnlyExplicitIndexesOverrideTheLibraryIndex(t *testing.T) {
	repo := Repo{Dir: t.TempDir()}
	if _, err := repo.Run("init", "-q"); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(repo.Dir, "other")
	t.Setenv("GIT_INDEX_FILE", other)
	private := filepath.Join(repo.Dir, "private")
	if _, err := repo.Run("read-tree", "--empty"); err != nil {
		t.Fatal(err)
	}
	cmd := Cmd{Env: []string{"GIT_INDEX_FILE=" + private}}
	if _, err := repo.RunWith(cmd, "read-tree", "--empty"); err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{filepath.Join(repo.Dir, ".git", "index"), private} {
		if _, err := os.Stat(index); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("unexpected index at %s: %v", other, err)
	}
}

// A Git hook in a linked worktree passes GIT_DIR on, and some dotfiles setups export both.
// A sync that followed them would push the library to, or empty it from, another folder.
func TestInheritedVariablesDoNotChooseTheRepository(t *testing.T) {
	repo, other := Repo{Dir: t.TempDir()}, Repo{Dir: t.TempDir()}
	for _, r := range []Repo{repo, other} {
		_, err := r.Run("init", "-q")
		testutil.NoError(t, err)
	}
	testutil.NoError(t, os.WriteFile(filepath.Join(repo.Dir, "rules.md"), nil, 0o644))
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_WORK_TREE", other.Dir)
	dir, err := repo.Run("rev-parse", "--git-dir")
	testutil.NoError(t, err)
	testutil.Equal(t, dir, ".git")
	out, err := repo.Run("status", "--porcelain")
	testutil.NoError(t, err)
	testutil.Equal(t, out, "?? rules.md")
}

func TestSummaryNamesTheCause(t *testing.T) {
	const advice = "fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.\n"
	for _, c := range []struct{ stderr, want string }{
		{"fatal: '/tmp/r.git' does not appear to be a git repository\n" + advice, "fatal: '/tmp/r.git' does not appear to be a git repository"},
		{"ssh: connect to host example.net port 22: Connection refused\n" + advice, "ssh: connect to host example.net port 22: Connection refused"},
		{"ERROR: Repository not found.\n" + advice, "ERROR: Repository not found."},
		{"To ../r.git\n ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs to '../r.git'\nhint: Updates were rejected\n", "error: failed to push some refs to '../r.git'"},
		{advice, "fatal: Could not read from remote repository."},
		{"", "no details"},
	} {
		testutil.CheckEqual(t, summary(c.stderr), c.want)
	}
}

// Editors such as VS Code name an askpass program in their terminals. A sync started
// there, or by the background program, must still never open a password window.
func TestGitNeverRunsTheOwnersAskpassProgram(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="hangar"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	dir := t.TempDir()
	called := filepath.Join(dir, "called")
	askpass := filepath.Join(dir, "askpass.sh")
	t.Setenv("GIT_TEST_MARKER", filepath.ToSlash(called))
	script := "#!/bin/sh\necho called > \"$GIT_TEST_MARKER\"\nexit 1\n"
	testutil.NoError(t, os.WriteFile(askpass, []byte(script), 0o755))
	ls := func(c Cmd, config ...string) bool {
		args := append([]string{"-c", "credential.helper="}, config...)
		Repo{}.RunWith(c, append(args, "ls-remote", server.URL+"/r.git")...)
		_, err := os.Stat(called)
		os.Remove(called)
		return err == nil
	}

	// Git runs the script when told to directly, so the check below means something here.
	testutil.Require(t, ls(Cmd{Env: []string{"GIT_ASKPASS=" + askpass}}), "git didn't run the askpass script even when told to")
	t.Setenv("GIT_ASKPASS", askpass)
	t.Setenv("SSH_ASKPASS", askpass)
	testutil.Require(t, !ls(Cmd{}, "-c", "core.askPass="+askpass), "git ran the owner's askpass program")
}

func TestNoFetchMakesAFileAPartialCloneLacksMissing(t *testing.T) {
	source, dir := Repo{Dir: t.TempDir()}, filepath.Join(t.TempDir(), "partial")
	testutil.NoError(t, os.WriteFile(filepath.Join(source.Dir, "file"), []byte("text"), 0o600))
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "uploadpack.allowFilter", "true"}, {"add", "file"},
		{"-c", "user.name=x", "-c", "user.email=x@example.net", "commit", "-qm", "one"},
	} {
		_, err := source.Run(args...)
		testutil.NoError(t, err)
	}
	id, err := source.Run("rev-parse", "HEAD:file")
	testutil.NoError(t, err)
	address := "file:///" + strings.TrimPrefix(filepath.ToSlash(source.Dir), "/")
	_, err = Repo{}.Run("clone", "-q", "--filter=blob:none", "--no-checkout", address, dir)
	testutil.NoError(t, err)

	local := Repo{Dir: dir, NoFetch: true}
	blobs, err := local.Blobs([]string{id})
	testutil.Check(t, err != nil || len(blobs) == 0, "read %q without a fetch", blobs)
	testutil.CheckEqual(t, len(local.Sizes([]string{id})), 0)
	// Reading it without NoFetch gets it from the source.
	testutil.CheckEqual(t, Repo{Dir: dir}.Sizes([]string{id})[id], 4)
}

func TestMacSkipsApplesGitLauncher(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has the launcher")
	}
	// A Homebrew git earlier in PATH would hide the launcher.
	t.Setenv("PATH", "/usr/bin:/bin")
	path := program()
	if !filepath.IsAbs(path) || path == "/usr/bin/git" {
		t.Fatalf("git still runs through the launcher: %q", path)
	}
	want, err := exec.Command("/usr/bin/git", "version").Output()
	testutil.NoError(t, err)
	got, err := exec.Command(path, "version").Output()
	testutil.NoError(t, err)
	testutil.Equal(t, string(got), string(want))
	t.Setenv("PATH", t.TempDir())
	testutil.Equal(t, program(), "git")
}

// The hook holds git at the moment it has every ref it will write locked.
func TestAGitCutOffWhileItWritesRefsLeavesNoLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can only kill git")
	}
	repo := Repo{Dir: t.TempDir()}
	git := func(c Cmd, args ...string) (string, error) {
		return repo.RunWith(c, append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.net"}, args...)...)
	}
	_, err := git(Cmd{}, "init", "-q")
	testutil.NoError(t, err)
	_, err = git(Cmd{}, "commit", "-q", "--allow-empty", "-m", "Start")
	testutil.NoError(t, err)
	hook := "#!/bin/sh\ntest \"$1\" = prepared || exit 0\ntouch locked\nexec sleep 3\n"
	testutil.NoError(t, os.WriteFile(filepath.Join(repo.Dir, ".git", "hooks", "reference-transaction"), []byte(hook), 0o755))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	lock := filepath.Join(repo.Dir, ".git", "refs", "heads", "new.lock")
	sawLock := make(chan bool)
	go func() {
		for range 200 {
			if _, err := os.Stat(filepath.Join(repo.Dir, "locked")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, err := os.Stat(lock)
		cancel()
		sawLock <- err == nil
	}()
	_, err = git(Cmd{Context: ctx}, "update-ref", "refs/heads/new", "HEAD")
	testutil.Require(t, <-sawLock && err != nil, "git wasn't cut off while it held the lock: %v", err)
	_, err = os.Stat(lock)
	testutil.Check(t, os.IsNotExist(err), "git left %s", lock)
}
