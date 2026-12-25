package hangar

import (
	"context"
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
	return d.UninstallWith(unreachable, nil, nil)
}

// UninstallWith lets the command line stop sharing and the service after the checks.
// Cleanup returns the config lock's release function so no dashboard can write
// between cleanup and removal of the machine's identity.
func (d *Hangar) UninstallWith(unreachable bool, before func() error, cleanup func() (func(), error)) ([]string, error) {
	release, err := d.lockContext(context.Background(), true)
	if err != nil {
		return nil, err
	}
	defer release()
	l, err := d.checkedLocal()
	if err != nil {
		return nil, err
	}
	unlockService, err := d.LockService()
	if err != nil {
		return nil, err
	}
	defer unlockService()
	if before != nil {
		if err := before(); err != nil {
			return nil, err
		}
	}
	// An editor may have saved through a parked original while the service
	// stopped. Recheck it and retire the journal before copying any links.
	if err := d.settleDiscards(); err != nil {
		return nil, fmt.Errorf("couldn't check the previous discard: %w", err)
	}
	if err := d.settleCheckout(&l, true); err != nil {
		return nil, fmt.Errorf("couldn't finish the previous sync: %w", err)
	}
	problems, err := d.uninstall(l, unreachable)
	if err != nil || len(problems) != 0 {
		return problems, err
	}
	if cleanup != nil {
		unlock, err := cleanup()
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	return nil, d.removeIdentity()
}

func (d *Hangar) uninstall(l local, unreachable bool) ([]string, error) {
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
			settings.RemoveHooks(filepath.Join(t.Dir, t.Layout.Settings))
		case tools.Codex:
			settings.RemoveCodexHooks(filepath.Join(t.Dir, "hooks.json"), filepath.Join(t.Dir, t.Layout.Settings))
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
		return nil, nil
	}
	keep := func() ([]string, error) {
		if err := os.Rename(d.env.libraryDir(), d.KeptFolder()); err != nil {
			return []string{fmt.Sprintf("couldn't move %s to %s: %v.", d.env.libraryDir(), d.KeptFolder(), err)}, nil
		}
		return nil, nil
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
	// The backup sees only the files on disk. A stash, a version staged with git add, or a
	// commit the repository never got can hold more, so the clone is kept whole unless git
	// confirms there is none.
	_, stashErr := d.repo.Run("rev-parse", "--verify", "--quiet", "refs/stash")
	_, stagedErr := d.stagedDiff("--quiet")
	unpushed, unpushedErr := d.repo.Run("rev-list", "--max-count=1", "HEAD", "--branches", "--tags", "--not", originRef)
	if gitx.Code(stashErr) != 1 || stagedErr != nil || unpushed != "" || unpushedErr != nil {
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
	return nil, nil
}

// ErrUnreachable means Uninstall couldn't reach the repository, which may be gone, and
// changed nothing there. Uninstall(true) finishes without it.
var ErrUnreachable = errors.New("couldn't remove this machine from the repository, so the other machines still list it")

// KeptFolder is where Uninstall(true) moves the clone, out of the way of a later init.
func (d *Hangar) KeptFolder() string { return filepath.Join(d.env.Dir, "library-"+d.id.ID) }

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

// ignoredFiles lists the files git ignores in the clone, such as notes the owner keeps out
// of the library with a .gitignore. The clutter in excludes is left out.
func (d *Hangar) ignoredFiles() ([]string, error) {
	list := func(rules ...string) (map[string]bool, error) {
		out, err := d.repo.Raw(gitx.Cmd{}, append([]string{"ls-files", "-z", "--others", "--ignored"}, rules...)...)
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
func (d *Hangar) removeIdentity() error {
	for _, name := range []string{"state.json", "local.json", "machine.json"} {
		if err := os.Remove(filepath.Join(d.env.Dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
