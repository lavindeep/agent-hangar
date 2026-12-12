package gitx

import (
	"os"
	"path/filepath"
	"testing"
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
		if got := summary(c.stderr); got != c.want {
			t.Errorf("summary(%q) = %q, want %q", c.stderr, got, c.want)
		}
	}
}
