package hangar

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
)

// Clutter that operating systems and interpreters leave in folders. Listed in the clone's
// own exclude file, so it never shows up as an edit and never enters the library.
const excludes = ".DS_Store\nThumbs.db\ndesktop.ini\n__pycache__/\nnode_modules/\n*.pyc\n"

// Init sets Agent Hangar up on this machine against a repository. An empty repository becomes a
// new library. A repository that already is one is joined. Either way the machine's own
// files are left exactly as they are: they show up as changes for the owner to decide on.
func Init(env Env, repoURL string) (*Hangar, error) {
	if err := gitx.CheckVersion(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(env.identityPath()); err == nil {
		return nil, fmt.Errorf("Agent Hangar is already set up on this machine, in %s", env.Dir)
	}
	if strings.TrimSpace(repoURL) == "" {
		return nil, errors.New("give the address of a private git repository to keep your library in")
	}
	if err := os.MkdirAll(env.Dir, 0o700); err != nil {
		return nil, err
	}
	library := env.libraryDir()
	if _, err := os.Stat(library); err == nil {
		// A clone left by a run that failed before it finished.
		if err := os.RemoveAll(library); err != nil {
			return nil, err
		}
	}
	if _, err := (gitx.Repo{}).Run("clone", "--quiet", "--no-checkout", "--", repoURL, library); err != nil {
		return nil, fmt.Errorf("couldn't clone %s: %w", repoURL, err)
	}
	fail := func(err error) (*Hangar, error) {
		os.RemoveAll(library)
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(library, ".git", "info", "exclude"), []byte(excludes), 0o644); err != nil {
		return fail(err)
	}
	id := identity{ID: newMachineID(), Name: shortHost(env.Host), Repo: repoURL, CreatedAt: env.Now().UTC()}
	d := newHangar(env, id)

	// The clone may carry branches under other names. Agent Hangar only ever uses main.
	_ = d.fetch()
	origin := d.rev(originRef)
	if origin == "" {
		if refs, _ := d.repo.Run("ls-remote", "--heads", "origin"); strings.TrimSpace(refs) != "" {
			return fail(errors.New("that repository has branches but no main branch. Agent Hangar keeps the library on main, and it won't take over a repository it didn't start. Use an empty repository"))
		}
		first, err := d.firstCommit()
		if err != nil {
			return fail(err)
		}
		if _, err := d.repo.Run("push", "--quiet", "origin", first+":"+mainRef); err != nil {
			// Another machine may have started the library a moment ago.
			if d.fetch() != nil || d.rev(originRef) == "" {
				return fail(fmt.Errorf("couldn't push the first commit to %s: %w", repoURL, err))
			}
		}
		if err := d.fetch(); err != nil {
			return fail(err)
		}
		origin = d.rev(originRef)
	}
	if _, found := d.show(origin, manifest.File); !found {
		return fail(fmt.Errorf("that repository's main branch has no %s, so it isn't an Agent Hangar library. Agent Hangar won't take over a repository it didn't start. Use an empty repository", manifest.File))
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
