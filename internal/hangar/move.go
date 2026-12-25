package hangar

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
)

// All moves run under the Hangar lock. Keep the old files here until
// the new commit is installed, so an interrupted update can be retried.
const moveStage = "hangar-move"

type move struct {
	From       string
	To         string
	Modes      bool
	Files      []moveFile
	Submodules [][]byte `json:",omitempty"` // gitlinks replaced by ordinary folders
}

type moveFile struct {
	Path             []byte // Git paths can contain bytes JSON strings would lose.
	Before           string
	InstalledVersion string `json:",omitempty"`
	Remove           bool
	Members          [][]byte `json:",omitempty"` // paths published together in a new skill folder

	staged    string // incoming Git checkout
	parked    string // previous file held until the move finishes
	installed string // incoming checkout after linking
	done      bool
}

func (file *moveFile) locations(stage string, i int) {
	file.parked = filepath.Join(stage, strconv.Itoa(i))
	file.staged = filepath.Join(stage, "new", filepath.FromSlash(string(file.Path)))
	file.installed = filepath.Join(stage, "done-"+strconv.Itoa(i))
}

// Bind this checkout to the full plan. A partial plan must never make
// missing files look like edits the owner made after the update.
func (m move) marker(machine string) string {
	data, _ := json.Marshal(m)
	return fmt.Sprintf("%s:%x", machine, sha256.Sum256(data))
}

func (d *Hangar) movePath() string  { return filepath.Join(d.env.Dir, "move.json") }
func (d *Hangar) stagePath() string { return filepath.Join(d.repo.Dir, ".git", moveStage) }

func gitVersion(mode, oid string, modes bool) string {
	if !modes && mode != "120000" {
		return oid
	}
	return mode + " " + oid
}

func (m move) parkedVersion(root *os.Root, name string) (string, error) {
	if m.From == "" {
		return place.SavedVersion(filepath.Join(root.Name(), name))
	}
	return m.version(root, name)
}

// Compute Git's blob ID in one pass without launching Git per file. Links
// store the path they point to, never the contents of the destination.
func (m move) version(root *os.Root, name string) (string, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || err == nil && info.IsDir() {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	h := sha1.New()
	if len(m.From) == sha256.Size*2 {
		h = sha256.New()
	}
	mode := "100644"
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := root.Readlink(name)
		if err != nil {
			return "", err
		}
		mode = "120000"
		fmt.Fprintf(h, "blob %d\x00%s", len(target), target)
	case info.Mode().IsRegular():
		f, err := root.Open(name)
		if err != nil {
			return "", err
		}
		defer f.Close()
		if info.Mode()&0100 != 0 {
			mode = "100755"
		}
		fmt.Fprintf(h, "blob %d\x00", info.Size())
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
		latest, err := root.Lstat(name)
		if err != nil || !os.SameFile(info, latest) || info.Size() != latest.Size() || info.Mode() != latest.Mode() || !info.ModTime().Equal(latest.ModTime()) {
			return "", fmt.Errorf("%s changed while it was being checked. Run hangar sync to retry", name)
		}
	default:
		return "", fmt.Errorf("%s isn't a regular file. Move it out of the library and run hangar sync", name)
	}
	return gitVersion(mode, hex.EncodeToString(h.Sum(nil)), m.Modes), nil
}

func (d *Hangar) moveLibrary(m move, remove, checkout []string, before map[string]string, l *local) error {
	if _, err := os.Stat(d.movePath()); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("a previous library update is still in progress. Run hangar sync to finish it")
	}
	// Publish a new skill with one directory rename. A link followed by a
	// receipt can't distinguish an immediate editor save from a different
	// local skill that appeared just before the first link.
	for _, path := range remove {
		m.Files = append(m.Files, moveFile{Path: []byte(path), Before: before[path], Remove: true})
	}
	folders := map[string]int{}
	for _, path := range checkout {
		item := itemOf(path)
		if strings.HasPrefix(item, "skills/") && path == item+"/SKILL.md" && before[path] == "" {
			if _, err := os.Lstat(d.libraryPath(item)); errors.Is(err, fs.ErrNotExist) {
				folders[item] = len(m.Files)
				m.Files = append(m.Files, moveFile{Path: []byte(item)})
			}
		}
	}
	for _, path := range checkout {
		if i, ok := folders[itemOf(path)]; ok {
			m.Files[i].Members = append(m.Files[i].Members, []byte(path))
		} else {
			m.Files = append(m.Files, moveFile{Path: []byte(path), Before: before[path]})
		}
	}
	dir := d.stagePath()
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	recorded := false
	defer func() {
		if !recorded {
			_ = d.cleanUnusedStage()
		}
	}()
	tmp := filepath.Join(dir, "owner.tmp")
	if err := os.WriteFile(tmp, []byte(m.marker(d.id.ID)), 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "owner")); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "index"), nil, 0600); err != nil {
		return err
	}
	if len(checkout) > 0 {
		ix, err := d.newIndex(m.To)
		if err != nil {
			return err
		}
		defer ix.close()
		prefix := filepath.ToSlash(filepath.Join(dir, "new")) + "/"
		cmd := ix.cmd([]byte(strings.Join(checkout, "\x00") + "\x00"))
		cmd.Env = append(cmd.Env, "GIT_ATTR_SOURCE="+m.To)
		if _, err = d.repo.RunWith(cmd, "checkout-index", "--prefix="+prefix, "-z", "--stdin"); err != nil {
			return err
		}
	}
	if err := d.saveLocal(*l); err != nil {
		return err
	}
	if err := writeJSON(d.movePath(), m); err != nil {
		return err
	}
	recorded = true
	return d.finishMove(m, l, false)
}

func (d *Hangar) resumeMove(keepOriginals bool) error {
	var m move
	err := readJSON(d.movePath(), &m)
	if errors.Is(err, fs.ErrNotExist) {
		return d.cleanUnusedStage()
	}
	if err != nil || m.From == "" || m.To == "" || m.From == m.To {
		return fmt.Errorf("couldn't read the interrupted library update. Restore %s from a backup before syncing", d.movePath())
	}
	if data, err := os.ReadFile(filepath.Join(d.stagePath(), "complete")); err == nil && string(data) == m.marker(d.id.ID) {
		return d.retireStage()
	}
	head := d.head()
	if head != m.From && head != m.To || d.rev(m.To+"^{commit}") != m.To {
		return fmt.Errorf("the library changed during an interrupted update. Check git status in %s before retrying", d.repo.Dir)
	}
	l, err := d.checkedLocal()
	if err != nil {
		return err
	}
	if head == m.From {
		if err := d.finishMove(m, &l, false); err != nil {
			return err
		}
	}
	// On the next lock, check the originals once more before freeing them.
	// An editor may have written to the old inode during the previous sync.
	checked := d.moveChecked()
	if err := d.endMove(m, &l); err != nil {
		return err
	}
	// Uninstall rechecks the files after the service has stopped.
	if checked && !keepOriginals {
		return d.retireStage()
	}
	return nil
}

func (d *Hangar) moveChecked() bool {
	_, err := os.Stat(filepath.Join(d.stagePath(), "checked"))
	return err == nil
}

// Keep the old files until the next survey, or the next move in an Auto
// batch. This is the last chance to notice a note in a deleted skill or a
// write through an editor handle that still points at the old file.
func (d *Hangar) settleCheckout(l *local, movingAgain bool) error {
	var m move
	err := readJSON(d.movePath(), &m)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || m.To == "" || d.head() != m.To {
		return fmt.Errorf("the library update has not finished. Run hangar sync to retry")
	}
	if !movingAgain && d.moveChecked() {
		return nil
	}
	if err := d.endMove(m, l); err != nil {
		return err
	}
	if movingAgain {
		return d.retireStage()
	}
	return nil
}

func (d *Hangar) endMove(m move, l *local) error {
	return d.finishMove(m, l, true)
}

// An interrupted checkout can hold the only copy of a draft. Without a
// journal, only a stage still being prepared or explicitly retired is safe.
func (d *Hangar) cleanUnusedStage() error {
	dir := d.stagePath()
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	complete, _ := os.ReadFile(filepath.Join(dir, "complete"))
	if strings.HasPrefix(string(complete), d.id.ID+":") {
		return removeStage(dir, files, "complete")
	}
	if len(files) == 1 && files[0].Name() == "owner.tmp" {
		return os.RemoveAll(dir)
	}
	for _, f := range files {
		switch f.Name() {
		case "owner", "index", "new":
		default:
			return fmt.Errorf("an unfinished checkout in %s is missing its plan. Restore %s before syncing", dir, d.movePath())
		}
	}
	if len(files) == 0 {
		return os.Remove(dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, "owner"))
	if err == nil && (strings.HasPrefix(string(data), d.id.ID+":") || len(files) == 1 && strings.HasPrefix(d.id.ID+":", string(data))) {
		return removeStage(dir, files, "owner")
	}
	return fmt.Errorf("couldn't identify the interrupted checkout in %s. Check the folder before syncing", dir)
}

// Always delete the marker last, even if preparation itself was interrupted.
func removeStage(dir string, files []os.DirEntry, marker string) error {
	for _, f := range files {
		if f.Name() != marker {
			if err := os.RemoveAll(filepath.Join(dir, f.Name())); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(filepath.Join(dir, marker)); err != nil {
		return err
	}
	return os.Remove(dir)
}

func (d *Hangar) retireStage() error {
	dir := d.stagePath()
	if err := os.Rename(filepath.Join(dir, "owner"), filepath.Join(dir, "complete")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Remove(d.movePath()); err != nil {
		return err
	}
	return d.cleanUnusedStage()
}

// Build the two-tree merge on a copy of the index. Renaming that copy into
// place records completion in the very operation that updates the index.
// A later git add, even of the original version, survives a restart.
func (d *Hangar) moveIndex(m move) error {
	dir := d.stagePath()
	owner := filepath.Join(dir, "owner")
	actual := filepath.Join(d.repo.Dir, ".git", "index")
	lock := actual + ".lock"
	id, err := os.ReadFile(owner)
	if err != nil || string(id) != m.marker(d.id.ID) {
		return fmt.Errorf("can't find this machine's interrupted checkout in %s. Restore that folder before syncing", dir)
	}
	ours, err := os.Stat(owner)
	if err != nil {
		return err
	}
	// A recovered lock must remain held until the receipt is durable,
	// otherwise a concurrent git add can replace the index we are testing.
	current, err := os.Stat(lock)
	owned := err == nil && os.SameFile(current, ours)
	next := filepath.Join(dir, "index")
	ready := filepath.Join(dir, "index-ready")
	indexed := filepath.Join(dir, "indexed")
	defer func() {
		// If the index moved but its receipt didn't, Git must leave
		// that inode in place for recovery to finish the rename.
		if _, err := os.Stat(ready); err == nil {
			if _, err := os.Stat(next); errors.Is(err, fs.ErrNotExist) {
				return
			}
		}
		if current, err := os.Stat(lock); err == nil && os.SameFile(current, ours) {
			os.Remove(lock)
		}
	}()
	if _, err := os.Stat(next); errors.Is(err, fs.ErrNotExist) {
		if info, err := os.Stat(indexed); err == nil && info.Mode().IsRegular() {
			return nil
		}
		// A stop immediately after the rename leaves both names pointing
		// to the same index. A missing source alone proves nothing.
		saved, e1 := os.Stat(ready)
		current, e2 := os.Stat(actual)
		if e1 == nil && e2 == nil && os.SameFile(saved, current) {
			return os.Rename(ready, indexed)
		}
		return fmt.Errorf("the prepared index is missing in %s. Restore the interrupted checkout before syncing", dir)
	} else if err != nil {
		return err
	}
	// Git honours index.lock. The link identifies our own lock if interrupted.
	if !owned {
		if err := os.Link(owner, lock); err != nil {
			return fmt.Errorf("couldn't lock the Git index in %s: %w", d.repo.Dir, err)
		}
	}
	data, err := os.ReadFile(actual)
	if errors.Is(err, fs.ErrNotExist) {
		original, openErr := d.newIndex(m.From)
		if openErr != nil {
			return openErr
		}
		defer original.close()
		data, err = os.ReadFile(original.path)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(next, data, 0600); err != nil {
		return err
	}
	// A crash inside read-tree may have left the private index locked.
	os.Remove(next + ".lock")
	ix := &index{d: d, path: next}
	if _, err := ix.run(nil, "read-tree", "-i", "-m", m.From, m.To); err != nil {
		// No file or index entry moved. Leave other operations available
		// while the owner decides what to do with conflicting staged drafts.
		if unlockErr := os.Remove(lock); unlockErr != nil {
			return unlockErr
		}
		if cleanErr := d.retireStage(); cleanErr != nil {
			return cleanErr
		}
		return fmt.Errorf("check git status in %s for staged changes, then run hangar sync: %w", d.repo.Dir, err)
	}
	if err := os.Remove(ready); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Link(next, ready); err != nil {
		return err
	}
	if err := os.Rename(next, actual); err != nil {
		return err
	}
	return os.Rename(ready, indexed)
}

// Always use the same path for a fresh move and for a retry. A file that
// was already installed belongs to the new version. A draft on an untouched
// path still belongs to the old one, even if another file arrived meanwhile.
func (d *Hangar) finishMove(m move, l *local, advanced bool) error {
	root, err := os.OpenRoot(d.repo.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// A submodule can have been checked out while the move was stopped.
	// Recheck its Git metadata even after some files have been installed.
	if !advanced {
		for _, path := range m.Submodules {
			if _, err := root.Lstat(filepath.Join(filepath.FromSlash(string(path)), ".git")); !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("the submodule at %s still has files. Move it aside and run hangar sync again", path)
			}
		}
	}
	stage := filepath.Join(".git", moveStage)
	pending, started, planned := map[string]bool{}, map[string]bool{}, map[string]bool{}
	restores := map[string]bool{} // files this move puts where there were none
	edited, whole := map[string]bool{}, map[string]bool{}
	installed := map[string]bool{}
	for i := range m.Files {
		file := &m.Files[i]
		path := string(file.Path)
		name := filepath.FromSlash(path)
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.EqualFold(strings.Split(filepath.ToSlash(name), "/")[0], ".git") {
			return fmt.Errorf("invalid path %q in %s", path, d.movePath())
		}
		file.locations(stage, i)
		item := itemOf(path)
		if len(file.Members) != 0 {
			pending[item] = true
			for _, child := range file.Members {
				planned[string(child)], restores[string(child)] = true, true
			}
			// Only the atomic publication consumes the whole staged folder.
			if _, err := root.Lstat(file.staged); errors.Is(err, fs.ErrNotExist) {
				if _, err := root.Lstat(file.installed); err != nil {
					return fmt.Errorf("missing checkout folder for %s. Restore %s before syncing: %w", path, d.stagePath(), err)
				}
				file.done, installed[item], started[item] = true, true, true
			} else {
				for _, child := range file.Members {
					if _, err := root.Lstat(filepath.Join(stage, "new", filepath.FromSlash(string(child)))); err != nil {
						return fmt.Errorf("missing checkout file for %s. Restore %s before syncing: %w", child, d.stagePath(), err)
					}
				}
			}
			continue
		}
		planned[path], restores[path] = true, !file.Remove && file.Before == ""
		if _, err := root.Lstat(file.parked); err == nil {
			started[item] = true
			file.done = file.Remove
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !file.Remove {
			_, err := root.Lstat(file.installed)
			if err == nil {
				file.done = true
				installed[item], started[item] = true, true
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			} else if src, err := root.Lstat(file.staged); err != nil {
				return fmt.Errorf("missing checkout file for %s. Restore %s before syncing: %w", path, d.stagePath(), err)
			} else if file.Before == "" && !started[item] {
				if dst, err := root.Lstat(name); err == nil && os.SameFile(src, dst) {
					started[item] = true
				}
			}
		}
		if item != "" {
			pending[item] = true
		}
	}
	// A note added even after the last removal must keep the skill whole.
	// A new local skill or a deleted folder must stay as the owner left it, unless this
	// move brings the skill back, such as after its deletion was rolled back.
	if !advanced && len(pending) != 0 {
		edits, err := d.localEdits()
		if err != nil {
			return err
		}
		for _, edit := range edits {
			item := itemOf(edit.Path)
			if !pending[item] || hasIgnoredPart(edit.Path) {
				continue
			}
			if !planned[edit.Path] {
				edited[item] = true
			}
			if whole[item] {
				continue
			}
			if edit.Path == item+"/SKILL.md" && edit.Status == "deleted" && !restores[edit.Path] && !removingSkill(m.Files, item) {
				_, err := root.Lstat(filepath.FromSlash(item))
				whole[item] = errors.Is(err, fs.ErrNotExist)
			} else if _, known := l.Seen[item]; !known && !started[item] && d.rev(m.From+":"+item) == "" {
				whole[item] = true
			}
		}
	}
	if err := d.moveIndex(m); err != nil {
		return err
	}
	if advanced {
		return d.finalizeMove(root, m, l, pending, planned)
	}
	for i := range m.Files {
		file := &m.Files[i]
		item := itemOf(string(file.Path))
		if installed[item] && strings.HasPrefix(item, "skills/") && !whole[item] {
			if _, err := root.Lstat(filepath.FromSlash(item)); errors.Is(err, fs.ErrNotExist) {
				whole[item] = true
			} else if err != nil {
				return err
			}
		}
		if whole[item] {
			edited[item] = true
			continue
		}
		if file.done && !file.Remove {
			continue
		}
		changed, err := d.applyFile(root, m, file)
		if err != nil {
			return err
		}
		if changed {
			edited[item] = true
			if !started[item] && !installed[item] && strings.HasPrefix(item, "skills/") && d.rev(m.From+":"+item) == "" {
				whole[item] = true
			}
		} else if !file.Remove {
			installed[item] = true
		}
	}
	for item := range edited {
		d.noticeItem(l, m.From, item)
	}
	if len(edited) > 0 {
		if err := d.saveLocal(*l); err != nil {
			return err
		}
	}
	if _, err := d.repo.Run("update-ref", mainRef, m.To, m.From); err != nil {
		return err
	}
	return nil
}

func removingSkill(files []moveFile, item string) bool {
	for _, file := range files {
		if file.Remove && string(file.Path) == item+"/SKILL.md" {
			return true
		}
	}
	return false
}

func (m move) removedSkill() bool {
	for _, f := range m.Files {
		if f.Remove && strings.HasSuffix(string(f.Path), "/SKILL.md") {
			return true
		}
	}
	return false
}

func (d *Hangar) orphanedNote(edit statusEntry) bool {
	if edit.Status != "added" || !strings.HasPrefix(edit.Path, "skills/") || hasIgnoredPart(edit.Path) {
		return false
	}
	_, err := os.Lstat(d.libraryPath(itemOf(edit.Path) + "/SKILL.md"))
	return errors.Is(err, fs.ErrNotExist)
}

// The survey can see a note that arrived after the checkout's last scan.
// Finish restoring its skill before taking the snapshot used for review.
func (d *Hangar) pendingEdits(l *local) ([]statusEntry, error) {
	edits, err := d.localEdits()
	if err != nil || len(edits) == 0 || !d.moveChecked() {
		return edits, err
	}
	for _, edit := range edits {
		if d.orphanedNote(edit) {
			var m move
			if err := readJSON(d.movePath(), &m); err != nil {
				return nil, err
			}
			if m.removedSkill() {
				if err := d.endMove(m, l); err != nil {
					return nil, err
				}
				return d.localEdits()
			}
			break
		}
	}
	return edits, nil
}

// The new HEAD now describes everything Hangar installed. A remaining
// change outside the plan was made locally. In particular, a late note
// in a deleted skill needs its original SKILL.md back before we report it.
func (d *Hangar) finalizeMove(root *os.Root, m move, l *local, pending, planned map[string]bool) error {
	changed := map[string]bool{}
	checked := d.moveChecked()
	if len(pending) != 0 && (!checked || m.removedSkill()) {
		edits, err := d.localEdits()
		if err != nil {
			return err
		}
		for _, edit := range edits {
			item := itemOf(edit.Path)
			// Once the first survey has run, ordinary edits belong to the
			// new checkout. Only a deleted skill missing its main file needs
			// the old version to make sense of new notes.
			if checked && (!removingSkill(m.Files, item) || !d.orphanedNote(edit)) {
				continue
			}
			if pending[item] && !hasIgnoredPart(edit.Path) && (!planned[edit.Path] || edit.Status == "added") {
				changed[item] = true
			}
		}
	}
	for _, file := range m.Files {
		// A stop during restoration can leave SKILL.md present but its
		// other files missing. Resume only our restore, never a new skill.
		path := string(file.Path)
		if file.Remove && file.done && strings.HasSuffix(path, "/SKILL.md") {
			item := itemOf(path)
			if seen, ok := l.Seen[item]; !ok || seen.Origin == "" {
				old, e1 := root.Lstat(file.parked)
				now, e2 := root.Lstat(filepath.FromSlash(path))
				if e1 == nil && e2 == nil && os.SameFile(old, now) {
					changed[item] = true
				}
			}
		}
		late, err := d.checkOriginal(root, m, file)
		if err != nil {
			return err
		}
		if late {
			changed[itemOf(string(file.Path))] = true
		}
	}
	for item := range changed {
		d.noticeItem(l, m.From, item)
	}
	// Record the original base before any restored file becomes visible.
	if len(changed) != 0 {
		if err := d.saveLocal(*l); err != nil {
			return err
		}
	}
	for item := range changed {
		if item == "" || d.rev(m.To+":"+item) != "" {
			continue
		}
		for _, file := range m.Files {
			if file.Remove && file.done && itemOf(string(file.Path)) == item {
				if err := file.restore(root); err != nil {
					return err
				}
			}
		}
	}
	if checked {
		return nil
	}
	// Keep at most one checkout. Its original files still have names
	// when the machine next checks for edits, even after a restart.
	dir := d.stagePath()
	return os.Link(filepath.Join(dir, "owner"), filepath.Join(dir, "checked"))
}

// Restoring a draft can leave another editor writing into the displaced
// checkout. Check its retained link before retiring either version.
func (d *Hangar) saveDisplaced(root *os.Root, m move, file moveFile) error {
	if !file.done || file.Remove || len(file.Members) != 0 {
		return nil
	}
	installed, err := root.Lstat(file.installed)
	if err != nil {
		return err
	}
	path := string(file.Path)
	if now, err := root.Lstat(filepath.FromSlash(path)); err == nil && os.SameFile(installed, now) {
		return nil
	}
	version, err := m.parkedVersion(root, file.installed)
	if err != nil {
		return err
	}
	if file.InstalledVersion != "" {
		if version == file.InstalledVersion {
			return nil
		}
	} else {
		file.parked = file.installed
		file.Before = d.entryAt(m.To, path, m.Modes)
		if version == file.Before || d.cleanCheckout(m.To, file, version) {
			return nil
		}
	}
	return d.placer.SaveAs(filepath.Join(root.Name(), file.installed), "interrupted-edits/"+path)
}

// Some editors hold the old file open while its name is replaced. A save
// through that handle changes the parked file, not the new working file.
// If both versions were edited, keep the working file and archive the other.
func (d *Hangar) checkOriginal(root *os.Root, m move, file moveFile) (bool, error) {
	if err := d.saveDisplaced(root, m, file); err != nil {
		return false, err
	}
	if file.Before == "" {
		return false, nil
	}
	prev, err := root.Lstat(file.parked)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	version, err := m.parkedVersion(root, file.parked)
	if err != nil {
		return false, err
	}
	edited := version != file.Before && !d.cleanCheckout(m.From, file, version)
	path := string(file.Path)
	name := filepath.FromSlash(path)
	later := file.parked + "-later"
	save := func(src string) error {
		return d.placer.SaveAs(filepath.Join(d.repo.Dir, src), "interrupted-edits/"+path)
	}

	// A previous pass may already have parked the working file. Finish
	// handling it even if the original editor has since reverted its save.
	saved, err := root.Lstat(later)
	if errors.Is(err, fs.ErrNotExist) {
		if !edited {
			return false, nil
		}
		if blockedParent(root, name) {
			return false, save(file.parked)
		}
		dst, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			if file.done && !file.Remove {
				// The deletion belongs to the new checkout. Backing up the
				// old handle must not give the deletion the old base.
				return false, save(file.parked)
			}
		} else if err != nil {
			return false, err
		} else if os.SameFile(prev, dst) {
			return true, nil
		} else {
			installed, check := root.Lstat(file.installed)
			if check != nil || !os.SameFile(installed, dst) {
				return true, save(file.parked)
			}
			// Inspect the actual inode moved, including an editor save
			// that happened after the check above.
			if err := root.Rename(name, later); err != nil {
				return false, err
			}
			saved, err = root.Lstat(later)
			if err != nil {
				return false, err
			}
		}
	} else if err != nil {
		return false, err
	}

	// Restore at most one draft. If the working name has been taken in
	// the meantime, leave it alone and archive the displaced drafts.
	restore := func(src string, info fs.FileInfo) error {
		candidate := file
		candidate.parked = src
		if err := candidate.restore(root); err != nil {
			return err
		}
		if now, err := root.Lstat(name); err != nil || !os.SameFile(info, now) {
			return save(src)
		}
		return nil
	}
	if saved == nil {
		return true, restore(file.parked, prev)
	}
	current, err := m.version(root, later)
	if err != nil {
		return false, err
	}
	next := moveFile{Path: file.Path, Before: d.entryAt(m.To, path, m.Modes), parked: later}
	if !edited || current != next.Before && !d.cleanCheckout(m.To, next, current) {
		if err := restore(later, saved); err != nil {
			return false, err
		}
		if edited {
			if err := save(file.parked); err != nil {
				return false, err
			}
		}
	} else if err := restore(file.parked, prev); err != nil {
		return false, err
	}
	// Only an unfinished restoration has a -later file. A later deletion
	// of the restored draft must stay deleted at the next check.
	return edited, root.Remove(later)
}

// Inspect the exact file we moved aside. Verifying the old name and then
// renaming over it would erase an editor save between the two operations.
func (d *Hangar) applyFile(root *os.Root, m move, file *moveFile) (bool, error) {
	path := string(file.Path)
	name := filepath.FromSlash(path)
	if blockedParent(root, name) {
		return true, nil
	}
	if strings.HasPrefix(file.Before, "160000 ") {
		if info, err := root.Lstat(name); err == nil && info.IsDir() {
			// An ordinary clone leaves an empty directory. A checked-out
			// submodule has files of its own and must stay in place.
			if err := root.Remove(name); err != nil {
				return true, nil
			}
		}
	} else if file.Before != "" {
		if _, err := root.Lstat(file.parked); errors.Is(err, fs.ErrNotExist) {
			info, err := root.Lstat(name)
			if errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir() {
				return true, nil
			}
			if err != nil {
				return false, err
			}
			if !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0 {
				return true, nil
			}
			if err := root.Rename(name, file.parked); err != nil {
				return false, err
			}
		} else if err != nil {
			return false, err
		}
		version, err := m.parkedVersion(root, file.parked)
		if err != nil {
			return false, err
		}
		if version != file.Before && !d.cleanCheckout(m.From, *file, version) {
			return true, file.restore(root)
		}
	}
	if file.Remove {
		file.done = true
		// A stop can fall between a rename and pruning a folder.
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			if info, err := root.Lstat(dir); err != nil || !info.IsDir() || root.Remove(dir) != nil {
				break
			}
		}
		return false, nil
	}
	if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return false, err
	}
	if len(file.Members) != 0 {
		owner := filepath.Join(".git", moveStage, "owner")
		if err := root.Link(owner, file.installed); err != nil && !errors.Is(err, fs.ErrExist) {
			return false, err
		}
		if err := root.Rename(file.staged, name); err != nil {
			if _, dstErr := root.Lstat(name); dstErr == nil {
				return true, nil
			}
			return false, err
		}
		return false, nil
	}
	// Link never replaces an existing name. If an editor got there first
	// its version stays. If we stopped after Link, finish the same install.
	if err := root.Link(file.staged, name); err != nil {
		src, srcErr := root.Lstat(file.staged)
		dst, dstErr := root.Lstat(name)
		if srcErr != nil || dstErr != nil {
			return false, err
		}
		if !os.SameFile(src, dst) {
			return true, nil
		}
	}
	return false, root.Rename(file.staged, file.installed)
}

// Git can check out CRLF for an LF blob, or a plain text file for a
// symlink. Ask Git only for the files whose raw bytes or type differ.
func (d *Hangar) cleanCheckout(from string, file moveFile, version string) bool {
	// A discard compares the original bytes with the saved draft. Git's
	// normalization applies only to files checked out from a commit.
	if from == "" {
		return false
	}
	if strings.HasPrefix(file.Before, "120000 ") && strings.TrimPrefix(version, "100644 ") == strings.TrimPrefix(file.Before, "120000 ") {
		links, _ := d.repo.Run("config", "--type=bool", "core.symlinks")
		return links == "false"
	}
	actualMode, _, hasMode := strings.Cut(version, " ")
	if hasMode {
		beforeMode, _, _ := strings.Cut(file.Before, " ")
		if actualMode != beforeMode || actualMode == "120000" {
			return false
		}
	}
	if info, err := os.Lstat(filepath.Join(d.repo.Dir, file.parked)); err != nil || !info.Mode().IsRegular() {
		return false
	}
	cmd := gitx.Cmd{Env: []string{"GIT_ATTR_SOURCE=" + from}}
	oid, err := d.repo.RunWith(cmd, "hash-object", "--path="+string(file.Path), "--", file.parked)
	return err == nil && gitVersion(actualMode, oid, hasMode) == file.Before
}

// Check every component. A symlink may lead to another folder inside the
// clone, and Windows uses the same error for a missing or non-directory parent.
func blockedParent(root *os.Root, name string) bool {
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		if info, err := root.Lstat(dir); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func (file moveFile) restore(root *os.Root) error {
	name := filepath.FromSlash(string(file.Path))
	if blockedParent(root, name) {
		return nil
	}
	if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	err := root.Link(file.parked, name)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}
