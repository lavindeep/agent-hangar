package hangar

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/gitx"
)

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
	if err == nil || !strings.Contains(err.Error(), "Check the address") {
		t.Errorf("a missing repository should name the fix, got: %v", err)
	}
}
