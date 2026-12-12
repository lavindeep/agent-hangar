package hangar

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
)

func checkDiscardBatch(items, pending []pendingItem) error {
	selected := func(item string) bool {
		_, ok := findPending(items, item)
		return ok
	}
	for _, p := range items {
		if err := checkDiscardChildren(p, pending, selected); err != nil {
			return err
		}
	}
	return nil
}

// Restoring a file that became a folder also resets every draft under it.
func checkDiscardChildren(p pendingItem, pending []pendingItem, selected func(string) bool) error {
	if p.Origin == "found" {
		return nil
	}
	for _, child := range pending {
		if child.Origin != "found" && strings.HasPrefix(child.Item, p.Item+"/") && !selected(child.Item) {
			return fmt.Errorf("to discard %s, select %s too", p.Item, child.Item)
		}
	}
	return nil
}

func (d *Hangar) discardHere(items []pendingItem, l *local) error {
	return d.discardBatch(items, l, nil)
}

// Check every staged entry and save every edit before resetting the first one.
// Forget completed requests even if a later checkout or hook fails. A new
// save of the same bytes must not inherit the old discard.
func (d *Hangar) discardBatch(items []pendingItem, l *local, retry map[string]bool) error {
	var edits []pendingItem
	selected := make(map[string]bool)
	for _, p := range items {
		if err := decidable(p, "discard"); err != nil {
			return err
		}
		if p.Origin != "found" {
			edits = append(edits, p)
			selected[p.Item] = true
		}
	}
	if len(edits) == 0 {
		return d.checkAndReplaceFound(items, l, retry)
	}
	// A folder in place of a library file can be listed with its children.
	// Check every version, but save and restore that tree only once.
	parents := make(map[string]string)
	edits = slices.DeleteFunc(edits, func(p pendingItem) bool {
		for i := range p.Item {
			if p.Item[i] == '/' {
				if selected[p.Item[:i]] {
					return true
				}
				parents[p.Item[:i]] = p.Item
			}
		}
		return false
	})
	staged := make(map[string][]place.SavedFile)
	err := d.withLockedIndex(func(live *index) error {
		// Resetting a child also evicts a file staged at a parent path.
		paths, err := d.stagedDiff("--name-only", "-z", "--no-renames", "--diff-filter=d")
		if err != nil {
			return err
		}
		for path := range strings.SplitSeq(paths, "\x00") {
			if child, ok := parents[path]; ok {
				return fmt.Errorf("save and unstage %s before you discard %s", path, child)
			}
		}
		for _, p := range edits {
			files, err := d.stagedFiles(p.Item)
			if err != nil {
				return fmt.Errorf("couldn't back up the staged version of %s, so it was left alone: %w", p.Item, err)
			}
			// Staged-only descendants don't have a row the owner can select.
			for _, file := range files {
				path := p.Item + file.Suffix
				if !selected[itemOf(path)] {
					return fmt.Errorf("save and unstage %s before you discard %s", path, p.Item)
				}
			}
			staged[p.Item] = files
		}
		backups := make([]place.SavedEdit, len(edits))
		for i, p := range edits {
			check, err := d.saveEdit(p)
			if err != nil {
				return err
			}
			backups[i] = check
			if files := staged[p.Item]; len(files) > 0 {
				if err := d.placer.SaveFiles("discarded-staged/"+p.Item, files); err != nil {
					return fmt.Errorf("couldn't back up the staged version of %s, so it was left alone: %w", p.Item, err)
				}
			}
		}
		if err := d.checkAndReplaceFound(items, l, retry); err != nil {
			return err
		}
		for i, p := range edits {
			applied, err := live.discardEdit(p, backups[i])
			if applied && len(retry) != 0 {
				delete(retry, p.Item)
				for path := range selected {
					if strings.HasPrefix(path, p.Item+"/") {
						delete(retry, path)
					}
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	remaining, err := d.localEdits()
	if err != nil {
		return err
	}
	for _, entry := range remaining {
		// Clutter stayed on purpose and is never a change.
		if selected[itemOf(entry.Path)] && !hasIgnoredPart(entry.Path) {
			return staleChange("%s changed during the discard. Look at it again, then decide", entry.Path)
		}
	}
	return nil
}

// Keep Git writers out through the whole batch. The lock stays linked to
// our marker even as each completed checkout publishes a new index.
func (d *Hangar) withLockedIndex(edit func(*index) error) (err error) {
	path, err := d.repo.Run("rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	owner := d.libraryPath(".git/hangar-discard")
	if _, err := os.Lstat(owner + ".json"); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the previous discard did not finish. Check %s.json before retrying", owner)
	}
	if err := createFile(owner, nil, 0o600); err != nil {
		return err
	}
	defer func() {
		if releaseErr := d.releaseDiscardLock(); releaseErr != nil {
			err = errors.Join(err, releaseErr)
		}
	}()
	if err := os.Link(owner, path+".lock"); err != nil {
		return fmt.Errorf("couldn't lock the library's Git index. Wait for Git to finish and try again: %w", err)
	}
	return edit(&index{d: d, path: path})
}

// Only the hard link proves an interrupted discard owns this lock. Git
// may already have replaced it with a lock of its own.
func (d *Hangar) releaseDiscardLock() error {
	owner := d.libraryPath(".git/hangar-discard")
	ours, err := os.Lstat(owner)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !ours.Mode().IsRegular() || ours.Size() != 0 {
		return fmt.Errorf("check the unexpected file at %s before trying again", owner)
	}
	path, err := d.repo.Run("rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	lock := path + ".lock"
	current, err := os.Lstat(lock)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	owned := err == nil && os.SameFile(current, ours)
	recovery := (&index{d: d, path: path}).finishDiscard()
	if _, err := os.Lstat(owner + ".json"); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(recovery, errors.New("keep the unfinished discard and its lock until recovery completes"))
	}
	if owned {
		current, err = os.Lstat(lock)
		if err != nil || !os.SameFile(current, ours) {
			return errors.Join(recovery, errors.New("the Git index lock changed during the discard"))
		}
		if err := os.Remove(lock); err != nil {
			return errors.Join(recovery, err)
		}
	}
	return errors.Join(recovery, os.Remove(owner))
}

// Record which reset was ready before checkout. Git can refresh timestamps
// during checkout, so compare the entries of the prepared index.
type discardReset struct {
	Item          []byte
	Index         string
	Before, After [sha256.Size]byte
	Checkout      move
	Dirs          [][]byte
}

func (ix *index) entriesHash() ([sha256.Size]byte, error) {
	entries, err := ix.d.repo.Raw(ix.cmd(nil), "ls-files", "--stage", "-z")
	return sha256.Sum256(entries), err
}

// The same record finishes a normal discard and one interrupted between a
// file rename and publication of the Git index.
func (live *index) finishDiscard() error {
	d := live.d
	journal := d.libraryPath(".git/hangar-discard.json")
	var r discardReset
	err := readJSON(journal, &r)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !r.valid(live.path) {
		return fmt.Errorf("check the unexpected file at %s before trying again", journal)
	}
	owner, err := os.Lstat(d.libraryPath(".git/hangar-discard"))
	lock, lockErr := os.Lstat(live.path + ".lock")
	if err != nil || lockErr != nil || !os.SameFile(owner, lock) {
		err = staleChange("the previous discard lost its lock")
	} else {
		err = r.resume(live)
	}
	if err != nil {
		var stale *StaleChangeError
		if !errors.As(err, &stale) {
			// A failed read proves nothing about the reset. Keep the
			// prepared index, journal and lock for the next attempt.
			return fmt.Errorf("couldn't finish discarding %s. Run hangar sync to retry: %w", r.Item, err)
		}
		err = fmt.Errorf("%w. Check git diff --cached in %s for the staged draft of %s", err, d.Folder(), r.Item)
	}
	changed, check := r.checkParked(d)
	if check != nil {
		return errors.Join(err, check)
	}
	if changed {
		err = errors.Join(err, staleChange("%s changed during the discard. Look at it again, then decide", r.Item))
	}
	// Keep the old inodes through the entire batch. An editor may still
	// save through an open handle after the index has been published.
	dir := d.libraryPath(".git/hangar-discarded")
	if mkErr := os.MkdirAll(dir, 0700); mkErr != nil {
		return errors.Join(err, mkErr)
	}
	if moveErr := os.Rename(journal, filepath.Join(dir, r.Index)); moveErr != nil {
		return errors.Join(err, moveErr)
	}
	ix := &index{d: d, path: filepath.Join(filepath.Dir(live.path), r.Index)}
	ix.close()
	return err
}

// The next run checks the originals again before freeing them, just as it
// does after advancing the library. One batch can leave several checkouts.
func (d *Hangar) settleDiscards() error {
	if err := d.placer.SettleReplacements(); err != nil {
		return err
	}
	dir := d.libraryPath(".git/hangar-discarded")
	records, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, record := range records {
		path := filepath.Join(dir, record.Name())
		var r discardReset
		if err := readJSON(path, &r); err != nil || r.Index != record.Name() || !r.valid("index") {
			return fmt.Errorf("check the unexpected discard record at %s before trying again", path)
		}
		if _, err := r.checkParked(d); err != nil {
			return err
		}
		if err := os.RemoveAll(d.libraryPath(".git/" + r.Index + ".files")); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (r discardReset) valid(live string) bool {
	item := string(r.Item)
	if item == "" || filepath.Base(r.Index) != r.Index || !strings.HasPrefix(r.Index, filepath.Base(live)+".discard-") {
		return false
	}
	within := func(path string) bool {
		name := filepath.FromSlash(path)
		return filepath.IsLocal(name) && filepath.Clean(name) == name && filepath.ToSlash(name) == path &&
			!strings.EqualFold(strings.Split(path, "/")[0], ".git") && (path == item || strings.HasPrefix(path, item+"/"))
	}
	for _, file := range r.Checkout.Files {
		if !within(string(file.Path)) {
			return false
		}
	}
	for _, dir := range r.Dirs {
		if !within(string(dir)) {
			return false
		}
	}
	return within(item)
}

// A save through an open editor handle can reach the original even after
// its replacement is visible. Recover that save before retiring the stage.
func (r discardReset) checkParked(d *Hangar) (bool, error) {
	root, err := os.OpenRoot(d.repo.Dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var saved bool
	for i, file := range r.Checkout.Files {
		file.locations(filepath.Join(".git", r.Index+".files"), i)
		installed, statErr := root.Lstat(file.installed)
		if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
			return false, statErr
		}
		file.done = statErr == nil
		// Restoring the first editor's draft can leave a second editor
		// writing into the displaced checkout through an open handle.
		if file.done && file.InstalledVersion != "" {
			path := string(file.Path)
			now, err := root.Lstat(filepath.FromSlash(path))
			if err != nil || !os.SameFile(installed, now) {
				name := filepath.Join(d.repo.Dir, file.installed)
				version, err := place.SavedVersion(name)
				if err != nil {
					return false, err
				}
				if version != file.InstalledVersion {
					if err := d.placer.SaveAs(name, "interrupted-edits/"+path); err != nil {
						return false, err
					}
					saved = true
				}
			}
		}
		changed, err := d.checkOriginal(root, r.Checkout, file)
		if err != nil {
			return false, err
		}
		saved = saved || changed
	}
	return saved, nil
}

func (r discardReset) resume(live *index) error {
	item := string(r.Item)
	data, err := place.ReadRegularFile(live.path)
	if err != nil {
		return err
	}
	ix := &index{d: live.d, path: filepath.Join(filepath.Dir(live.path), r.Index)}
	_, stat := os.Lstat(ix.path)
	if sha256.Sum256(data) != r.Before || errors.Is(stat, fs.ErrNotExist) {
		current, err := live.entriesHash()
		if err != nil {
			return err
		}
		if current == r.After {
			return nil // The reset was already published.
		}
		return staleChange("the Git index changed during the discard")
	}
	if stat != nil {
		return stat
	}
	ready, err := ix.entriesHash()
	if err != nil {
		return err
	}
	if ready != r.After {
		return staleChange("the Git index changed during the discard")
	}
	files, err := live.d.stagedFiles(item)
	if err != nil {
		return err
	}
	if len(files) > 0 && !live.d.placer.HasFiles("discarded-staged/"+item, files) {
		return staleChange("couldn't verify the staged copy in backup.zip")
	}
	// git diff --quiet returns 1 for a real difference. A command failure
	// must leave the journal in place, even if the files look restored.
	verify := func(message string, args ...string) error {
		diff := append([]string{"diff", "--quiet"}, args...)
		_, err := ix.run(nil, append(diff, "--no-ext-diff", "--no-textconv", "--", item)...)
		var exit *gitx.ExitError
		if errors.As(err, &exit) && exit.Code == 1 {
			return staleChange(message, item)
		}
		return err
	}
	if err := verify("the prepared reset of %s no longer matches the library", "--cached", "HEAD"); err != nil {
		return err
	}
	if err := r.apply(live.d); err != nil {
		// Once checkout reports a refusal, a later permission change
		// must not silently discard what the owner was told stayed put.
		if errors.Is(err, fs.ErrPermission) {
			return staleChange("couldn't replace %s: %v", item, err)
		}
		return err
	}
	if err := verify("the interrupted checkout of %s didn't finish"); err != nil {
		return err
	}
	if !slices.ContainsFunc(r.Checkout.Files, func(f moveFile) bool { return !f.Remove }) {
		if _, err := os.Lstat(live.d.libraryPath(item)); err == nil {
			return staleChange("the interrupted discard of %s didn't finish", item)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return live.publishReset(ix, r.Before)
}

func (live *index) publishReset(ix *index, before [sha256.Size]byte) error {
	data, err := place.ReadRegularFile(live.path)
	if err != nil {
		return err
	}
	if sha256.Sum256(data) != before {
		return staleChange("the Git index changed during the discard")
	}
	owner, err := os.Lstat(live.d.libraryPath(".git/hangar-discard"))
	lock, lockErr := os.Lstat(live.path + ".lock")
	if err != nil || lockErr != nil || !os.SameFile(owner, lock) {
		return staleChange("the discard lost its Git index lock")
	}
	return os.Rename(ix.path, live.path)
}

// An editor can save between the survey and the backup, including while a
// previous queued discard runs. Check the version again after saving, then
// check each copy against its backup just before replacing it.
func (d *Hangar) checkDiscardVersions(items []pendingItem) error {
	current := make([]pendingItem, len(items))
	for i, p := range items {
		current[i] = pendingItem{Item: p.Item, Origin: p.Origin, Held: p.Held, source: p.source}
	}
	if _, err := d.snapshot("HEAD", current); err != nil {
		return err
	}
	for i, p := range items {
		if current[i].Version != p.Version {
			return staleChange("%s changed. Look at it again, then decide", p.Item)
		}
	}
	return nil
}

// Prepare all found copies and check the whole selection before changing any file.
func (d *Hangar) checkAndReplaceFound(items []pendingItem, l *local, retry map[string]bool) error {
	copies := make(map[string][]*place.Replacement)
	for _, p := range items {
		if p.Origin != "found" {
			continue
		}
		dests := d.destinations(p.Item, *l)
		for _, id := range p.LiveOn {
			dest, known := dests[id]
			if !known {
				continue
			}
			r, err := d.placer.PrepareReplace(dest, d.libraryPath(p.Item))
			if err != nil {
				return err
			}
			defer r.Close()
			copies[p.Item] = append(copies[p.Item], r)
			if dest != p.source && !place.SameContent(dest, p.source) {
				return staleChange("%s changed. Look at it again, then decide", p.Item)
			}
		}
	}
	if err := d.checkDiscardVersions(items); err != nil {
		return err
	}
	for _, p := range items {
		if p.Origin != "found" {
			continue
		}
		for _, r := range copies[p.Item] {
			if err := r.Apply(); err != nil {
				return err
			}
		}
		delete(retry, p.Item)
	}
	return nil
}

func (d *Hangar) saveEdit(p pendingItem) (place.SavedEdit, error) {
	path := d.libraryPath(p.Item)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return place.SavedEdit{}, nil
	} else if err != nil {
		return place.SavedEdit{}, fmt.Errorf("couldn't check %s, so it was left alone: %w", p.Item, err)
	}
	var skip func(string) bool
	if p.InLibrary {
		skip = d.skipClutter(p.Item)
	}
	check, err := d.placer.SaveEdit(path, "discarded-edits/"+p.Item, skip)
	if err != nil {
		return place.SavedEdit{}, fmt.Errorf("couldn't back up %s, so it was left alone: %w", p.Item, err)
	}
	return check, nil
}

// Publish each reset separately so a later failure leaves earlier resets intact.
func (live *index) discardEdit(p pendingItem, backup place.SavedEdit) (bool, error) {
	data, err := place.ReadRegularFile(live.path)
	if err != nil {
		return false, err
	}
	ix := &index{d: live.d, path: live.path + ".discard-" + rand.Text()}
	if err := createFile(ix.path, data, 0o600); err != nil {
		return false, err
	}
	defer func() {
		if _, err := os.Lstat(live.d.libraryPath(".git/hangar-discard.json")); errors.Is(err, fs.ErrNotExist) {
			ix.close()
		}
	}()
	// A post-index-change hook could stage unrelated edits in the index we publish.
	if _, err := ix.run(nil, "-c", "core.hooksPath=/dev/null", "reset", "--quiet", "HEAD", "--", p.Item); err != nil {
		return false, err
	}
	if err := ix.restoreEdit(p, backup); err != nil {
		return false, err
	}
	// A post-checkout hook can fail after the files were installed. The
	// reset still has to be published. Never publish the hook's own git add.
	if p.InLibrary {
		hook := index{d: ix.d, path: filepath.Join(ix.stage(), "index")}
		head := ix.d.rev("HEAD")
		_, err = hook.run(nil, "hook", "run", "--ignore-missing", "post-checkout", "--", head, head, "0")
	}
	return true, errors.Join(err, live.finishDiscard())
}

func (ix *index) stage() string {
	return ix.d.libraryPath(".git/" + filepath.Base(ix.path) + ".files")
}

func (ix *index) restoreEdit(p pendingItem, backup place.SavedEdit) error {
	path, err := ix.d.repo.Run("rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	before, err := place.ReadRegularFile(path)
	if err != nil {
		return err
	}
	after, err := ix.entriesHash()
	if err != nil {
		return err
	}
	r := discardReset{Item: []byte(p.Item), Index: filepath.Base(ix.path), Before: sha256.Sum256(before), After: after}
	r.Checkout = move{To: ix.d.rev("HEAD"), Modes: true}
	if r.Checkout.To == "" {
		return errors.New("couldn't read the library commit before discarding")
	}
	if err := os.Mkdir(ix.stage(), 0700); err != nil {
		return err
	}
	recorded := false
	defer func() {
		if !recorded {
			os.RemoveAll(ix.stage()) // only Git's unpublished checkout
		}
	}()
	if err := r.prepare(ix, p, backup); err != nil {
		return err
	}
	if !backup.Matches(ix.d.libraryPath(p.Item)) {
		return staleChange("%s changed after it was backed up. Look at it again, then decide", p.Item)
	}
	if err := writeJSON(ix.d.libraryPath(".git/hangar-discard.json"), r); err != nil {
		return err
	}
	recorded = true
	return r.apply(ix.d)
}

// Prepare replacements without giving a filter or hook the index that will
// be published. All planned removals come from the backup, never a later scan.
func (r *discardReset) prepare(ix *index, p pendingItem, backup place.SavedEdit) error {
	d := ix.d
	root, err := os.OpenRoot(d.repo.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tracked := map[string]bool{}
	var paths []string
	if p.InLibrary {
		if err := createFile(ix.path+".lock", nil, 0600); err != nil {
			return err
		}
		data, err := place.ReadRegularFile(ix.path)
		if err != nil {
			return err
		}
		work := &index{d: d, path: filepath.Join(ix.stage(), "index")}
		if err := createFile(work.path, data, 0600); err != nil {
			return err
		}
		names, err := work.run(nil, "ls-files", "-z", "--", p.Item)
		if err != nil {
			return err
		}
		if names == "" {
			return staleChange("%s is no longer in the library. Look at it again, then decide", p.Item)
		}
		paths = strings.Split(strings.TrimSuffix(names, "\x00"), "\x00")
		for _, path := range paths {
			tracked[path] = true
		}
		prefix := filepath.ToSlash(filepath.Join(ix.stage(), "new")) + "/"
		if _, err := work.run([]byte(names), "checkout-index", "--prefix="+prefix, "-z", "--stdin"); err != nil {
			return err
		}
	}
	// A file may have become a folder, or vice versa. Remove only backed
	// up leaves and empty directories before installing the tracked files.
	before := map[string]string{}
	for suffix, version := range backup.Files {
		path := p.Item + suffix
		if version == "" {
			r.Dirs = append(r.Dirs, []byte(path))
			continue
		}
		if blockedParent(root, filepath.FromSlash(path)) {
			return staleChange("%s changed after the backup", path)
		}
		if !tracked[path] && p.InLibrary && d.inRepository(path) {
			continue
		}
		if tracked[path] {
			before[path] = version
		} else {
			r.Checkout.Files = append(r.Checkout.Files, moveFile{Path: []byte(path), Before: version, Remove: true})
		}
	}
	for _, path := range paths {
		version, err := place.SavedVersion(filepath.Join(ix.stage(), "new", filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		r.Checkout.Files = append(r.Checkout.Files, moveFile{Path: []byte(path), Before: before[path], InstalledVersion: version})
	}
	return nil
}

func (r discardReset) apply(d *Hangar) error {
	root, err := os.OpenRoot(d.repo.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	stage := filepath.Join(".git", r.Index+".files")
	for i := range r.Checkout.Files {
		file := &r.Checkout.Files[i]
		file.locations(stage, i)
		if file.Remove {
			if _, err := root.Lstat(file.parked); err == nil {
				continue
			}
		} else {
			if _, err := root.Lstat(file.installed); err == nil {
				continue
			}
			if info, err := root.Lstat(file.staged); err != nil || info.IsDir() {
				return staleChange("the prepared library copy of %s is missing", file.Path)
			}
			// Only an empty directory can be left after its children moved.
			name := filepath.FromSlash(string(file.Path))
			if info, err := root.Lstat(name); err == nil && info.IsDir() && !blockedParent(root, name) {
				if err := root.Remove(name); err != nil {
					return staleChange("%s still contains files. Check the folder before trying again", file.Path)
				}
			}
		}
		changed, err := d.applyFile(root, r.Checkout, file)
		if err != nil {
			return err
		}
		if changed {
			return staleChange("%s changed after the backup. Look at it again, then decide", file.Path)
		}
	}
	for _, dir := range slices.Backward(r.Dirs) {
		name := filepath.FromSlash(string(dir))
		if info, err := root.Lstat(name); err == nil && info.IsDir() && !blockedParent(root, name) {
			_ = root.Remove(name) // only if still empty
		}
	}
	return nil
}

func (d *Hangar) stagedDiff(args ...string) (string, error) {
	diff := []string{"diff", "--cached", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none"}
	return d.repo.Run(append(diff, args...)...)
}

// A file can change or disappear after git add. Read the staged blobs directly so
// checkout filters and line ending conversions can't change what goes in the backup.
func (d *Hangar) stagedFiles(item string) ([]place.SavedFile, error) {
	out, err := d.stagedDiff("--raw", "-z", "--no-abbrev", "--no-renames", "--diff-filter=d", "--", item)
	if err != nil || out == "" {
		return nil, err
	}
	var files []place.SavedFile
	var ids []string
	for out != "" {
		header, rest, _ := strings.Cut(out, "\x00")
		path, rest, ok := strings.Cut(rest, "\x00")
		out = rest
		fields := strings.Fields(header)
		if !ok || len(fields) != 5 || path != item && !strings.HasPrefix(path, item+"/") {
			return nil, fmt.Errorf("couldn't read the staged files for %s", item)
		}
		file := place.SavedFile{Suffix: strings.TrimPrefix(path, item)}
		switch fields[1] {
		case "100644":
			file.Mode = 0o644
		case "100755":
			file.Mode = 0o755
		case "120000":
			file.Mode = fs.ModeSymlink | 0o777
		default:
			return nil, fmt.Errorf("save and unstage %s before you discard this change", path)
		}
		files = append(files, file)
		ids = append(ids, fields[3])
	}
	blobs, err := d.repo.Blobs(ids)
	if err != nil {
		return nil, fmt.Errorf("couldn't read the staged copy of %s: %w", item, err)
	}
	for i, id := range ids {
		data, ok := blobs[id]
		if !ok {
			return nil, fmt.Errorf("couldn't read the staged copy of %s", item+files[i].Suffix)
		}
		files[i].Data = data
	}
	return files, nil
}

// Checkout can overwrite tracked files even inside ignored folders. If
// a folder replaces a tracked file, checkout removes the whole folder.
func (d *Hangar) skipClutter(item string) func(string) bool {
	out, err := d.repo.Raw(gitx.Cmd{}, "ls-tree", "-r", "-z", "--name-only", "HEAD", "--", item)
	if err != nil {
		return nil
	}
	root := d.libraryPath(item)
	tracked := map[string]bool{}
	for path := range strings.SplitSeq(string(out), "\x00") {
		if path == "" {
			continue
		}
		file := d.libraryPath(path)
		if info, err := os.Lstat(file); err == nil && info.IsDir() {
			return nil
		}
		for file != root && !tracked[file] {
			tracked[file] = true
			file = filepath.Dir(file)
		}
	}
	return func(file string) bool {
		if tracked[file] {
			return false
		}
		for dir := file; dir != root; dir = filepath.Dir(dir) {
			if name := filepath.Base(dir); name != ".git" && place.Ignored(name) {
				return true
			}
		}
		return false
	}
}
