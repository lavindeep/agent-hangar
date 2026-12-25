package gitx

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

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

func TestACommandIgnoresAnotherRepository(t *testing.T) {
	other, repo := Repo{Dir: t.TempDir()}, Repo{Dir: t.TempDir()}
	for _, r := range []Repo{other, repo} {
		_, err := r.Run("init", "-q")
		testutil.NoError(t, err)
	}
	t.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
	t.Setenv("GIT_WORK_TREE", other.Dir)
	testutil.NoError(t, os.WriteFile(filepath.Join(repo.Dir, "mine"), nil, 0o600))
	files, err := repo.Run("ls-files", "--others")
	testutil.NoError(t, err)
	testutil.CheckEqual(t, files, "mine")
	_, err = repo.Run("config", "test.key", "here")
	testutil.NoError(t, err)
	config, err := os.ReadFile(filepath.Join(repo.Dir, ".git", "config"))
	testutil.NoError(t, err)
	testutil.Contains(t, string(config), "here")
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
