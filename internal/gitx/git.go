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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Repo is a git working tree, or a bare path for commands that need none.
type Repo struct {
	Dir string
	// NoFetch keeps git from fetching an object that a partial clone lacks. Reading one
	// is then an error.
	NoFetch bool
}

// TreeNames takes the same revision, recursion flag and path arguments as ls-tree.
func (r Repo) TreeNames(args ...string) ([]string, error) {
	list, err := r.Run(append([]string{"ls-tree", "-z", "--name-only"}, args...)...)
	if err != nil || list == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(list, "\x00"), "\x00"), nil
}

type Entry struct {
	Path, OID, Mode string
	Size            int
}

// Tree lists the files under path. A Git link points to a commit, with no blob size.
func (r Repo) Tree(ref, path string) ([]Entry, error) {
	return r.tree(ref, path, "-l")
}

// TreeWithoutSizes reads no blobs, so it works before they are fetched. Every Size is 0.
func (r Repo) TreeWithoutSizes(ref, path string) ([]Entry, error) {
	return r.tree(ref, path)
}

func (r Repo) tree(ref, path string, flags ...string) ([]Entry, error) {
	args := append([]string{"ls-tree", "-r", "-z"}, append(flags, ref)...)
	if path != "" {
		args = append(args, "--", path)
	}
	listing, err := r.Raw(Cmd{}, args...)
	if err != nil {
		return nil, err
	}
	var files []Entry
	for record := range bytes.SplitSeq(bytes.TrimRight(listing, "\x00"), []byte{0}) {
		if len(record) == 0 {
			continue
		}
		meta, name, found := strings.Cut(string(record), "\t")
		fields := strings.Fields(meta)
		if !found || len(fields) != 3+len(flags) {
			return nil, errors.New("couldn't read a git ls-tree entry")
		}
		size := 0
		if len(flags) > 0 {
			size, err = strconv.Atoi(fields[3])
			if fields[0] != "160000" && (err != nil || size < 0) {
				return nil, fmt.Errorf("couldn't read the size of %s", name)
			}
		}
		files = append(files, Entry{name, fields[2], fields[0], size})
	}
	return files, nil
}

// On macOS, /usr/bin/git is Apple's launcher. It finds the selected developer tools again on
// every call, which takes longer than git itself does. Ask for the real git once instead.
var appleGit = sync.OnceValue(func() string {
	out, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

func program() string {
	if runtime.GOOS != "darwin" {
		return "git"
	}
	if path, err := exec.LookPath("git"); err != nil || path != "/usr/bin/git" {
		return "git"
	}
	// An Xcode update can move git while the background program runs.
	if _, err := os.Stat(appleGit()); err != nil {
		return "git"
	}
	return appleGit()
}

// Cmd supplies options for a git invocation.
type Cmd struct {
	Context context.Context
	Env     []string
	Stdin   []byte
	Stderr  *bytes.Buffer
}

// ExitError carries git's exit code and what it printed to stderr.
type ExitError struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("git %s: %s", e.Args[0], summary(e.Stderr))
}

// TimedOut is the exit code of a git that was stopped for taking too long.
const TimedOut = 124

// Code returns git's exit code, or -1 when err is not a git failure.
func Code(err error) int {
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	return -1
}

// Lines git adds to many failures that name no cause.
var boilerplate = map[string]bool{
	"fatal: Could not read from remote repository.":       true,
	"Please make sure you have the correct access rights": true,
	"and the repository exists.":                          true,
}

// summary picks the line of git's stderr that says what went wrong: its first error, or
// else its first line, such as ssh's reason for not connecting.
func summary(text string) string {
	first, generic := "", ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		switch {
		case line == "" || strings.HasPrefix(lower, "hint:"):
		case boilerplate[line]:
			if generic == "" {
				generic = line
			}
		case strings.HasPrefix(lower, "fatal:") || strings.HasPrefix(lower, "error:"):
			return line
		case first == "":
			first = line
		}
	}
	switch {
	case first != "":
		return first
	case generic != "":
		return generic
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

// timeout is a variable so that a test can shorten it.
var timeout = 2 * time.Minute

// repositoryVariables point git at a repository, an index or files other than the ones in
// Dir. A Git hook, git rebase --exec or a dotfiles setup can pass them on, and a sync would
// then read, change or push the wrong repository. Only the ones set in Cmd.Env count.
var repositoryVariables = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_PREFIX",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE", "GIT_NAMESPACE", "GIT_CONFIG",
}

// Raw runs git and returns stdout untouched, for blobs and NUL-separated lists.
func (r Repo) Raw(c Cmd, args ...string) ([]byte, error) {
	parent := c.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	full := args
	if r.Dir != "" {
		full = append([]string{"-C", r.Dir}, args...)
	}
	// A background program must never stop to ask for a password, in the terminal or in a
	// window, and the owner's line-ending settings must not change what Agent Hangar reads.
	// An empty GIT_ASKPASS also stops git from falling back to core.askPass and SSH_ASKPASS.
	// Every path names a file or folder. A pattern like draft[1].md would also match draft1.md.
	full = append([]string{"--literal-pathspecs", "-c", "core.autocrlf=false", "-c", "core.quotePath=false"}, full...)
	cmd := exec.CommandContext(ctx, program(), full...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return slices.Contains(repositoryVariables, strings.ToUpper(key))
	})
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never",
		"GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C")
	if r.NoFetch {
		// Git before 2.45 may not know the first. The second allows only a made-up protocol.
		cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none")
	}
	cmd.Env = append(cmd.Env, c.Env...)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	// An http or ssh helper on a silent connection keeps the output pipes open after git is
	// stopped. The wait is short only then, because closing the pipes of a git that succeeded
	// could cut its output short or report a finished push as failed.
	deadline, _ := ctx.Deadline()
	cmd.WaitDelay = max(time.Until(deadline), time.Second)
	cmd.Cancel = func() error {
		cmd.WaitDelay = time.Second
		// A git that is asked to stop first removes its lock files, which would block every
		// later fetch. Windows can only kill it. After WaitDelay, so does Go.
		if cmd.Process.Signal(syscall.SIGTERM) == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if c.Stderr != nil {
		c.Stderr.Write(stderr.Bytes())
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if ctx.Err() == context.DeadlineExceeded {
		return nil, &ExitError{Args: args, Code: TimedOut, Stderr: fmt.Sprintf("timed out after %s", timeout)}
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

// Blobs reads named files in one Git process. Git echoes a missing name,
// which can itself contain a newline. Existing blobs are framed by their byte count.
func (r Repo) Blobs(names []string) (map[string][]byte, error) {
	return r.BlobsContext(nil, names)
}

func (r Repo) BlobsContext(ctx context.Context, names []string) (map[string][]byte, error) {
	files := map[string][]byte{}
	if len(names) == 0 {
		return files, nil
	}
	input := strings.Join(names, "\x00") + "\x00"
	out, err := r.Raw(Cmd{Context: ctx, Stdin: []byte(input)}, "cat-file", "--batch=%(objecttype) %(objectsize)", "-z")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if rest, missing := bytes.CutPrefix(out, []byte(name+" missing\n")); missing {
			out = rest
			continue
		}
		header, body, found := bytes.Cut(out, []byte{'\n'})
		kind, size, _ := strings.Cut(string(header), " ")
		n, err := strconv.Atoi(size)
		if !found || err != nil || n < 0 || n >= len(body) || body[n] != '\n' {
			return nil, fmt.Errorf("git cat-file returned an incomplete result for %s", name)
		}
		if kind == "blob" {
			files[name] = body[:n]
		}
		out = body[n+1:]
	}
	return files, nil
}

// Sizes reads the byte counts of blobs, by id. A blob git can't read is left out.
func (r Repo) Sizes(ids []string) map[string]int {
	sizes := map[string]int{}
	if len(ids) == 0 {
		return sizes
	}
	out, _ := r.RunWith(Cmd{Stdin: []byte(strings.Join(ids, "\n") + "\n")}, "cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[1] != "blob" {
			continue
		}
		if size, err := strconv.Atoi(fields[2]); err == nil {
			sizes[fields[0]] = size
		}
	}
	return sizes
}
