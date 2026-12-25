package hangar

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
)

// The library clone is a normal checkout of main that Agent Hangar never commits in. Its
// working tree is always "the accepted commit, plus this machine's edits". Every commit
// is built with plumbing against a temporary index, so the owner's edits stay untouched.
//
// What other machines need to see travels as refs in the same repository:
//
//	refs/heads/main              the accepted library
//	refs/hangar/state/<id>       one machine's report, a commit holding state.json
//	refs/hangar/pending/<id>     one machine's waiting changes: main plus its edits
//	refs/hangar/requests/<id>    decisions made elsewhere for that machine to carry out

const (
	mainRef   = "refs/heads/main"
	originRef = "refs/remotes/origin/main"
)

func stateRef(machine string) string    { return "refs/hangar/state/" + machine }
func pendingRef(machine string) string  { return "refs/hangar/pending/" + machine }
func requestsRef(machine string) string { return "refs/hangar/requests/" + machine }

// contentRoots are the library paths Agent Hangar manages. Anything else in the repository,
// like a README, is the owner's and is left alone.
var contentRoots = []string{"instructions", "skills", "agents", "settings", "hangar.toml"}

// itemOf maps a library file path to the item it belongs to: one instructions file, one
// skill folder, one subagent file, one settings file, or the manifest. Empty for other paths.
func itemOf(path string) string {
	parts := strings.Split(path, "/")
	switch {
	case path == "hangar.toml":
		return path
	case len(parts) < 2:
		return ""
	case parts[0] == "skills":
		return parts[0] + "/" + parts[1]
	case parts[0] == "instructions", parts[0] == "agents", parts[0] == "settings":
		return path
	}
	return ""
}

func kindOf(item string) (kind, name string) {
	root, rest, _ := strings.Cut(item, "/")
	switch root {
	case "instructions":
		return "instructions", rest
	case "skills":
		return "skill", rest
	case "agents":
		return "agent", strings.TrimSuffix(rest, ".md")
	case "settings":
		return "settings", rest
	}
	return "manifest", item
}

func (d *Hangar) rev(name string) string {
	out, err := d.repo.Run("rev-parse", "--verify", "--quiet", name)
	if err != nil {
		return ""
	}
	return out
}

func (d *Hangar) head() string { return d.rev("HEAD") }

// A skill's tree includes the mode of each file. A single file's blob
// does not. Keep ordinary blob IDs compatible with existing reports.
func entryVersion(meta string) string {
	fields := strings.Fields(meta)
	if len(fields) != 3 {
		return ""
	}
	if fields[0] == "100755" {
		return fields[2] + "+x"
	}
	return fields[2]
}

func (d *Hangar) itemVersion(commit, item string) string {
	record, err := d.repo.Run("ls-tree", "-z", commit, "--", item)
	if err != nil {
		return ""
	}
	meta, _, _ := strings.Cut(record, "\t")
	return entryVersion(meta)
}

// An older report names only the blob. Restore its mode only from an
// upload that contains exactly those bytes.
func (p *pendingItem) restoreOfferMode(version int, uploaded string) {
	if version < 2 && uploaded == p.Version+"+x" {
		p.Version = uploaded
	}
}

// A blob-only report can predate a chmod or already include it. Check
// the history once per report. If the same file had both modes at this
// path, its base must match neither Git version.
func (d *Hangar) restoreReportModes(state *machineState) {
	if state.Version >= 2 {
		return
	}
	type lookup struct {
		item *pendingItem
		mode string
	}
	waiting := map[string]*lookup{}
	for i := range state.Pending {
		p := &state.Pending[i]
		if p.Origin == "edit" && fullCommit.MatchString(p.Base) && !strings.HasPrefix(p.Item, "skills/") {
			waiting[p.Item] = &lookup{item: p}
		}
	}
	if len(waiting) == 0 {
		return
	}
	var log string
	if fullCommit.MatchString(state.Head) {
		var err error
		log, err = d.repo.Run("log", "--format=", "--raw", "--no-abbrev", "--no-renames",
			"--full-history", "-m", "--root", "-z", state.Head, "--", "instructions", "agents", "settings", "hangar.toml")
		if err != nil {
			log = ""
		}
	}
	fields := strings.Split(log, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		match := waiting[fields[i+1]]
		if match == nil {
			continue
		}
		meta := strings.Fields(fields[i])
		if len(meta) != 5 || meta[3] != match.item.Base {
			continue
		}
		if match.mode != "" && match.mode != meta[1] {
			match.mode = "ambiguous"
		} else {
			match.mode = meta[1]
		}
	}
	for _, match := range waiting {
		switch match.mode {
		case "100644":
		case "100755":
			match.item.Base += "+x"
		default:
			match.item.Base += "+?"
		}
	}
}

func short(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

// show returns a file from a commit, and false when the commit has no such file.
func (d *Hangar) show(commit, path string) ([]byte, bool) {
	out, err := d.repo.Raw(gitx.Cmd{}, "cat-file", "blob", commit+":"+path)
	return out, err == nil
}

// fetch brings main and every machine's refs up to date.
func (d *Hangar) fetch() error {
	return d.fetchContext(d.network)
}

func (d *Hangar) fetchContext(ctx context.Context) error {
	_, err := d.repo.RunWith(gitx.Cmd{Context: ctx}, "fetch", "--prune", "--quiet", "origin",
		"+refs/heads/main:"+originRef, "+refs/hangar/*:refs/hangar/*")
	return d.outOfTime(err)
}

func (d *Hangar) push(args ...string) error {
	_, err := d.repo.RunWith(gitx.Cmd{Context: d.network}, append([]string{"push", "--quiet"}, args...)...)
	return d.outOfTime(err)
}

// outOfTime words an error the owner reads when a session start stops waiting.
func (d *Hangar) outOfTime(err error) error {
	if d.network != nil && errors.Is(err, context.DeadlineExceeded) {
		return errors.New("it didn't answer in the time a session start waits")
	}
	return err
}

// fetchedDigest uses the refs the machine actually saw, including its own pushes.
// Asking the remote again could count a change that arrived after the fetch.
func (d *Hangar) fetchedDigest() string {
	out, err := d.repo.Run("for-each-ref", "--format=%(objectname)%09%(refname)", originRef, "refs/hangar/")
	if err != nil {
		return ""
	}
	return refDigest(strings.Replace(out, "\t"+originRef, "\t"+mainRef, 1))
}

func refDigest(refs string) string {
	sum := sha256.Sum256([]byte(refs))
	return hex.EncodeToString(sum[:8])
}

type statusEntry struct {
	Path   string
	Status string // added, modified or deleted
}

// localEdits lists every path in the working tree that differs from the accepted commit.
func (d *Hangar) localEdits() ([]statusEntry, error) {
	cmd := gitx.Cmd{}
	args := []string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames"}
	out, err := d.repo.Raw(cmd, args...)
	if err != nil {
		return nil, err
	}
	records := bytes.Split(out, []byte{0})
	// Status combines staged and working changes. When they differ, compare
	// the files tools actually read with HEAD, keeping any staged draft private.
	if slices.ContainsFunc(records, func(r []byte) bool { return len(r) > 1 && (r[0] != ' ' && r[0] != '?' || r[1] == 'D') }) {
		ix, err := d.newIndex("HEAD")
		if err != nil {
			return nil, err
		}
		defer ix.close()
		cmd = ix.cmd(nil)
		out, err = d.repo.Raw(cmd, args...)
		if err != nil {
			return nil, err
		}
		records = bytes.Split(out, []byte{0})
	}
	var entries []statusEntry
	for _, record := range records {
		if len(record) < 4 {
			continue
		}
		code, path := string(record[:2]), string(record[3:])
		status := "modified"
		switch {
		case code == "??" || strings.Contains(code, "A"):
			status = "added"
		case strings.Contains(code, "D"):
			status = "deleted"
		}
		entries = append(entries, statusEntry{Path: path, Status: status})
	}
	listed := map[string]bool{}
	for _, entry := range entries {
		listed[entry.Path] = true
	}
	// git status leaves out the files an ignore rule hides, such as dist/ in
	// ~/.config/git/ignore. A tool reads every file in a skill through its folder's link, so
	// those wait for review too. Other items are linked one accepted file at a time.
	files, err := d.untracked(cmd, "skills")
	if err != nil {
		return nil, err
	}
	for _, path := range files {
		if !listed[path] {
			entries = append(entries, statusEntry{Path: path, Status: "added"})
		}
	}
	return entries, nil
}

// inRepository says whether a folder above rel, inside the library, is a repository of its
// own. git lists the files in one below a folder it tracks, but can't add them.
func (d *Hangar) inRepository(rel string) bool {
	for dir := pathpkg.Dir(rel); dir != "."; dir = pathpkg.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(d.libraryPath(dir), ".git")); err == nil {
			return true
		}
	}
	return false
}

// untracked lists the files under paths that the index c names doesn't track. In skills/,
// no ignore rule hides one: not a .gitignore, info/exclude or a global ignore file. Clutter that
// place.Ignored names, such as node_modules, is left out, and so is a folder that is a
// repository of its own, which git can't add file by file.
func (d *Hangar) untracked(c gitx.Cmd, paths ...string) ([]string, error) {
	args := []string{"ls-files", "-z", "--others", "--directory"}
	// git names a folder of ignored files as one entry, so outside skills/ each file is
	// listed on its own, with the owner's rules applied, as git status applies them.
	if !slices.ContainsFunc(paths, func(p string) bool { return p == "skills" || strings.HasPrefix(p, "skills/") }) {
		args = []string{"ls-files", "-z", "--others", "--exclude-standard"}
	}
	out, err := d.repo.Raw(c, append(append(args, "--"), paths...)...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range strings.Split(string(out), "\x00") {
		rel := strings.TrimSuffix(entry, "/")
		if rel == "" || hasIgnoredPart(rel) || d.inRepository(rel) {
			continue
		}
		if rel == entry {
			files = append(files, rel)
			continue
		}
		// git names a folder it tracks nothing in once, so its files are found here.
		err := filepath.WalkDir(d.libraryPath(rel), func(full string, file fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if file.IsDir() {
				if _, repo := os.Lstat(filepath.Join(full, ".git")); place.Ignored(file.Name()) || repo == nil {
					return filepath.SkipDir
				}
				return nil
			}
			// git records only files and links, not a pipe or a device.
			if !place.Ignored(file.Name()) && (file.Type().IsRegular() || file.Type()&fs.ModeSymlink != 0) {
				inside, _ := filepath.Rel(d.repo.Dir, full)
				files = append(files, filepath.ToSlash(inside))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}

// tookFrom lists the items whose copy in this machine's clone the library took between from
// and to: the version this machine last surveyed, not a found file of the same name. It only
// decides whether advance follows the library's files; a take never marks the clone's copy as
// accepted, so what the clone holds beyond it stays as unread as before.
func (d *Hangar) tookFrom(l *local, from, to string) map[string]bool {
	offers := d.taken(d.id.ID, from, to).offers
	taken := map[string]bool{}
	for offer := range offers {
		at := strings.LastIndex(offer, "@")
		if at <= 0 {
			continue
		}
		item := offer[:at]
		if seen, known := l.Seen[item]; known && seen.Origin == "edit" && offer == item+"@"+seen.Version {
			taken[item] = true
		}
	}
	return taken
}

// advance moves the clone to a newer accepted commit. A path this machine has edited keeps
// its edit; every other path takes the new content. Edits are noticed against the old
// commit first, so an edit made before the move is known to be stale.
func (d *Hangar) advance(to string, l *local) error {
	from := d.head()
	if from == to {
		return nil
	}
	if err := d.settleCheckout(l, true); err != nil {
		return err
	}
	edits, err := d.localEdits()
	if err != nil {
		return err
	}
	for _, edit := range edits {
		if !hasIgnoredPart(edit.Path) {
			d.noticeItem(l, from, itemOf(edit.Path))
		}
	}
	fileMode, _ := d.repo.Run("config", "--type=bool", "core.fileMode")
	modes := d.env.OS != "windows" && fileMode != "false"
	superseded := d.superseded(edits, from, to, modes)
	// An item this machine added keeps its own files whole when the library gains one by
	// the same name from elsewhere, until the library takes this machine's. Accepting it
	// then replaces that one instead of mixing the two.
	taken := d.tookFrom(l, from, to)
	edited, deleted, whole := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// kept holds the edits with content that stay, and the items they belong to.
	kept, keptItems := map[string]bool{}, map[string]bool{}
	for _, entry := range edits {
		edited[entry.Path], deleted[entry.Path] = true, entry.Status == "deleted"
		item := itemOf(entry.Path)
		if first, known := l.Seen[item]; known && first.Base == "" && !taken[item] {
			whole[item] = true
		}
		if _, follows := superseded[entry.Path]; follows {
			continue
		}
		// A skill removed here must stay gone until its deletion is decided. A new
		// file from another machine would recreate the folder without SKILL.md.
		if !deleted[entry.Path] {
			kept[entry.Path], keptItems[item] = true, true
		} else if entry.Path == item+"/SKILL.md" {
			if _, err := os.Lstat(d.libraryPath(item)); errors.Is(err, fs.ErrNotExist) {
				whole[item] = true
			}
		}
	}
	out, err := d.repo.Raw(gitx.Cmd{}, "diff", "--raw", "--no-abbrev", "-z", "--no-renames", from, to)
	if err != nil {
		return err
	}
	fields := bytes.Split(bytes.TrimRight(out, "\x00"), []byte{0})
	var checkout, remove []string
	var submodules [][]byte
	before := map[string]string{}
	for _, edit := range edits {
		path := edit.Path
		version, follows := superseded[path]
		if !follows || whole[itemOf(path)] {
			continue
		}
		before[path] = version
		// A superseded file that is now a folder goes, and the diff brings the folder's files.
		// A followed deletion that is already gone here needs nothing, and whatever now
		// sits at that path is a newer edit.
		switch kind, _ := d.repo.Run("cat-file", "-t", to+":"+path); {
		case kind == "blob":
			checkout = append(checkout, path)
		case !deleted[path]:
			remove = append(remove, path)
		}
	}
	for index := 0; index+1 < len(fields); index += 2 {
		meta, path := strings.Fields(string(fields[index])), string(fields[index+1])
		if len(meta) != 5 {
			return fmt.Errorf("couldn't read Git's change for %s", path)
		}
		// A gitlink replaced by a tree has separate deletion and
		// addition records. Never write those additions into a checkout
		// that still belongs to the submodule.
		if meta[0] == ":160000" && meta[4] == "D" && d.rev(to+":"+path) != "" {
			submodules = append(submodules, []byte(path))
			entries, err := os.ReadDir(d.libraryPath(path))
			if len(entries) != 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("the submodule at %s still has files. Move it aside and run hangar sync again", path)
			}
		}
		if edited[path] || whole[itemOf(path)] {
			continue
		}
		// A gitlink lives in the index. A regular file that it replaces
		// still needs to go, but never remove a populated submodule.
		oldLink, newLink := meta[0] == ":160000", meta[1] == "160000"
		if newLink && (oldLink || meta[4] == "A") || oldLink && meta[4] == "D" {
			continue
		}
		// Use the version we chose to replace, even if an editor saved the
		// file between checking the working tree and starting the checkout.
		if meta[4] != "A" {
			before[path] = gitVersion(strings.TrimPrefix(meta[0], ":"), meta[2], modes || oldLink)
		}
		switch {
		case meta[4] == "D" || newLink:
			remove = append(remove, path)
		default:
			checkout = append(checkout, path)
		}
	}
	// remaining holds every path in the new library. A path outside every item has no name
	// here and is never saved.
	remaining := map[string]bool{"": true}
	if len(remove) > 0 {
		// The folders count too, because an item's file can become a folder.
		names, err := d.repo.TreeNames("-r", "-t", to)
		if err != nil {
			return err
		}
		for _, name := range names {
			remaining[name] = true
		}
	}
	// An item the library deleted keeps all of its files while one of them has an edit
	// here, so the edit waits as the whole item and not as a broken part of it.
	remove = slices.DeleteFunc(remove, func(path string) bool {
		item := itemOf(path)
		return keptItems[item] && !remaining[item]
	})
	// A tool that reads an item the library dropped, such as by rolling back its add, loses
	// it now. Its copy goes to backup.zip first, as a discarded one does.
	var links []string
	checked, linkedItem := map[string]bool{}, map[string]string{}
	for _, path := range remove {
		item := itemOf(path)
		if checked[item] || remaining[item] {
			continue
		}
		checked[item] = true
		for _, dest := range d.destinations(item, *l) {
			if d.placer.Inspect(dest, d.libraryPath(item)) == place.Linked {
				links, linkedItem[dest] = append(links, dest), item
			}
		}
	}
	if dest, err := d.placer.SaveLinked(links); err != nil {
		return fmt.Errorf("the library no longer has %s, and %s couldn't be backed up before it goes: %w", linkedItem[dest], d.placer.Show(dest), err)
	}
	// On a disk that ignores case, a library file or item whose name differs only by case
	// from one that waits here is the same file, and the library's would land over it.
	sameFile := func(a, b string) bool {
		x, errX := os.Lstat(d.libraryPath(a))
		y, errY := os.Lstat(d.libraryPath(b))
		return errX == nil && errY == nil && os.SameFile(x, y)
	}
	caseTwin := func(waiting, incoming string) error {
		return fmt.Errorf("%s waits on this machine, and the library now has %s, whose name differs only by case. This computer's disk can't hold both, so this machine takes no library changes until you discard %s or rename %s. Discarding saves a copy to backup.zip", waiting, incoming, itemOf(waiting), d.placer.Show(d.libraryPath(waiting)))
	}
	for _, path := range checkout {
		// Two items whose names differ only by case share every file, so the item is named first.
		item := itemOf(path)
		for other := range keptItems {
			if other != item && strings.EqualFold(other, item) && sameFile(other, item) {
				return caseTwin(other, item)
			}
		}
		// A file can't land where an edit here is a file or a folder in its way.
		for dir := pathpkg.Dir(path); dir != "."; dir = pathpkg.Dir(dir) {
			if kept[dir] {
				return fmt.Errorf("%s has an edit on this machine, and the library now has a folder there. Accept or discard the edit, then sync again", dir)
			}
		}
		for edit := range kept {
			if strings.HasPrefix(edit, path+"/") {
				return fmt.Errorf("%s has an edit on this machine, and the library now has a file at %s. Accept or discard the edit, then sync again", edit, path)
			}
			if edit != path && strings.EqualFold(edit, path) && sameFile(edit, path) {
				return caseTwin(edit, path)
			}
		}
	}
	return d.moveLibrary(move{From: from, To: to, Modes: modes, Submodules: submodules}, remove, checkout, before, l)
}

func trailer(key string) string {
	return "%(trailers:key=Hangar-" + key + ",valueonly=true,separator=%x20)"
}

type acceptances struct {
	commits []string
	offers  map[string]bool
	// Comparison keys on accepted versions from any machine are for display only.
	comparisons map[string]string
}

// taken reports which of this machine's exact offers the library accepted
// since its last report. A matching copy on another machine is not an acceptance.
func (d *Hangar) taken(machine, from, to string) acceptances {
	took, _ := d.readTaken(machine, from, to)
	return took
}

func (d *Hangar) readTaken(machine, from, to string) (acceptances, error) {
	took := acceptances{offers: map[string]bool{}, comparisons: map[string]string{}}
	if from == "" || to == "" || from == to {
		return took, nil
	}
	format := "%H%x1f" + trailer("Machine") + "%x1f" + trailer("Took") + "%x1f" + trailer("Comparison") + "%x1e"
	out, err := d.repo.Run("log", "--format="+format, from+".."+to)
	if err != nil {
		return took, err
	}
	for _, record := range strings.Split(out, "\x1e") {
		fields := strings.Split(strings.TrimSpace(record), "\x1f")
		if len(fields) != 4 {
			continue
		}
		offer := strings.TrimSpace(fields[2])
		if strings.TrimSpace(fields[1]) == machine {
			took.commits = append(took.commits, fields[0])
			if offer != "" {
				took.offers[offer] = true
			}
		}
		if comparison := strings.TrimSpace(fields[3]); comparison != "" && offer != "" {
			took.comparisons[offer] = comparison
		}
	}
	return took, nil
}

// superseded lists the edited paths whose content the library accepted from this machine,
// in a commit after from that changed the path. The library has since moved on from that edit, by a rollback
// or a newer change. The machine that made it follows the library like the rest, or the
// rolled back edit would stay live there and wait for acceptance again.
func (d *Hangar) superseded(edits []statusEntry, from, to string, modes bool) map[string]string {
	if len(edits) == 0 {
		return nil
	}
	commits := d.taken(d.id.ID, from, to).commits
	if len(commits) == 0 {
		return nil
	}
	touched := d.touched(commits)
	out := map[string]string{}
	for _, entry := range edits {
		local := ""
		if entry.Status != "deleted" {
			oid, err := d.repo.Run("hash-object", "--", entry.Path)
			info, statErr := os.Lstat(filepath.Join(d.repo.Dir, filepath.FromSlash(entry.Path)))
			// hash-object reads through a link, so a link never counts as the library's file.
			if err != nil || statErr != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			local = oid
			if modes {
				// Git takes the mode from the owner's execute bit alone.
				mode := "100644"
				if info.Mode()&0o100 != 0 {
					mode = "100755"
				}
				local = mode + " " + oid
			}
		}
		for _, commit := range touched[entry.Path] {
			// The commit must have changed the path, or the content came from somewhere else.
			if d.entryAt(commit, entry.Path, modes) == local && d.entryAt(commit+"^", entry.Path, modes) != local {
				out[entry.Path] = local
				break
			}
		}
	}
	return out
}

// touched lists, for each path, the commits that changed it from their first parent. It is
// empty when git fails, so no edit counts as superseded. The ids go through stdin because
// Windows limits the length of a command line.
func (d *Hangar) touched(commits []string) map[string][]string {
	ids, stdin := map[string]bool{}, ""
	for _, commit := range commits {
		// With log.showSignature on, a signed commit's id comes with the signature check's
		// text, and no lookup finds it.
		if !strings.Contains(commit, "\n") {
			ids[commit] = true
			stdin += commit + "\n"
		}
	}
	out, err := d.repo.Raw(gitx.Cmd{Stdin: []byte(stdin)},
		"diff-tree", "--stdin", "-r", "--root", "--name-only", "--no-renames", "--diff-merges=first-parent", "-z")
	if err != nil {
		return nil
	}
	touched, commit := map[string][]string{}, ""
	for field := range strings.SplitSeq(string(out), "\x00") {
		// Git prints a commit's id, then the paths it changed.
		if ids[field] {
			commit = field
		} else {
			touched[field] = append(touched[field], commit)
		}
	}
	return touched
}

// entryAt is a path's entry in a commit, its mode only when modes is set, or "" when the
// commit has no file there.
func (d *Hangar) entryAt(commit, path string, modes bool) string {
	out, err := d.repo.Run("ls-tree", commit, "--", path)
	fields := strings.Fields(out)
	if err != nil || len(fields) < 3 || fields[1] != "blob" {
		return ""
	}
	return gitVersion(fields[0], fields[2], modes)
}

// index is a temporary git index for building one commit.
type index struct {
	d    *Hangar
	path string
}

func (d *Hangar) newIndex(base string) (*index, error) {
	file, err := os.CreateTemp(d.env.Dir, "index-*")
	if err != nil {
		return nil, err
	}
	file.Close()
	os.Remove(file.Name()) // git wants to create it
	ix := &index{d: d, path: file.Name()}
	if base != "" {
		if _, err := ix.run(nil, "read-tree", base); err != nil {
			ix.close()
			return nil, err
		}
	}
	return ix, nil
}

func (ix *index) close() {
	os.Remove(ix.path)
	os.Remove(ix.path + ".lock")
}

func (ix *index) cmd(stdin []byte) gitx.Cmd {
	return gitx.Cmd{Env: []string{"GIT_INDEX_FILE=" + ix.path}, Stdin: stdin}
}

func (ix *index) run(stdin []byte, args ...string) (string, error) {
	return ix.d.repo.RunWith(ix.cmd(stdin), args...)
}

// onPaths runs a git command on paths, which go through stdin because Windows limits the
// length of a command line.
func (ix *index) onPaths(paths []string, args ...string) error {
	if len(paths) == 0 {
		return nil
	}
	_, err := ix.run([]byte(strings.Join(paths, "\x00")), append(args, "--pathspec-from-file=-", "--pathspec-file-nul")...)
	return err
}

// maxNamed is how many items a git command names in its arguments, so git reads only those.
// For more, it lists the whole library, because Windows limits a command line's length.
const maxNamed = 100

// itemsAbove returns the items that path is, or is inside, as git matches a path to them.
// There can be two: agents/a.md, once it is a folder, and agents/a.md/b.md.
func itemsAbove(items map[string]bool, path string) []string {
	var above []string
	for at := path; at != "."; at = pathpkg.Dir(at) {
		if items[at] {
			above = append(above, at)
		}
	}
	return above
}

// addItems records items as they are in the clone. git add -A would leave out the files an
// ignore rule hides, and fail when a rule hides a whole item.
func (ix *index) addItems(items []string) error {
	if len(items) == 0 {
		return nil
	}
	listing, err := ix.d.repo.Raw(ix.cmd(nil), "ls-files", "-z")
	if err != nil {
		return err
	}
	wanted, tracked := map[string]bool{}, map[string]bool{}
	// Ignore rules count everywhere but in skills/, so its items are listed by themselves.
	var skills, others []string
	for _, item := range items {
		wanted[item] = true
		if strings.HasPrefix(item, "skills/") {
			skills = append(skills, item)
		} else {
			others = append(others, item)
		}
	}
	for path := range strings.SplitSeq(string(listing), "\x00") {
		for _, item := range itemsAbove(wanted, path) {
			tracked[item] = true
		}
	}
	if err := ix.onPaths(sortedKeys(tracked), "add", "-u"); err != nil {
		return err
	}
	if len(skills) > maxNamed {
		skills = []string{"skills"}
	}
	if len(others) > maxNamed {
		others = []string{"instructions", "agents", "settings", "hangar.toml"}
	}
	var untracked []string
	for _, paths := range [][]string{skills, others} {
		if len(paths) == 0 {
			continue
		}
		files, err := ix.d.untracked(ix.cmd(nil), paths...)
		if err != nil {
			return err
		}
		untracked = append(untracked, files...)
	}
	untracked = slices.DeleteFunc(untracked, func(path string) bool { return len(itemsAbove(wanted, path)) == 0 })
	return ix.onPaths(untracked, "add", "-f")
}

// drop removes everything at or under paths.
func (ix *index) drop(paths ...string) error {
	return ix.onPaths(paths, "rm", "--cached", "-r", "-q", "-f", "--ignore-unmatch")
}

func (d *Hangar) storeBlob(content []byte) (string, error) {
	return d.repo.RunWith(gitx.Cmd{Stdin: content}, "hash-object", "-w", "--stdin")
}

func fileMode(executable bool) string {
	if executable {
		return "100755"
	}
	return "100644"
}

// put writes one file's content at path.
func (ix *index) put(path string, content []byte, executable bool) error {
	oid, err := ix.d.storeBlob(content)
	if err != nil {
		return err
	}
	_, err = ix.run(nil, "update-index", "--add", "--cacheinfo", fileMode(executable)+","+oid+","+path)
	return err
}

// copyItem makes item in the index equal to what it is in commit. An item the commit
// doesn't have is removed.
func (ix *index) copyItem(commit, item string) error {
	if err := ix.drop(item); err != nil {
		return err
	}
	entries, err := ix.d.repo.Raw(gitx.Cmd{}, "ls-tree", "-r", "-z", commit, "--", item)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	_, err = ix.run(entries, "update-index", "-z", "--index-info")
	return err
}

func compareFile(dst io.Writer, name string, executable bool, content []byte) {
	sum := sha256.Sum256(place.ComparisonBytes(name, executable, content))
	fmt.Fprintf(dst, "%q %t %x\n", name, executable, sum)
}

// Older reports lack the line-ending comparison. Read only the exact
// snapshot they identify. If it can't be checked, keep the copies separate.
func (d *Hangar) snapshotComparison(source string, p pendingItem) string {
	if source == "" || p.Version == "" || d.itemVersion(source, p.Item) != p.Version {
		return ""
	}
	entries, err := d.repo.Tree(source, p.Item)
	if err != nil || len(entries) == 0 {
		return ""
	}
	ids := make([]string, len(entries))
	left := scanLimit
	for i, e := range entries {
		if e.Mode != "100644" && e.Mode != "100755" || e.Size > left {
			return ""
		}
		left -= e.Size
		ids[i] = e.OID
	}
	blobs, err := d.repo.Blobs(ids)
	if err != nil {
		return ""
	}
	// WalkDir sorts each directory separately. Git sorts a directory
	// as if its name ended in a slash, putting notes.md before notes/a.
	slices.SortFunc(entries, func(a, b gitx.Entry) int {
		return slices.Compare(strings.Split(a.Path, "/"), strings.Split(b.Path, "/"))
	})
	comparison := sha256.New()
	for _, e := range entries {
		content, ok := blobs[e.OID]
		if !ok {
			return ""
		}
		compareFile(comparison, e.Path, e.Mode == "100755", content)
	}
	return hex.EncodeToString(comparison.Sum(nil))
}

// foundFile is one file of a found item: its library path, and the content read from source.
type foundFile struct {
	path, source string
	content      []byte
	executable   bool
}

// quotePath keeps a path with a line break on one line of git's stdin.
var quotePath = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)

// storeFiles stores the content already read from files and returns the blob ids. One git
// process reads the files again. Where its id differs, the file has changed since, and where
// it gave none, it couldn't open that file or one before it. Git then gets the content.
func (d *Hangar) storeFiles(files []foundFile) ([]string, error) {
	var paths strings.Builder
	for _, f := range files {
		paths.WriteString(`"` + quotePath.Replace(f.source) + "\"\n")
	}
	out, _ := d.repo.RunWith(gitx.Cmd{Stdin: []byte(paths.String())}, "hash-object", "-w", "--no-filters", "--stdin-paths")
	ids := append(strings.Fields(out), make([]string, len(files))...)[:len(files)]
	for i, f := range files {
		if isBlob(ids[i], f.content) {
			continue
		}
		id, err := d.storeBlob(f.content)
		if err != nil {
			return nil, fmt.Errorf("couldn't store %s: %w", f.path, err)
		}
		ids[i] = id
	}
	return ids, nil
}

// isBlob says whether id is the one git gives content, in a SHA-1 or a SHA-256 repository.
func isBlob(id string, content []byte) bool {
	hash := sha1.New()
	if len(id) == sha256.Size*2 {
		hash = sha256.New()
	}
	fmt.Fprintf(hash, "blob %d\x00", len(content))
	hash.Write(content)
	return hex.EncodeToString(hash.Sum(nil)) == id
}

// addFound writes the real files and folders of found items, from outside the clone. It
// holds at most scanLimit of their content at a time, or one larger file.
func (ix *index) addFound(found []*pendingItem) error {
	if len(found) == 0 {
		return nil
	}
	items := make([]string, len(found))
	for i, p := range found {
		items[i] = p.Item
	}
	if err := ix.drop(items...); err != nil {
		return err
	}
	var entries bytes.Buffer
	var batch []foundFile
	size := 0
	store := func() error {
		ids, err := ix.d.storeFiles(batch)
		if err != nil {
			return err
		}
		for i, f := range batch {
			fmt.Fprintf(&entries, "%s %s\t%s\x00", fileMode(f.executable), ids[i], f.path)
		}
		batch, size = nil, 0
		return nil
	}
	for _, p := range found {
		if err := ix.d.readFound(p, func(f foundFile) error {
			if size+len(f.content) > scanLimit {
				if err := store(); err != nil {
					return err
				}
			}
			batch, size = append(batch, f), size+len(f.content)
			return nil
		}); err != nil {
			return fmt.Errorf("couldn't record %s: %w", p.Item, err)
		}
	}
	if err := store(); err != nil || entries.Len() == 0 {
		return err
	}
	_, err := ix.run(entries.Bytes(), "update-index", "-z", "--index-info")
	return err
}

// readFound passes each file of a found item to add, and notes what the snapshot compares.
func (d *Hangar) readFound(p *pendingItem, add func(foundFile) error) error {
	source, item := p.source, p.Item
	p.Incomplete, p.Comparison, p.Skipped = false, "", ""
	skipped := sha256.New()
	// Hash the same bytes the snapshot uses, without reading the files a second time.
	comparison := sha256.New()
	put := func(f foundFile) error {
		compareFile(comparison, f.path, f.executable, f.content)
		return add(f)
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		content, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		executable := d.env.OS != "windows" && info.Mode()&0o100 != 0
		if err := put(foundFile{item, source, content, executable}); err != nil {
			return err
		}
	} else if err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if place.Ignored(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			// The linker compares symlinks and other special entries that the snapshot skips.
			p.Incomplete = true
			info, err := entry.Info()
			if err != nil {
				return err
			}
			var target string
			if entry.Type()&fs.ModeSymlink != 0 {
				target, err = os.Readlink(path)
				if err != nil {
					return err
				}
			}
			fmt.Fprintf(skipped, "%q %v %d %q\n", path, info.Mode(), info.ModTime().UnixNano(), target)
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(source, path)
		info, _ := entry.Info()
		executable := info != nil && info.Mode()&0o111 != 0 && d.env.OS != "windows"
		return put(foundFile{item + "/" + filepath.ToSlash(rel), path, content, executable})
	}); err != nil {
		return err
	}
	if p.Incomplete {
		p.Skipped = hex.EncodeToString(skipped.Sum(nil))
	} else {
		p.Comparison = hex.EncodeToString(comparison.Sum(nil))
	}
	return nil
}

func (ix *index) tree() (string, error) {
	return ix.run(nil, "write-tree")
}

type signature struct {
	Name, Email string
	// Fixed makes the commit id depend only on its content, so an unchanged report or
	// snapshot is the same commit as last time and needs no push.
	Fixed bool
}

func (d *Hangar) owner() signature {
	name, _ := d.repo.Run("config", "user.name")
	email, _ := d.repo.Run("config", "user.email")
	if name == "" {
		name = "Agent Hangar"
	}
	if email == "" {
		email = "hangar@" + shortHost(d.env.Host)
	}
	return signature{Name: name, Email: email}
}

func (d *Hangar) commitTree(tree string, parents []string, message string, who signature) (string, error) {
	env := []string{
		"GIT_AUTHOR_NAME=" + who.Name, "GIT_AUTHOR_EMAIL=" + who.Email,
		"GIT_COMMITTER_NAME=" + who.Name, "GIT_COMMITTER_EMAIL=" + who.Email,
	}
	if who.Fixed {
		env = append(env, "GIT_AUTHOR_DATE=1700000000 +0000", "GIT_COMMITTER_DATE=1700000000 +0000")
	} else {
		stamp := d.env.Now().Format("2006-01-02T15:04:05-07:00")
		env = append(env, "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	}
	args := []string{"commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	return d.repo.RunWith(gitx.Cmd{Env: env, Stdin: []byte(message)}, args...)
}

var machineSignature = signature{Name: "Agent Hangar", Email: "hangar@localhost", Fixed: true}

// fileCommit wraps one file in a commit with no history, for a machine's report or its requests.
func (d *Hangar) fileCommit(name string, content []byte) (string, error) {
	return d.commitOn("", name, machineSignature, func(ix *index) error {
		return ix.put(name, content, false)
	})
}

var errMoved = errors.New("the library changed while Agent Hangar was working")
var errModeChanged = errors.New("the mode changed")
var errUnreachable = errors.New("couldn't reach the repository, so nothing was changed")
var errApplying = errors.New("the library took it, but this machine couldn't catch up yet")

// publish builds a commit on top of the newest accepted commit and pushes it to main.
// When another machine pushed first, it fetches and builds again. build returns "" when
// there is nothing to commit. The caller saves l, which notes the edits the move found.
func (d *Hangar) publish(l *local, build func(base string) (string, error)) error {
	for attempt := 0; attempt < 4; attempt++ {
		if err := d.fetch(); err != nil {
			return fmt.Errorf("%w: %w", errUnreachable, err)
		}
		base := d.rev(originRef)
		if base == "" {
			return errors.New("the repository has no main branch")
		}
		commit, err := build(base)
		if err != nil || commit == "" {
			return err
		}
		err = d.push("origin", commit+":"+mainRef)
		if err == nil {
			if _, err := d.repo.Run("update-ref", originRef, commit); err != nil {
				return fmt.Errorf("%w: %w", errApplying, err)
			}
			if err := d.advance(commit, l); err != nil {
				return fmt.Errorf("%w: %w", errApplying, err)
			}
			return nil
		}
		// Try again only if another machine pushed first. A rule on the repository also rejects
		// a push, and trying again can't help there.
		var exit *gitx.ExitError
		if !errors.As(err, &exit) || !strings.Contains(exit.Stderr, "rejected]") || d.fetch() != nil || d.rev(originRef) == base {
			return fmt.Errorf("couldn't push to the repository, so nothing was changed: %w", err)
		}
	}
	return errMoved
}

// commitOn edits a temporary index. An empty base starts a new history.
// An unchanged tree on an existing base needs no commit.
func (d *Hangar) commitOn(base, message string, who signature, edit func(ix *index) error) (string, error) {
	ix, err := d.newIndex(base)
	if err != nil {
		return "", err
	}
	defer ix.close()
	if err := edit(ix); err != nil {
		return "", err
	}
	tree, err := ix.tree()
	if err != nil {
		return "", err
	}
	if base == "" {
		return d.commitTree(tree, nil, message, who)
	}
	if tree == d.rev(base+"^{tree}") {
		return "", nil
	}
	return d.commitTree(tree, []string{base}, message, who)
}

func message(subject string, trailers map[string]string) string {
	var out strings.Builder
	out.WriteString(subject + "\n\n")
	for _, key := range sortedKeys(trailers) {
		if trailers[key] != "" {
			out.WriteString("Hangar-" + key + ": " + trailers[key] + "\n")
		}
	}
	return out.String()
}
