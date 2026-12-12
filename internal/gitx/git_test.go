package gitx

import (
	"path/filepath"
	"testing"
)

func TestOnlyExplicitIndexesOverrideTheLibraryIndex(t *testing.T) {
	repo := Repo{Dir: t.TempDir()}
	if _, err := repo.Run("init", "-q"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_INDEX_FILE", filepath.Join(repo.Dir, "other"))
	for _, private := range []bool{false, true} {
		cmd := Cmd{}
		want := filepath.Join(repo.Dir, ".git", "index")
		if private {
			want = filepath.Join(repo.Dir, "private")
			cmd.Env = []string{"GIT_INDEX_FILE=" + want}
		}
		got, err := repo.RunWith(cmd, "rev-parse", "--path-format=absolute", "--git-path", "index")
		if err != nil || filepath.Clean(got) != want {
			t.Fatalf("index = %q, %v, want %q", got, err, want)
		}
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
