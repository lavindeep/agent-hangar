package hangar

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// Uninstall takes Agent Hangar out of this machine's tools and leaves them working without it.
// Each link into the library becomes a real copy of what the tool read through it, Agent
// Hangar's hooks leave each tool, and this machine's reports leave the repository, so the
// other machines stop listing it. Settings keys the library set stay. When all of that
// worked, edits that wait in the clone are saved to the backup, and the clone and this
// machine's identity go. It returns what it couldn't do, as sentences. unreachable skips the
// repository, for when it is gone or refuses this machine, and moves the clone, which may
// then hold the only copy of the library, to KeptFolder.
func (d *Hangar) Uninstall(unreachable bool) ([]string, error) {
	release, err := d.lock()
	if err != nil {
		return nil, err
	}
	defer func() {
		release()
		// Once this machine's identity is gone, there is nothing left for the lock to guard.
		if _, err := os.Stat(d.env.identityPath()); errors.Is(err, fs.ErrNotExist) {
			os.Remove(d.env.lockPath())
		}
	}()
	l, err := d.uninstallLocal()
	if err != nil {
		return nil, err
	}
	var problems []string
	settings := place.Settings{Placer: d.placer}
	for _, t := range d.targets(l) {
		paths := []string{t.Layout.InstructionsPath(t.Dir)}
		for _, dir := range []string{t.Layout.SkillsPath(t.Dir), t.Layout.AgentsPath(t.Dir)} {
			if dir == "" {
				continue
			}
			// The owner may have linked the whole folder into the library. Unlinking it first
			// leaves real entries for the loop below to pass over.
			paths = append(paths, dir)
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				problems = append(problems, fmt.Sprintf("couldn't read %s: %v.", d.placer.Show(dir), err))
			}
			for _, entry := range entries {
				paths = append(paths, filepath.Join(dir, entry.Name()))
			}
		}
		for _, path := range paths {
			if !d.placer.Owns(path) {
				continue
			}
			if err := place.Unlink(path); err != nil {
				problems = append(problems, fmt.Sprintf("couldn't replace the link at %s with a copy: %v.", d.placer.Show(path), err))
			}
		}
		switch t.Layout.Tool {
		case tools.Claude:
			settings.RemoveHooks(filepath.Join(t.Dir, "settings.json"))
		case tools.Codex:
			settings.RemoveCodexHooks(filepath.Join(t.Dir, "hooks.json"), filepath.Join(t.Dir, "config.toml"))
		case tools.Antigravity:
			// Sync doesn't write through a linked config folder, so uninstall has nothing there to take back.
			if path := filepath.Join(t.Dir, "config", "hooks.json"); d.placer.ForeignParent(t.Dir, path) == "" {
				settings.RemoveAntigravityHooks(path)
			}
		}
	}
	problems = append(problems, settings.Problems...)

	// A clone without .git is half removed by an earlier run, which had already saved its
	// edits and cleaned up the repository. In case it broke some other way, whatever is
	// left is saved under a name of its own, so it can't replace what an earlier run saved.
	if _, err := os.Stat(filepath.Join(d.repo.Dir, ".git")); errors.Is(err, fs.ErrNotExist) {
		if len(problems) > 0 {
			return problems, nil
		}
		if _, err := os.Stat(d.repo.Dir); err == nil {
			if err := d.placer.SaveAs(d.repo.Dir, fmt.Sprintf("library-remains-%d", d.env.Now().UnixNano())); err != nil {
				return []string{fmt.Sprintf("couldn't back up %s: %v.", d.repo.Dir, err)}, nil
			}
		}
		if err := os.RemoveAll(d.env.libraryDir()); err != nil {
			return []string{fmt.Sprintf("couldn't remove %s: %v.", d.env.libraryDir(), err)}, nil
		}
		return nil, d.removeIdentity(nil)
	}
	keep := func() ([]string, error) {
		if err := os.Rename(d.env.libraryDir(), d.KeptFolder()); err != nil {
			return []string{fmt.Sprintf("couldn't move %s to %s: %v.", d.env.libraryDir(), d.KeptFolder(), err)}, nil
		}
		return nil, d.removeIdentity(nil)
	}
	if unreachable {
		if len(problems) > 0 {
			return problems, nil
		}
		return keep()
	}
	if err := d.removeReports(); err != nil {
		if len(problems) == 0 {
			return nil, fmt.Errorf("%w: %v.", ErrUnreachable, err)
		}
		problems = append(problems, fmt.Sprintf("%v: %v.", ErrUnreachable, err))
	}
	if len(problems) > 0 {
		return problems, nil
	}
	// The backup sees only the files on disk. A stash, or a version staged with git add, can
	// hold more, so the clone is kept whole unless git confirms there is neither.
	_, stashErr := d.repo.Run("rev-parse", "--verify", "--quiet", "refs/stash")
	_, stagedErr := d.repo.Run("diff", "--cached", "--quiet", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none")
	if gitx.Code(stashErr) != 1 || stagedErr != nil {
		return keep()
	}
	edits, err := d.localEdits()
	if err != nil {
		return nil, err
	}
	var saves []string
	for _, edit := range edits {
		if edit.Status != "deleted" {
			saves = append(saves, edit.Path)
		}
	}
	ignored, err := d.ignoredFiles()
	if err != nil {
		return nil, err
	}
	// localEdits already lists the ignored files in items.
	for _, path := range ignored {
		if !slices.Contains(saves, path) {
			saves = append(saves, path)
		}
	}
	for _, path := range saves {
		if err := d.placer.SaveAs(filepath.Join(d.repo.Dir, filepath.FromSlash(path)), "library/"+path); err != nil {
			return []string{fmt.Sprintf("couldn't back up %s from the library folder: %v.", path, err)}, nil
		}
	}
	if err := os.RemoveAll(d.env.libraryDir()); err != nil {
		return []string{fmt.Sprintf("couldn't remove %s: %v.", d.env.libraryDir(), err)}, nil
	}
	return problems, d.removeIdentity(problems)
}

// ErrUnreachable means Uninstall couldn't reach the repository, which may be gone, and
// changed nothing there. Uninstall(true) finishes without it.
var ErrUnreachable = errors.New("couldn't remove this machine from the repository, so the other machines still list it")

// KeptFolder is where Uninstall(true) moves the clone, out of the way of a later init.
func (d *Hangar) KeptFolder() string { return filepath.Join(d.env.Dir, "library-"+d.id.ID) }

// CheckUninstall returns the error that would stop Uninstall before it changes anything,
// so the command line can check before it stops the background program.
func (d *Hangar) CheckUninstall() error {
	_, err := d.uninstallLocal()
	return err
}

// uninstallLocal reads local.json, which lists the tool folders the owner added. Without it
// their links and hooks would be left behind.
func (d *Hangar) uninstallLocal() (local, error) {
	var l local
	path := filepath.Join(d.env.Dir, "local.json")
	if err := readJSON(path, &l); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return l, fmt.Errorf("couldn't read %s: %v. It lists the tool folders you added, so uninstall stopped before changing anything. Fix the file, then run hangar uninstall again", path, err)
	}
	return l, nil
}

func (d *Hangar) removeReports() error {
	refs, err := d.repo.Run("ls-remote", "--refs", "origin", stateRef(d.id.ID), pendingRef(d.id.ID), requestsRef(d.id.ID))
	if err != nil {
		return err
	}
	args := []string{"push", "--quiet", "origin"}
	for _, line := range strings.Split(strings.TrimSpace(refs), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 {
			args = append(args, ":"+fields[1])
		}
	}
	if len(args) > 3 {
		_, err = d.repo.Run(args...)
	}
	return err
}

// ignoredFiles lists the files git ignores in the clone, or under paths, such as notes the
// owner keeps out of the library with a .gitignore. The clutter in excludes is left out.
func (d *Hangar) ignoredFiles(paths ...string) ([]string, error) {
	list := func(rules ...string) (map[string]bool, error) {
		args := append([]string{"--literal-pathspecs", "ls-files", "-z", "--others", "--ignored"}, rules...)
		out, err := d.repo.Raw(gitx.Cmd{}, append(append(args, "--"), paths...)...)
		files := map[string]bool{}
		for _, path := range strings.Split(string(out), "\x00") {
			if path != "" {
				files[path] = true
			}
		}
		return files, err
	}
	all, err := list("--exclude-standard")
	if err != nil {
		return nil, err
	}
	var rules []string
	for _, pattern := range strings.Fields(excludes) {
		rules = append(rules, "--exclude="+pattern)
	}
	clutter, err := list(rules...)
	if err != nil {
		return nil, err
	}
	var out []string
	for path := range all {
		if !clutter[path] {
			out = append(out, path)
		}
	}
	return out, nil
}

// removeIdentity goes last, so a run that stops early can be run again.
func (d *Hangar) removeIdentity(problems []string) error {
	if len(problems) > 0 {
		return nil
	}
	for _, name := range []string{"local.json", "state.json", "machine.json"} {
		if err := os.Remove(filepath.Join(d.env.Dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
