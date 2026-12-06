package hangar

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// Uninstall takes Agent Hangar out of this machine's tools and leaves them working without it.
// Each link into the library becomes a real copy of what the tool read through it, Agent
// Hangar's hooks leave each tool, and this machine's reports leave the repository, so the
// other machines stop listing it. Settings keys the library set stay. When all of that
// worked, edits that wait in the clone are saved to the backup, and the clone and this
// machine's identity go. It returns what it couldn't do, as sentences.
func (d *Hangar) Uninstall() ([]string, error) {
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
	var problems []string
	settings := place.Settings{Placer: d.placer}
	for _, t := range d.targets(d.loadLocal()) {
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
			settings.RemoveAntigravityHooks(filepath.Join(t.Dir, "config", "hooks.json"))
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
	refs, err := d.repo.Run("ls-remote", "--refs", "origin", stateRef(d.id.ID), pendingRef(d.id.ID), requestsRef(d.id.ID))
	if err == nil {
		args := []string{"push", "--quiet", "origin"}
		for _, line := range strings.Split(strings.TrimSpace(refs), "\n") {
			if fields := strings.Fields(line); len(fields) == 2 {
				args = append(args, ":"+fields[1])
			}
		}
		if len(args) > 3 {
			_, err = d.repo.Run(args...)
		}
	}
	if err != nil {
		problems = append(problems, fmt.Sprintf("couldn't remove this machine from the repository, so the other machines still list it: %v.", err))
	}
	if len(problems) > 0 {
		return problems, nil
	}
	edits, err := d.localEdits()
	if err != nil {
		return nil, err
	}
	for _, edit := range edits {
		if edit.Status == "deleted" {
			continue
		}
		if err := d.placer.SaveAs(filepath.Join(d.repo.Dir, filepath.FromSlash(edit.Path)), "library/"+edit.Path); err != nil {
			return []string{fmt.Sprintf("couldn't back up %s from the library folder: %v.", edit.Path, err)}, nil
		}
	}
	if err := os.RemoveAll(d.env.libraryDir()); err != nil {
		return []string{fmt.Sprintf("couldn't remove %s: %v.", d.env.libraryDir(), err)}, nil
	}
	return problems, d.removeIdentity(problems)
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
