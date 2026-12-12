package hangar

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/place"
)

// ChangeID names a waiting change: the machine it is on and the library item it touches.
func ChangeID(machine, item string) string { return machine + ":" + item }

func splitChangeID(id string) (machine, item string, err error) {
	machine, item, found := strings.Cut(id, ":")
	if !found || machine == "" || item == "" {
		return "", "", fmt.Errorf("%q isn't a change id. Run hangar changes to list them", id)
	}
	return machine, item, nil
}

// request is a decision made on one machine for another machine to carry out.
type request struct {
	Action  string    `json:"action"` // discard, keep-local or offer
	Item    string    `json:"item"`
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	Batch   string    `json:"batch,omitempty"`
}

func (d *Hangar) readRequests(machine string) []request {
	data, found := d.show(requestsRef(machine), "requests.json")
	if !found {
		return nil
	}
	var list []request
	_ = json.Unmarshal(data, &list)
	return list
}

// Send the whole selection for this machine in one push so it can't start
// discarding before the rest arrive. On each retry, leave any decision on
// a newer version alone and tell the caller which items we skipped.
func (d *Hangar) sendRequests(machine string, add ...request) ([]string, error) {
	ref := requestsRef(machine)
	at := d.env.Now().UTC()
	var batch string
	if len(add) > 0 && add[0].Action == "discard" {
		batch = rand.Text()
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := d.fetch(); err != nil {
			return nil, fmt.Errorf("couldn't reach the repository, so the decision wasn't sent: %w", err)
		}
		state, _ := d.readState(machine)
		var newer []string
		var ready []request
		replaced := make(map[string]bool)
		for _, req := range add {
			if req.Version != "" {
				if p, waiting := findPending(state.Pending, req.Item); !waiting || p.Version != req.Version {
					newer = append(newer, req.Item+" on "+state.Name)
					continue
				}
			}
			req.At, req.Batch = at, batch
			ready = append(ready, req)
			replaced[req.Item] = true
		}
		if len(ready) == 0 {
			return newer, nil
		}
		old := d.rev(ref)
		list := slices.DeleteFunc(d.readRequests(machine), func(r request) bool { return replaced[r.Item] })
		if sent, err := d.pushRequests(ref, old, append(list, ready...)); sent || err != nil {
			return newer, err
		}
	}
	return nil, errors.New("couldn't send the decision because the repository kept changing. Try again")
}

// A failed lease leaves the newer queue for the next fetch.
func (d *Hangar) pushRequests(ref, old string, list []request) (bool, error) {
	var commit string
	if len(list) > 0 {
		content, _ := json.MarshalIndent(list, "", "  ")
		var err error
		commit, err = d.fileCommit("requests.json", content)
		if err != nil {
			return false, err
		}
	}
	if _, err := d.repo.Run("push", "--quiet", "--force-with-lease="+ref+":"+old, "origin", commit+":"+ref); err != nil {
		return false, nil
	}
	if commit == "" {
		_, err := d.repo.Run("update-ref", "-d", ref)
		return true, err
	}
	_, err := d.repo.Run("update-ref", ref, commit)
	return true, err
}

// runRequests applies decisions only to the versions they name. A failed
// discard can leave some files restored and others edited, so survey again.
func (d *Hangar) runRequests(l *local, s survey) (resurvey bool, failed []string) {
	ref := requestsRef(d.id.ID)
	old := d.rev(ref)
	if old == "" {
		return false, nil
	}
	list := d.readRequests(d.id.ID)
	retry := make(map[string]bool)
	var batches [][]pendingItem
	batchIndex := make(map[string]int)
	for _, req := range list {
		if req.Action == "offer" {
			resurvey = d.offerHere(req.Item, l) || resurvey
			continue
		}
		p, waiting := findPending(s.State.Pending, req.Item)
		if !waiting || p.Version != req.Version || decidable(p, req.Action) != nil {
			continue
		}
		switch req.Action {
		case "discard":
			// Without a batch ID we cannot tell which requests were sent together.
			i, known := batchIndex[req.Batch]
			if !known || req.Batch == "" {
				i = len(batches)
				batchIndex[req.Batch] = i
				batches = append(batches, nil)
			}
			batches[i] = append(batches[i], p)
		case "keep-local":
			if err := d.keepHere(p, l); err != nil {
				retry[p.Item] = true
				failed = append(failed, fmt.Sprintf("couldn't carry out the decision on %s that was made on another machine: %v.", p.Item, err))
			} else {
				resurvey = true
			}
		}
	}
	for _, batch := range batches {
		// An incomplete selection needs a new decision. Leave the drafts open.
		if err := checkDiscardBatch(batch, s.State.Pending); err != nil {
			failed = append(failed, fmt.Sprintf("another machine requested an incomplete discard: %v.", err))
			continue
		}
		resurvey = true
		if err := d.discardHere(batch, l); err != nil {
			for _, p := range batch {
				retry[p.Item] = true
			}
			failed = append(failed, fmt.Sprintf("couldn't finish the discard requested by another machine: %v.", err))
		}
	}
	// A completed decision must not run again if the same draft reappears.
	if len(retry) == 0 || len(retry) < len(list) {
		remaining := slices.DeleteFunc(list, func(r request) bool { return !retry[r.Item] })
		_, _ = d.pushRequests(ref, old, remaining)
	}
	return resurvey, failed
}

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

// destinations lists where item sits in this machine's targets.
func (d *Hangar) destinations(item string, l local) map[string]string {
	kind, _ := kindOf(item)
	_, rest, _ := strings.Cut(item, "/")
	out := map[string]string{}
	for _, t := range d.targets(l) {
		switch kind {
		case "instructions":
			out[t.ID] = t.Layout.InstructionsPath(t.Dir)
		case "skill":
			out[t.ID] = filepath.Join(t.Layout.SkillsPath(t.Dir), rest)
		case "agent":
			if dir := t.Layout.AgentsPath(t.Dir); dir != "" {
				out[t.ID] = filepath.Join(dir, rest)
			}
		}
	}
	return out
}

// decidable says why a decision can't be carried out on a change, or nil when it can. The
// machine making the decision checks it too, so it never sends one that can't be done.
func decidable(p pendingItem, action string) error {
	switch {
	case action == "discard" && p.Origin == "found" && !p.InLibrary:
		return fmt.Errorf("%s isn't in the library, so there is nothing to replace it with. Keep it on that machine only, or add it to the library.", p.Item)
	case action == "keep-local" && p.Origin != "found" && p.InLibrary && p.Base != "":
		return fmt.Errorf("%s is the library's own file, edited in place, so it can't stay on one machine only. Discard the edit, or give this target its own copy first.", p.Item)
	case action == "keep-local" && p.Origin != "found":
		return fmt.Errorf("%s is new in the library folder, so it can't stay on one machine only. Accept it or discard it.", p.Item)
	}
	return nil
}

// Check every staged entry and save every edit before resetting the first one.
func (d *Hangar) discardHere(items []pendingItem, l *local) error {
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
		return d.checkAndReplaceFound(items, l)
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
		if err := d.checkAndReplaceFound(items, l); err != nil {
			return err
		}
		for i, p := range edits {
			if err := live.discardEdit(p, backups[i]); err != nil {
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
		err = errors.New("the previous discard lost its lock")
	} else {
		err = r.resume(live)
	}
	if err != nil {
		err = fmt.Errorf("%w. Check git diff --cached in %s for the staged draft of %s", err, d.Folder(), r.Item)
	}
	changed, check := r.checkParked(d)
	if check != nil {
		return errors.Join(err, check)
	}
	if changed {
		err = errors.Join(err, staleChange("%s changed during the discard. Look at it again, then decide", r.Item))
	}
	if removeErr := os.Remove(journal); removeErr != nil {
		return errors.Join(err, removeErr)
	}
	ix := &index{d: d, path: filepath.Join(filepath.Dir(live.path), r.Index)}
	ix.close()
	return errors.Join(err, os.RemoveAll(ix.stage()))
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
		_, statErr := root.Lstat(file.installed)
		file.done = statErr == nil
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
	if sha256.Sum256(data) != r.Before {
		if current, err := live.entriesHash(); err == nil && current == r.After {
			return nil // The reset was already published.
		}
		return errors.New("the Git index changed during the discard")
	}
	ix := &index{d: live.d, path: filepath.Join(filepath.Dir(live.path), r.Index)}
	if _, stat := os.Lstat(ix.path); errors.Is(stat, fs.ErrNotExist) {
		if current, err := live.entriesHash(); err == nil && current == r.After {
			return nil
		}
	}
	ready, err := ix.entriesHash()
	if err != nil || ready != r.After {
		return errors.New("the Git index changed during the discard")
	}
	files, err := live.d.stagedFiles(item)
	if err != nil || len(files) > 0 && !live.d.placer.HasFiles("discarded-staged/"+item, files) {
		return errors.New("couldn't verify the staged copy in backup.zip")
	}
	if _, err := ix.run(nil, "diff", "--quiet", "--cached", "HEAD", "--", item); err != nil {
		return fmt.Errorf("the prepared reset of %s no longer matches the library", item)
	}
	if err := r.apply(live.d); err != nil {
		return err
	}
	if _, err := ix.run(nil, "diff", "--quiet", "--", item); err != nil {
		return fmt.Errorf("the interrupted checkout of %s didn't finish", item)
	}
	if live.d.rev("HEAD:"+item) == "" {
		if _, err := os.Lstat(live.d.libraryPath(item)); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the interrupted discard of %s didn't finish", item)
		}
	}
	return live.publishReset(ix, r.Before)
}

func (live *index) publishReset(ix *index, before [sha256.Size]byte) error {
	data, err := place.ReadRegularFile(live.path)
	if err != nil || sha256.Sum256(data) != before {
		return errors.New("the Git index changed during the discard. Check git diff --cached before trying again")
	}
	owner, err := os.Lstat(live.d.libraryPath(".git/hangar-discard"))
	lock, lockErr := os.Lstat(live.path + ".lock")
	if err != nil || lockErr != nil || !os.SameFile(owner, lock) {
		return errors.New("the discard lost its Git index lock. Check git diff --cached before trying again")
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
func (d *Hangar) checkAndReplaceFound(items []pendingItem, l *local) error {
	var copies []*place.Replacement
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
			copies = append(copies, r)
			if dest != p.source && !place.SameContent(dest, p.source) {
				return staleChange("%s changed. Look at it again, then decide", p.Item)
			}
		}
	}
	if err := d.checkDiscardVersions(items); err != nil {
		return err
	}
	for _, r := range copies {
		if err := r.Apply(); err != nil {
			return err
		}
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
func (live *index) discardEdit(p pendingItem, backup place.SavedEdit) error {
	data, err := place.ReadRegularFile(live.path)
	if err != nil {
		return err
	}
	ix := &index{d: live.d, path: live.path + ".discard-" + rand.Text()}
	if err := createFile(ix.path, data, 0o600); err != nil {
		return err
	}
	defer func() {
		if _, err := os.Lstat(live.d.libraryPath(".git/hangar-discard.json")); errors.Is(err, fs.ErrNotExist) {
			ix.close()
		}
	}()
	if _, err := ix.run(nil, "reset", "--quiet", "HEAD", "--", p.Item); err != nil {
		return err
	}
	if err := ix.restoreEdit(p, backup); err != nil {
		return err
	}
	// A post-checkout hook can fail after the files were installed. The
	// reset still has to be published. Never publish the hook's own git add.
	if p.InLibrary {
		hook := index{d: ix.d, path: filepath.Join(ix.stage(), "index")}
		head := ix.d.rev("HEAD")
		_, err = hook.run(nil, "hook", "run", "--ignore-missing", "post-checkout", "--", head, head, "0")
	}
	return errors.Join(err, live.finishDiscard())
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
		r.Checkout.Files = append(r.Checkout.Files, moveFile{Path: []byte(path), Before: before[path]})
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
				return fmt.Errorf("the prepared library copy of %s is missing", file.Path)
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

// keepHere stops offering a file this machine has of its own. It stays where it is.
func (d *Hangar) keepHere(p pendingItem, l *local) error {
	if err := decidable(p, "keep-local"); err != nil {
		return err
	}
	if !slices.Contains(l.KeepLocal, p.Item) {
		l.KeepLocal = append(l.KeepLocal, p.Item)
	}
	if l.KeptOn == nil {
		l.KeptOn = map[string][]string{}
	}
	l.KeptOn[p.Item] = append(l.KeptOn[p.Item], p.LiveOn...)
	return nil
}

// offerHere undoes a keep, so the file waits for a decision again.
func (d *Hangar) offerHere(item string, l *local) bool {
	before := len(l.KeepLocal)
	l.KeepLocal = slices.DeleteFunc(l.KeepLocal, func(kept string) bool { return kept == item })
	delete(l.KeptOn, item)
	return len(l.KeepLocal) != before
}

// OfferAgain undoes KeepLocal for one file on one machine. Another machine carries it out
// at its next sync.
func (d *Hangar) OfferAgain(machine, item string) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	if machine != d.id.ID {
		_, err := d.sendRequests(machine, request{Action: "offer", Item: item})
		return err
	}
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	if !d.offerHere(item, &l) {
		return fmt.Errorf("%s isn't kept on this machine only", item)
	}
	if err := d.saveLocal(l); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// StaleChangeError means a change moved on or stopped waiting before a decision.
type StaleChangeError struct{ error }

func staleChange(format string, args ...any) error {
	return &StaleChangeError{fmt.Errorf(format, args...)}
}

// decide runs one decision per change id. A change on this machine is handled now. A
// change on another machine is sent to it, and that machine carries it out at its next sync.
// Every change is checked before any is decided, so a refusal leaves them all waiting.
// Sending fetches newer reports, so a request carries the version that was checked. One
// whose machine reported a newer version meanwhile isn't sent, and the error names it.
func (d *Hangar) decide(ids []string, action string, versions map[string]string) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	if err := d.fetch(); err != nil {
		return fmt.Errorf("couldn't reach the repository, so nothing was changed: %w", err)
	}
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	// The command line can name one change twice, by its number and by its path.
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	// Refresh the list without running other queued decisions or auto mode.
	// Keep the original error even if we can't save the new report.
	failed := func(err error) error {
		here := func(id string) bool { return strings.HasPrefix(id, d.id.ID+":") }
		if action != "discard" || !slices.ContainsFunc(ids, here) {
			return err
		}
		if s, surveyErr := d.survey(&l); surveyErr == nil {
			_ = d.saveSurvey(&l, s)
		}
		return err
	}
	sends := map[string][]request{}
	for _, check := range []bool{true, false} {
		if err := d.decideEach(ids, action, versions, &l, sends, check); err != nil {
			return failed(err)
		}
	}
	var newer []string
	for _, machine := range slices.Sorted(maps.Keys(sends)) {
		skipped, err := d.sendRequests(machine, sends[machine]...)
		if err != nil {
			return failed(err)
		}
		newer = append(newer, skipped...)
	}
	if _, err := d.sync(); err != nil {
		return err
	}
	if len(newer) == 0 {
		return nil
	}
	names, them := strings.Join(newer, ", "), "it"
	if len(newer) > 1 {
		them = "them"
	}
	if len(newer) == len(ids) {
		return staleChange("%s changed after you opened %s, so nothing was decided", names, them)
	}
	return staleChange("%s changed after you opened %s, so this decision wasn't sent for %s. The rest were decided", names, them, them)
}

// decideEach checks each change, and with check false decides each one on this machine. A
// change on another machine goes into sends, for decide to send once every change passed.
func (d *Hangar) decideEach(ids []string, action string, versions map[string]string, l *local, sends map[string][]request, check bool) error {
	var discards, pending []pendingItem
	for _, id := range ids {
		machine, item, err := splitChangeID(id)
		if err != nil {
			return err
		}
		if machine != d.id.ID {
			if !check {
				continue
			}
			state, known := d.readState(machine)
			p, waiting := findPending(state.Pending, item)
			if !known || !waiting {
				return staleChange("%s is no longer waiting on that machine", item)
			}
			// An older Agent Hangar reports no version for a held change, and then the
			// decision could land on whatever the file holds when that machine carries it out.
			if p.Version == "" {
				return fmt.Errorf("%s on %s has no version to decide on. Update Agent Hangar on %s and let it sync, then decide", item, state.Name, state.Name)
			}
			// The report can be older than the library, so ask the library itself, the way
			// that machine does: a skill counts only with its SKILL.md file.
			p.InLibrary = d.rev(originRef+":"+item) != ""
			if kind, name := kindOf(item); kind == "skill" {
				lib, _ := d.accepted(originRef)
				p.InLibrary = lib.Skills[name]
			}
			if err := decidable(p, action); err != nil {
				return err
			}
			if seen, _, _ := strings.Cut(versions[id], ":"); versions[id] != "" && seen != p.Version {
				return staleChange("%s changed on %s after you opened it. Look at it again, then decide", item, state.Name)
			}
			if action == "discard" {
				selected := func(child string) bool {
					_, ok := slices.BinarySearch(ids, ChangeID(machine, child))
					return ok
				}
				if err := checkDiscardChildren(p, state.Pending, selected); err != nil {
					return err
				}
			}
			sends[machine] = append(sends[machine], request{Action: action, Item: item, Version: p.Version})
			continue
		}
		s, err := d.survey(l)
		if err != nil {
			return err
		}
		p, waiting := findPending(s.State.Pending, item)
		if !waiting {
			return staleChange("%s is no longer waiting on this machine", item)
		}
		if seen, _, _ := strings.Cut(versions[id], ":"); versions[id] != "" && seen != p.Version {
			return staleChange("%s changed after you opened it. Look at it again, then decide", item)
		}
		switch {
		case check:
			err = decidable(p, action)
		case action == "discard":
			pending = s.State.Pending
			discards = append(discards, p)
			continue
		default:
			err = d.keepHere(p, l)
		}
		if err != nil {
			return err
		}
		if !check {
			if err := d.saveLocal(*l); err != nil {
				return err
			}
		}
	}
	if len(discards) > 0 {
		if err := checkDiscardBatch(discards, pending); err != nil {
			return err
		}
		if err := d.discardHere(discards, l); err != nil {
			return err
		}
		return d.saveLocal(*l)
	}
	return nil
}

// Discard restores library edits and replaces a machine's own copies with the library's.
func (d *Hangar) Discard(ids []string, versions map[string]string) error {
	return d.decide(ids, "discard", versions)
}

// KeepLocal leaves files a machine has of its own on that machine only.
func (d *Hangar) KeepLocal(ids []string, versions map[string]string) error {
	return d.decide(ids, "keep-local", versions)
}

func findPending(list []pendingItem, item string) (pendingItem, bool) {
	for _, p := range list {
		if p.Item == item {
			return p, true
		}
	}
	return pendingItem{}, false
}

// Actor is who accepts a change.
type Actor string

const (
	Owner Actor = "owner"
	Auto  Actor = "auto"
)

// Accept puts waiting changes into the library, one commit each so each can be rolled
// back alone. versions, when given, maps a change id to the version the owner looked at,
// and a change whose content or library copy moved on since then is refused.
func (d *Hangar) Accept(ids []string, versions map[string]string) error {
	return d.acceptAll(ids, versions, false)
}

// AcceptSeparate takes an instructions file a machine has of its own, where the library
// assigns that tool a different one, and adds it to the library under its own name for
// the tools it was found on. The library's file and every other machine stay as they are.
func (d *Hangar) AcceptSeparate(ids []string, versions map[string]string) error {
	return d.acceptAll(ids, versions, true)
}

func (d *Hangar) acceptAll(ids []string, versions map[string]string, separate bool) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	var picks []pick
	seen, items := map[string]bool{}, map[string]bool{}
	for _, id := range ids {
		machine, item, err := splitChangeID(id)
		if err != nil {
			return err
		}
		if seen[id] {
			continue
		}
		if items[item] && !separate {
			return fmt.Errorf("%s has more than one change in this selection, so nothing was accepted. Accept one of them, then look at the others again", item)
		}
		seen[id], items[item] = true, true
		picks = append(picks, pick{machine, item, versions[id]})
	}
	if err := d.accept(picks, Owner, separate); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// pick is one change to accept, with the version the owner saw, or "" for any.
type pick struct{ machine, item, version string }

// accept commits each pick on top of the one before and pushes them together, so a
// selection goes in whole or not at all. Each is judged as the owner saw it: against the
// library from before the selection, and against one survey of this machine.
func (d *Hangar) accept(picks []pick, by Actor, separate bool) error {
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	err = d.publish(&l, func(base string) (string, error) {
		var own *survey
		head := base
		withManifest := slices.ContainsFunc(picks, func(pk pick) bool { return pk.item == manifest.File })
		for _, pk := range picks {
			commit, err := d.acceptOne(&l, &own, base, head, pk, by, separate, withManifest)
			if err != nil {
				if len(picks) > 1 {
					err = fmt.Errorf("%w. Nothing in this selection was accepted", err)
				}
				return "", err
			}
			if commit != "" {
				head = commit
			}
		}
		if head == base {
			return "", nil
		}
		return head, nil
	})
	if err != nil {
		return err
	}
	return d.saveLocal(l)
}

// acceptOne commits one pick on head. It checks the pick against base, the library the
// owner saw, and against own, this machine's survey, which it takes on first use.
func (d *Hangar) acceptOne(l *local, own **survey, base, head string, pk pick, by Actor, separate, withManifest bool) (string, error) {
	machine, item, version := pk.machine, pk.item, pk.version
	offered, library, _ := strings.Cut(version, ":")
	var p pendingItem
	var source, from string
	var targets []api.Target
	waiting := false
	if machine == d.id.ID {
		if *own == nil {
			s, err := d.survey(l)
			if err != nil {
				return "", err
			}
			*own = &s
		}
		p, waiting = findPending((*own).State.Pending, item)
		source, from, targets = (*own).Snapshot, d.id.Name, (*own).State.Targets
		// The library took this offer after this machine last moved, maybe to roll it back.
		if _, took := d.taken(machine, d.head(), base); took[item+"@"+p.Version] {
			waiting = false
		}
	} else {
		state, _ := d.readState(machine)
		p, waiting = findPending(state.Pending, item)
		source, from, targets = d.rev(pendingRef(machine)), state.Name, state.Targets
		// The library took this offer after the machine last reported.
		if _, took := d.taken(machine, state.Head, base); took[item+"@"+p.Version] {
			waiting = false
		}
	}
	switch {
	case !waiting:
		return "", staleChange("%s is no longer waiting. It may have been accepted or discarded already", item)
	case p.Held:
		return "", fmt.Errorf("%s can't be accepted: %s", item, firstFailure(p))
	case source == "":
		return "", fmt.Errorf("%s hasn't been uploaded by %s yet. Try again after its next sync", item, from)
	case version != "" && offered != p.Version:
		return "", staleChange("%s changed on %s after you opened it. Look at it again, then accept", item, from)
	case version != "" && d.rev(base+":"+item) != library:
		return "", staleChange("the library's copy of %s changed after you opened it, so the diff you read is out of date. Look at it again, then accept", item)
	}
	// The report and the upload are two refs. Copy only the content the report describes.
	if uploaded := d.rev(source + ":" + item); uploaded != p.Version && (uploaded != "" || p.Version != "deleted") {
		return "", fmt.Errorf("%s's report and its upload of %s are out of step. Try again after its next sync", from, item)
	}
	if by == Auto {
		// The mode can have changed since this machine looked: fetched again, or on a retry.
		if m, _ := d.readManifest(base); m.Mode != manifest.ModeAuto {
			return "", fmt.Errorf("%s now needs a person: the mode changed", item)
		}
	}
	// The report can be older than the library, so ask the library itself.
	p.InLibrary = d.rev(head+":"+item) != ""
	kind, name := kindOf(item)
	// A new instructions file is assigned in the manifest. The owner's manifest edit could
	// assign the same tool, and one would quietly win.
	if assigns := separate || (kind == "instructions" && p.Origin == "found" && !p.InLibrary); assigns && withManifest {
		return "", fmt.Errorf("%s and the edit to %s can both set which instructions file a tool reads. Accept %s on its own first", item, manifest.File, manifest.File)
	}
	if separate {
		return d.acceptSeparate(head, source, machine, from, p, targets)
	}
	// A different machine or an earlier pick in this batch may have added the name.
	if !p.InLibrary && p.Version != "deleted" && item != manifest.File {
		if err := d.checkCase(head, item, nil); err != nil {
			return "", err
		}
	}
	subject := fmt.Sprintf("Accept %s from %s", item, from)
	switch {
	case p.Version == "deleted":
		subject = fmt.Sprintf("Delete %s, as %s did", item, from)
	case p.Origin == "found" && !p.InLibrary:
		subject = fmt.Sprintf("Add %s from %s", item, from)
	}
	who := d.owner()
	if by == Auto {
		who.Name = "Agent Hangar (auto)"
	}
	text := message(subject, map[string]string{
		"Kind": "accept", "Machine": machine, "Item": item, "By": string(by), "Took": item + "@" + p.Version,
	})
	return d.commitOn(head, text, who, func(ix *index) error {
		if err := ix.copyItem(source, item); err != nil {
			return err
		}
		if kind != "instructions" || p.Origin != "found" || p.InLibrary {
			return nil
		}
		// A new instructions file is read by nothing until it is assigned. With no default
		// yet, the file a sync offered as default.md becomes it, in whatever order a
		// selection takes them. Any other stays with the targets it was found on.
		m, err := d.readManifest(head)
		if err != nil {
			return err
		}
		if m.Instructions.Default == "" && name == "default.md" {
			m.Instructions.Default = name
		} else {
			for _, id := range p.LiveOn {
				_ = m.SetInstructions("target", id, name)
			}
		}
		return ix.put(manifest.File, m.Encode(), false)
	})
}

func firstFailure(p pendingItem) string {
	for _, check := range p.Checks {
		if !check.OK {
			return check.Detail
		}
	}
	return "it didn't pass its checks"
}

// acceptSeparate commits a machine's own instructions file under a new name and points the
// tools it was found on at it.
func (d *Hangar) acceptSeparate(base, source, machine, from string, p pendingItem, targets []api.Target) (string, error) {
	kind, _ := kindOf(p.Item)
	content, uploaded := d.show(source, p.Item)
	if kind != "instructions" || p.Origin != "found" || !p.InLibrary || !uploaded || len(p.LiveOn) == 0 {
		return "", fmt.Errorf("%s can't be added as a separate file. That is for an instructions file a machine has of its own while the library assigns it a different one", p.Item)
	}
	stem := slug(from)
	for _, t := range targets {
		if t.ID == p.LiveOn[0] {
			stem += "-" + slug(t.Tool)
			if !t.Standard {
				stem = slug(from) + "-" + slug(t.Name)
			}
		}
	}
	names, err := d.libraryNames(base, "instructions/")
	if err != nil {
		return "", err
	}
	name := stem + ".md"
	taken := func(other string) bool { return strings.EqualFold(other, "instructions/"+name) }
	for n := 2; slices.ContainsFunc(names, taken); n++ {
		name = fmt.Sprintf("%s-%d.md", stem, n)
	}
	m, err := d.readManifest(base)
	if err != nil {
		return "", err
	}
	for _, id := range p.LiveOn {
		if err := m.SetInstructions("target", id, name); err != nil {
			return "", err
		}
	}
	text := message(fmt.Sprintf("Add instructions/%s from %s", name, from), map[string]string{
		"Kind": "accept", "Machine": machine, "Item": "instructions/" + name, "By": string(Owner), "Took": p.Item + "@" + p.Version,
	})
	return d.commitOn(base, text, d.owner(), func(ix *index) error {
		if err := ix.put("instructions/"+name, content, false); err != nil {
			return err
		}
		return ix.put(manifest.File, m.Encode(), false)
	})
}

// autoAccept takes eligible edits after the quiet period and reports the next time to check.
func (d *Hangar) autoAccept(s survey) (accepted bool, recheck time.Time, err error) {
	for _, p := range s.State.Pending {
		if p.Origin != "edit" || p.Held || p.Item == manifest.File {
			continue
		}
		passed := true
		for _, check := range p.Checks {
			passed = passed && check.OK
		}
		stale := d.rev(s.State.Head+":"+p.Item) != p.Base
		if !passed || stale {
			continue
		}
		if due := p.latest.Add(d.env.Quiet); d.env.Now().Before(due) {
			if recheck.IsZero() || due.Before(recheck) {
				recheck = due
			}
			continue
		}
		// Bound to the accepted version the edit was made on, so a newer one is never replaced.
		if err := d.accept([]pick{{d.id.ID, p.Item, offerVersion(p.Version, p.Base)}}, Auto, false); err == nil {
			accepted = true
		} else if errors.Is(err, errApplying) {
			return accepted, recheck, err
		}
	}
	return accepted, recheck, nil
}

// readState returns another machine's last report.
func (d *Hangar) readState(machine string) (machineState, bool) {
	var state machineState
	if machine == d.id.ID {
		return state, readJSON(d.statePath(), &state) == nil
	}
	data, found := d.show(stateRef(machine), "state.json")
	if !found || json.Unmarshal(data, &state) != nil {
		return state, false
	}
	return state, true
}
