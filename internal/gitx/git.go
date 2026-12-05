// Package gitx runs the system git. Agent Hangar needs git 2.40 or newer and nothing else.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Repo is a git working tree, or a bare path for commands that need none.
type Repo struct {
	Dir string
}

// Cmd is one git invocation. The zero value runs with a 2-minute limit.
type Cmd struct {
	Env     []string
	Stdin   []byte
	Timeout time.Duration
}

// ExitError carries git's exit code and the last line it printed to stderr.
type ExitError struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("git %s: %s", e.Args[0], lastLine(e.Stderr))
}

// Code returns git's exit code, or -1 when err is not a git failure.
func Code(err error) int {
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	return -1
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return "no details"
}

// Run runs git and returns stdout without its trailing newline.
func (r Repo) Run(args ...string) (string, error) {
	return r.RunWith(Cmd{}, args...)
}

func (r Repo) RunWith(c Cmd, args ...string) (string, error) {
	out, err := r.Raw(c, args...)
	return strings.TrimRight(string(out), "\n"), err
}

// Raw runs git and returns stdout untouched, for blobs and NUL-separated lists.
func (r Repo) Raw(c Cmd, args ...string) ([]byte, error) {
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := args
	if r.Dir != "" {
		full = append([]string{"-C", r.Dir}, args...)
	}
	// A background program must never stop to ask for a password, and the owner's
	// line-ending settings must not change what Agent Hangar reads.
	full = append([]string{"-c", "core.autocrlf=false", "-c", "core.quotePath=false"}, full...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "LC_ALL=C")
	cmd.Env = append(cmd.Env, c.Env...)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, &ExitError{Args: args, Code: 124, Stderr: fmt.Sprintf("timed out after %s", timeout)}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stdout.Bytes(), &ExitError{Args: args, Code: exit.ExitCode(), Stderr: stderr.String()}
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't run git: %w", err)
	}
	return stdout.Bytes(), nil
}

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)`)

// CheckVersion fails when git is missing or older than 2.40, which added
// `merge-tree --merge-base`, the command rollback depends on.
func CheckVersion() error {
	out, err := Repo{}.Run("version")
	if err != nil {
		return errors.New("Agent Hangar needs git 2.40 or newer, and couldn't run git. Install git, then try again")
	}
	match := versionRe.FindStringSubmatch(out)
	if match == nil {
		return fmt.Errorf("couldn't read git's version from %q", out)
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 2 || (major == 2 && minor < 40) {
		return fmt.Errorf("Agent Hangar needs git 2.40 or newer, and this machine has %s.%s", match[1], match[2])
	}
	return nil
}
