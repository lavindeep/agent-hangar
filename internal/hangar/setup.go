package hangar

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
)

// Clutter that operating systems and interpreters leave in folders. Listed in the clone's
// own exclude file, so it never shows up as an edit and never enters the library.
const excludes = ".DS_Store\nThumbs.db\ndesktop.ini\n__pycache__/\nnode_modules/\n*.pyc\n.venv/\n.pytest_cache/\n.ruff_cache/\n.mypy_cache/\n"

// addExcludes appends each rule in excludes that the clone's exclude file lacks, so a clone
// made by an older version keeps newer clutter out of every commit. The owner's lines stay.
// Lines compare as git reads them: a leading space is part of a rule, a trailing one isn't.
func (d *Hangar) addExcludes() error {
	path := filepath.Join(d.repo.Dir, ".git", "info", "exclude")
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("couldn't read %s: %w", path, err)
	}
	var have []string
	for _, line := range strings.Split(string(current), "\n") {
		have = append(have, strings.TrimRight(line, "\r "))
	}
	var missing string
	for _, rule := range strings.Fields(excludes) {
		if !slices.Contains(have, rule) {
			missing += rule + "\n"
		}
	}
	if missing == "" {
		return nil
	}
	if len(current) > 0 && !strings.HasSuffix(string(current), "\n") {
		missing = "\n" + missing
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = file.WriteString(missing)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return fmt.Errorf("couldn't add Agent Hangar's clutter rules to %s: %w", path, err)
	}
	return nil
}

// Init sets Agent Hangar up on this machine against a repository. An empty repository becomes a
// new library. A repository that already is one is joined. Either way the machine's own
// files are left exactly as they are: they show up as changes for the owner to decide on.
// name is what to call this machine. Empty means the hostname before its first dot.
func Init(env Env, repoURL, name string) (*Hangar, error) {
	if err := gitx.CheckVersion(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(repoURL) == "" {
		return nil, errors.New("give the address of a private git repository to keep your library in")
	}
	if cleanURL(repoURL) != repoURL {
		return nil, errors.New("use a clone address without a password, token, query or fragment. For HTTPS, leave out the username and use a git credential helper. For SSH, keep the username and use an SSH key")
	}
	if err := os.MkdirAll(env.Dir, 0o700); err != nil {
		return nil, err
	}
	release, err := waitForLock(context.Background(), env.lockPath(), nil)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := CheckInit(env); err != nil {
		return nil, err
	}
	library := env.libraryDir()
	if _, err := (gitx.Repo{}).Run("clone", "--quiet", "--no-checkout", "--", repoURL, library); err != nil {
		return nil, withAccessHint(fmt.Errorf("couldn't clone %s: %w", repoURL, err), repoURL)
	}
	fail := func(err error) (*Hangar, error) {
		os.RemoveAll(library)
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(library, ".git", "info", "exclude"), []byte(excludes), 0o644); err != nil {
		return fail(err)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = shortHost(env.Host)
	}
	// git stores a local path as an absolute one, which another machine can use too.
	stored, err := gitx.Repo{Dir: library}.Run("config", "--get", "remote.origin.url")
	if err != nil {
		return fail(err)
	}
	id := identity{ID: newMachineID(), Name: name, Repo: stored, CreatedAt: env.Now().UTC()}
	d := newHangar(env, id)

	// The clone may carry branches under other names. Agent Hangar only ever uses main.
	_ = d.fetch()
	origin := d.rev(originRef)
	if origin == "" {
		refs, err := d.repo.Run("ls-remote", "origin")
		if err != nil {
			return fail(withAccessHint(fmt.Errorf("couldn't read %s: %w", repoURL, err), repoURL))
		}
		if strings.TrimSpace(refs) != "" {
			return fail(errors.New("that repository isn't empty, and has no main branch. Agent Hangar keeps the library on main, and it won't take over a repository it didn't start. Use an empty repository"))
		}
		first, err := d.firstCommit()
		if err != nil {
			return fail(err)
		}
		if _, err := d.repo.Run("push", "--quiet", "origin", first+":"+mainRef); err != nil {
			// Another machine may have started the library a moment ago.
			if d.fetch() != nil || d.rev(originRef) == "" {
				return fail(withAccessHint(fmt.Errorf("couldn't push the first commit to %s: %w", repoURL, err), repoURL))
			}
		}
		if err := d.fetch(); err != nil {
			return fail(err)
		}
		origin = d.rev(originRef)
	}
	data, found := d.show(origin, manifest.File)
	if !found {
		return fail(fmt.Errorf("that repository's main branch has no %s, so it isn't an Agent Hangar library. Agent Hangar won't take over a repository it didn't start. Use an empty repository", manifest.File))
	}
	if _, err := manifest.Parse(data); err != nil {
		return fail(fmt.Errorf("couldn't join that repository: %w", err))
	}
	for _, args := range [][]string{
		{"update-ref", mainRef, origin},
		{"symbolic-ref", "HEAD", mainRef},
		{"read-tree", origin},
		{"checkout-index", "-a", "-f"},
	} {
		if _, err := d.repo.Run(args...); err != nil {
			return fail(err)
		}
	}
	if err := writeJSON(env.identityPath(), id); err != nil {
		return fail(err)
	}
	return d, nil
}

// CheckInit returns the error that stops Init before it reaches the repository, so the
// command line can check before it creates one.
func CheckInit(env Env) error {
	if _, err := os.Stat(env.identityPath()); err == nil {
		return fmt.Errorf("Agent Hangar is already set up on this machine, in %s. Run hangar status to see its library, or hangar uninstall first to set it up again", env.Dir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// A library folder without an identity is left by an earlier setup, and may hold edits
	// nobody accepted that the tools still read.
	entries, err := os.ReadDir(env.libraryDir())
	if len(entries) > 0 {
		return fmt.Errorf("%s is left from an earlier setup and may hold edits nobody accepted. Move it somewhere else, then run hangar init again", env.libraryDir())
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (d *Hangar) firstCommit() (string, error) {
	ix, err := d.newIndex("")
	if err != nil {
		return "", err
	}
	defer ix.close()
	if err := ix.put(manifest.File, manifest.New().Encode(), false); err != nil {
		return "", err
	}
	tree, err := ix.tree()
	if err != nil {
		return "", err
	}
	return d.commitTree(tree, nil, message("Start the library", map[string]string{"Kind": "other"}), d.owner())
}

// withAccessHint adds the usual fix when git couldn't reach repoURL. It reads all of git's
// stderr, because the line that names the cause isn't always the one the error shows.
func withAccessHint(err error, repoURL string) error {
	var exit *gitx.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	said := strings.ToLower(exit.Stderr)
	hint := ""
	switch {
	case strings.Contains(said, "remote host identification has changed"):
		hint = "The host's SSH key changed since this machine last connected. Confirm the new key with the host's published keys before you remove the old one from known_hosts"
	case strings.Contains(said, "host key verification failed"):
		hint = "SSH doesn't trust this host's key yet. Connect once in a terminal and accept the key"
		if target := sshTarget(repoURL); target != "" {
			hint += ", such as with ssh -T " + target
		}
		hint += ", then run hangar init again"
	case strings.Contains(said, "permission denied (publickey)"):
		hint = "The host didn't accept an SSH key from this machine. Add this machine's SSH key to your account, or use the repository's https address"
	case strings.Contains(said, "could not read username"), strings.Contains(said, "could not read password"), strings.Contains(said, "authentication failed"):
		hint = "Git couldn't sign in over https. Set up a git credential helper, or use the repository's SSH address with an SSH key"
		if _, err := exec.LookPath("gh"); err == nil && hostOf(repoURL) == "github.com" {
			hint = "Git couldn't sign in over https. Sign in with gh auth login, then run gh auth setup-git so git uses that sign-in. Or use the repository's SSH address with an SSH key"
		}
	case strings.Contains(said, "repository not found"), strings.Contains(said, "does not appear to be a git repository"),
		strings.Contains(said, "does not exist"):
		hint = "Check the address, and that the account this machine signs in with has access to the repository"
	default:
		return err
	}
	return hinted{err, hint}
}

// hinted is an error followed by the sentence that names its fix.
type hinted struct {
	err  error
	hint string
}

// git's own line often ends with a full stop already.
func (h hinted) Error() string { return strings.TrimSuffix(h.err.Error(), ".") + ". " + h.hint }
func (h hinted) Unwrap() error { return h.err }

func hostOf(repoURL string) string {
	if parsed, err := url.Parse(repoURL); err == nil {
		return parsed.Hostname()
	}
	return ""
}

// sshTarget is the user and host to try ssh with for an SSH address, or "".
func sshTarget(repoURL string) string {
	if parsed, err := url.Parse(repoURL); err == nil && parsed.Scheme == "ssh" {
		target := parsed.Hostname()
		if parsed.User != nil {
			target = parsed.User.Username() + "@" + target
		}
		// known_hosts keeps a key per port.
		if port := parsed.Port(); port != "" {
			target = "-p " + port + " " + target
		}
		return target
	}
	// The scp form, such as git@github.com:you/library.git.
	if target, _, found := strings.Cut(repoURL, ":"); found && !strings.Contains(target, "/") && !strings.Contains(repoURL, "://") {
		return target
	}
	return ""
}
