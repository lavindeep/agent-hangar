// Package place puts library files where agent tools read them: links for instructions,
// skills and subagents, and key-by-key edits for settings files the tools rewrite.
// It never overwrites a file it did not create without saving it first.
package place

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Placer links into one library clone and saves what it replaces into one backup archive.
type Placer struct {
	Home    string
	Library string
	Backup  string
}

// State is what sits at a destination, compared with the library file that belongs there.
type State int

const (
	Missing State = iota
	// Linked: a link to exactly the wanted library path.
	Linked
	// Owned: a link into the library, to some other path. Agent Hangar made it and may move it.
	Owned
	// Foreign: a link to somewhere outside the library. Not Agent Hangar's to touch.
	Foreign
	// Same: a real file or folder whose content equals the library's.
	Same
	// SameText: only LF and CRLF differ. Save the original bytes before linking.
	SameText
	// Differs: a real file or folder with its own content.
	Differs
	// Inside: the path is already inside the library through a linked parent folder.
	Inside
)

// Show prints a path relative to home, like ~/.claude/CLAUDE.md.
func (p Placer) Show(path string) string {
	if rel, err := filepath.Rel(p.Home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

func isLink(info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	// Windows directory junctions are reparse points Go reports as irregular files.
	return runtime.GOOS == "windows" && info.Mode()&fs.ModeIrregular != 0
}

// IsLink reports whether path is a symlink or a Windows junction.
func IsLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && isLink(info)
}

// LinkTarget returns where a link points, as an absolute cleaned path.
func LinkTarget(path string) string {
	raw, err := os.Readlink(path)
	if err != nil {
		return ""
	}
	raw = strings.TrimPrefix(raw, `\\?\`)
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(filepath.Dir(path), raw)
	}
	return filepath.Clean(raw)
}

// IsRegular checks the directory entry itself, without following a final link.
func IsRegular(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// Within checks path components. Resolve links first when their destinations matter.
func Within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Owns reports whether path is a link into the library, including one that now dangles.
func (p Placer) Owns(path string) bool {
	return IsLink(path) && Within(LinkTarget(path), p.Library)
}

// Inspect compares dest with the library path source that belongs there.
func (p Placer) Inspect(dest, source string) State {
	info, err := os.Lstat(dest)
	if err != nil {
		return Missing
	}
	if isLink(info) {
		target := LinkTarget(dest)
		switch {
		case target == filepath.Clean(source):
			return Linked
		case Within(target, p.Library):
			return Owned
		}
		return Foreign
	}
	if resolved, err := filepath.EvalSymlinks(dest); err == nil {
		if library, err := filepath.EvalSymlinks(p.Library); err == nil && Within(resolved, library) {
			return Inside
		}
	}
	return compareEntry(dest, source, false)
}

// Link makes dest a link to source. It replaces only what Inspect calls Missing, Owned,
// Same or SameText. Anything else is an error, because the caller has to decide what happens to it.
func (p Placer) Link(dest, source string) error {
	return p.link(dest, source, false)
}

// Replace also lets a differing copy give way to the library after a backup.
func (p Placer) Replace(dest, source string) error {
	return p.link(dest, source, true)
}

func (p Placer) link(dest, source string, replace bool) error {
	state := p.Inspect(dest, source)
	dir := filepath.Dir(dest)
	switch state {
	case Linked, Inside:
		return nil
	case Foreign:
		return fmt.Errorf("%s links to %s, not Agent Hangar", p.Show(dest), LinkTarget(dest))
	case Differs:
		if !replace {
			return fmt.Errorf("%s has its own content", p.Show(dest))
		}
	case Missing:
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return symlink(source, dest)
	}

	r, err := p.prepareLink(dest, source, state)
	if err != nil {
		return err
	}
	defer r.Close()
	return r.Apply()
}

// Replacement holds a temporary link until every copy in a discard has a backup.
type Replacement struct {
	dest, next string
	state      State
	replace    func() error
}

// PrepareReplace prepares a differing copy without moving it. The caller must
// close the replacement even if another copy can't be backed up.
func (p Placer) PrepareReplace(dest, source string) (*Replacement, error) {
	if p.Inspect(dest, source) != Differs {
		return nil, fmt.Errorf("%s changed. Look at it again, then decide", p.Show(dest))
	}
	return p.prepareLink(dest, source, Differs)
}

func (p Placer) prepareLink(dest, source string, state State) (*Replacement, error) {
	// The disk or the account may not allow links. Make the link before moving
	// anything the tool reads, on the same disk as the copy it will replace.
	next := filepath.Join(filepath.Dir(dest), ".hangar-"+rand.Text())
	if err := symlink(source, next); err != nil {
		return nil, err
	}
	r := &Replacement{dest: dest, next: next, state: state}
	if state == Differs || state == SameText || state == Same && holdsUncounted(dest) {
		check, err := p.SaveEdit(dest, p.backupName(dest), nil)
		if err != nil {
			r.Close()
			return nil, fmt.Errorf("couldn't back up %s, so it was left alone: %w", p.Show(dest), err)
		}
		if state == Differs {
			r.replace = func() error { return p.replaceFound(dest, source, check) }
		} else {
			keepInstalled(dest, source)
		}
	}
	return r, nil
}

func (r *Replacement) Close() { os.Remove(r.next) }

func (r *Replacement) Apply() error {
	dest, state := r.dest, r.state
	if r.replace != nil {
		return r.replace()
	}
	// Rename replaces a file directly. A folder must be out of the way first.
	info, err := os.Lstat(dest)
	if err != nil {
		return err
	}
	if state == Owned && runtime.GOOS == "windows" {
		// Windows also treats a link to a folder as a folder.
		if err := os.Remove(dest); err != nil {
			return err
		}
	} else if state != Owned && info.IsDir() {
		if err := os.RemoveAll(dest); err != nil {
			return err
		}
	}
	return os.Rename(r.next, dest)
}

func symlink(source, dest string) error {
	if err := os.Symlink(source, dest); err != nil {
		if runtime.GOOS == "windows" {
			return fmt.Errorf("Windows needs Developer Mode to create links. Turn it on in Settings, then run hangar sync: %w", err)
		}
		return err
	}
	return nil
}

// keepInstalled moves each ignored folder in dest but .git, such as a skill's node_modules,
// to the same place in source when nothing is there. The tool then still finds it through
// the link, at the same path. A folder that can't move stays in dest. Link has saved dest first.
func keepInstalled(dest, source string) {
	_ = filepath.WalkDir(dest, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() || !Ignored(entry.Name()) {
			return nil
		}
		if entry.Name() != ".git" {
			rel, _ := filepath.Rel(dest, path)
			target := filepath.Join(source, rel)
			if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) && os.MkdirAll(filepath.Dir(target), 0o755) == nil {
				_ = os.Rename(path, target)
			}
		}
		return filepath.SkipDir
	})
}

// Prune removes Agent Hangar's links in dir whose names are not in keep, and returns their names.
func (p Placer) Prune(dir string, keep map[string]bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var removed []string
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if keep[entry.Name()] || SameAsKept(dir, entry.Name(), keep) || !p.Owns(path) {
			continue
		}
		if os.Remove(path) == nil {
			removed = append(removed, entry.Name())
		}
	}
	return removed
}

// SameAsKept reports whether name is a kept name in another case on a disk that ignores
// case. Then it is the same entry, already linked or offered under the library's name.
func SameAsKept(dir, name string, keep map[string]bool) bool {
	for other := range keep {
		if !strings.EqualFold(other, name) {
			continue
		}
		a, errA := os.Lstat(filepath.Join(dir, name))
		b, errB := os.Lstat(filepath.Join(dir, other))
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return true
		}
	}
	return false
}

// ForeignParent returns the first folder below root on the way to path that is a link to
// somewhere outside the library. Agent Hangar does not write through such a link. The root itself
// may be a link, as it is when a dotfiles manager owns the tool's whole config folder.
func (p Placer) ForeignParent(root, path string) string {
	rel, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	current := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if IsLink(current) && !p.Owns(current) {
			return current
		}
	}
	return ""
}

// SameContent reports whether source can stand in for a copy. Empty folders
// and ignored names don't count. Executable bits count where the OS keeps them.
func SameContent(copy, source string) bool { return compareEntry(copy, source, false) != Differs }

func compareEntry(a, b string, inFolder bool) State {
	infoA, errA := os.Lstat(a)
	infoB, errB := os.Lstat(b)
	if errA != nil || errB != nil || infoA.Mode().Type() != infoB.Mode().Type() {
		return Differs
	}
	switch {
	case isLink(infoA):
		targetA, errA := os.Readlink(a)
		targetB, errB := os.Readlink(b)
		if errA == nil && errB == nil && targetA == targetB {
			return Same
		}
		return Differs
	case infoA.Mode().IsRegular():
		// Git uses the owner's execute bit. Skill snapshots have always
		// counted any execute bit for scripts inside the folder.
		mask := fs.FileMode(0o100)
		if runtime.GOOS == "windows" {
			mask = 0
		} else if inFolder {
			mask = 0o111
		}
		executable := infoB.Mode()&mask != 0
		if (infoA.Mode()&mask != 0) != executable {
			return Differs
		}
		dataA, errA := os.ReadFile(a)
		dataB, errB := os.ReadFile(b)
		switch {
		case errA != nil || errB != nil:
			return Differs
		case bytes.Equal(dataA, dataB):
			return Same
		case canLinkText(infoB.Name(), executable, dataB) && sameText(dataA, dataB):
			return SameText
		}
		return Differs
	case !infoA.IsDir():
		return Differs
	}
	namesA, okA := counted(a)
	namesB, okB := counted(b)
	if !okA || !okB || !slices.Equal(namesA, namesB) {
		return Differs
	}
	match := Same
	for _, name := range namesA {
		switch compareEntry(filepath.Join(a, name), filepath.Join(b, name), true) {
		case Differs:
			return Differs
		case SameText:
			match = SameText
		}
	}
	return match
}

// Unknown assets can contain valid UTF-8 bytes. A carriage return in an
// executable's first line can change the interpreter the system looks for.
func canLinkText(name string, executable bool, source []byte) bool {
	if executable {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sh", ".bash", ".zsh":
		// Even a non-executable script can be passed to a shell. Never
		// substitute CRLF there, including under Git Bash on Windows.
		return !bytes.Contains(source, []byte("\r\n"))
	case ".md", ".mdx", ".rst", ".txt", ".csv", ".tsv", ".json", ".jsonl", ".yaml", ".yml", ".toml", ".ini",
		".ps1", ".cmd", ".bat", ".py", ".js", ".mjs", ".cjs", ".ts", ".tsx",
		".go", ".rs", ".rb", ".sql", ".html", ".css", ".xml", ".svg":
		return true
	}
	return false
}

// ComparisonBytes groups copies that are safe to substitute in either
// direction. A decision and the backup still use the original bytes.
func ComparisonBytes(name string, executable bool, content []byte) []byte {
	if !bytes.Contains(content, []byte("\r\n")) || !canLinkText(name, executable, content) ||
		bytes.IndexByte(content, 0) >= 0 || !utf8.Valid(content) {
		return content
	}
	return bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
}

func sameText(a, b []byte) bool {
	if bytes.IndexByte(a, 0) >= 0 || bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(a) || !utf8.Valid(b) {
		return false
	}
	crlf, lf := []byte("\r\n"), []byte("\n")
	return bytes.Equal(bytes.ReplaceAll(a, crlf, lf), bytes.ReplaceAll(b, crlf, lf))
}

// numbered returns name for the first copy, and name with the number before its extension,
// such as "CLAUDE (2).md", for a later one.
func numbered(name string, number int) string {
	if number == 1 {
		return name
	}
	ext := path.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), number, ext)
}

// freeName returns name, or name with the first number that no saved entry uses.
func freeName(name string, saved []*zip.File) string {
	for number := 1; ; number++ {
		candidate := numbered(name, number)
		if !slices.ContainsFunc(saved, func(entry *zip.File) bool {
			return entry.Name == candidate || strings.HasPrefix(entry.Name, candidate+"/")
		}) {
			return candidate
		}
	}
}

// A retry needs no new copy when a numbered backup already holds the same files.
func holdsCopy(files []*zip.File, name string, want []savedEntry) bool {
	dir, _ := path.Split(name)
	groups := map[string][]*zip.File{}
	for _, file := range files {
		if rel, ok := strings.CutPrefix(file.Name, dir); ok {
			base, _, _ := strings.Cut(rel, "/")
			groups[dir+base] = append(groups[dir+base], file)
		}
	}
	for number := 1; ; number++ {
		base := numbered(name, number)
		group, found := groups[base]
		if !found {
			return false
		}
		if slices.EqualFunc(group, want, func(item *zip.File, file savedEntry) bool {
			if item.Name != base+file.suffix || item.Mode() != file.mode {
				return false
			}
			reader, err := item.Open()
			if err != nil {
				return false
			}
			defer reader.Close()
			sum := sha256.New()
			_, err = io.Copy(sum, reader)
			return err == nil && bytes.Equal(sum.Sum(nil), file.sum[:])
		}) {
			return true
		}
	}
}

// counted lists the entries of dir that SameContent compares.
func counted(dir string) ([]string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	var out []string
	for _, entry := range entries {
		if Ignored(entry.Name()) {
			continue
		}
		if entry.IsDir() {
			if inside, ok := counted(filepath.Join(dir, entry.Name())); ok && len(inside) == 0 {
				continue
			}
		}
		out = append(out, entry.Name())
	}
	return out, true
}

// holdsUncounted reports whether root holds an ignored name or an empty folder, which
// SameContent skips.
func holdsUncounted(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if Ignored(entry.Name()) {
			found = true
		} else if entry.IsDir() {
			inside, err := os.ReadDir(path)
			found = err == nil && len(inside) == 0
		}
		if found {
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Ignored names are clutter that operating systems and interpreters leave in folders.
// They are never part of a skill.
func Ignored(name string) bool {
	switch name {
	case ".DS_Store", "Thumbs.db", "desktop.ini", "__pycache__", ".git", "node_modules",
		".venv", ".pytest_cache", ".ruff_cache", ".mypy_cache":
		return true
	}
	return false
}

// Save copies a file or folder into the backup archive. A path in the home folder is saved
// by its path from there, and any other path by its whole path under outside-home/. Every
// distinct copy stays. Later copies get a number, such as "CLAUDE (2).md". Inside a
// zip, a saved instructions file or skill can't load as instructions. The archive is private
// to this user.
func (p Placer) Save(path string) error { return p.SaveAs(path, p.backupName(path)) }

// SaveLinked saves what each link points at, under the link's own name. It writes the
// archive once when it can, and otherwise once for each link. After an error, the copies
// before the failing link stay in the archive, and that link is returned.
func (p Placer) SaveLinked(links []string) (string, error) {
	if len(links) > 1 && p.saveTogether(links) {
		return "", nil
	}
	for _, link := range links {
		if err := p.SaveAs(LinkTarget(link), p.backupName(link)); err != nil {
			return link, err
		}
	}
	return "", nil
}

// saveTogether reports whether one write of the archive saved every link. If not, the
// archive is as it was. It names each copy from the old archive alone, so it refuses links
// where a copy in this write could change the name of a later one.
func (p Placer) saveTogether(links []string) bool {
	old, err := zip.OpenReader(p.Backup)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	var saved []*zip.File
	if old != nil {
		defer old.Close()
		saved = old.File
	}
	type linkedCopy struct{ target, name, dest string }
	var copies []linkedCopy
	for _, link := range links {
		item := linkedCopy{LinkTarget(link), p.backupName(link), ""}
		item.dest = freeName(item.name, saved)
		for number, tried := 1, ""; tried != item.dest; number++ {
			tried = numbered(item.name, number)
			if slices.ContainsFunc(copies, func(other linkedCopy) bool {
				return strings.HasPrefix(other.dest+"/", tried+"/") || strings.HasPrefix(tried, other.dest+"/")
			}) {
				return false
			}
		}
		if item.dest != item.name {
			files, err := readTree(item.target, nil, nil, "")
			if err != nil {
				return false
			}
			if holdsCopy(saved, item.name, files) {
				continue
			}
		}
		copies = append(copies, item)
	}
	if old != nil {
		// Windows can't replace an open file.
		old.Close()
	}
	if len(copies) == 0 {
		return true
	}
	return p.saveArchive(copies[0].name, func([]*zip.File) bool { return false }, func(writer *zip.Writer, _ string) error {
		for _, item := range copies {
			if _, err := readTree(item.target, nil, writer, item.dest); err != nil {
				return err
			}
		}
		return nil
	}) == nil
}

func (p Placer) backupName(path string) string {
	if rel, err := filepath.Rel(p.Home, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	volume := filepath.VolumeName(path)
	return "outside-home/" + strings.TrimLeft(filepath.ToSlash(strings.TrimSuffix(volume, ":")+path[len(volume):]), "/")
}

// SaveAs is Save with the name the copy gets inside the archive.
func (p Placer) SaveAs(path, name string) error {
	_, err := p.SaveEdit(path, name, nil)
	return err
}

type savedEntry struct {
	suffix string
	mode   fs.FileMode
	sum    [sha256.Size]byte
}

// SavedFile holds a copy from memory. Suffix is empty for a single file or starts
// with a slash for a file inside a folder.
type SavedFile struct {
	Suffix string
	Mode   fs.FileMode
	Data   []byte
}

func fileEntries(files []SavedFile) []savedEntry {
	entries := make([]savedEntry, len(files))
	for i, file := range files {
		entries[i] = savedEntry{file.Suffix, file.Mode, sha256.Sum256(file.Data)}
	}
	return entries
}

// HasFiles checks the staged copy again after an interrupted discard.
func (p Placer) HasFiles(name string, files []SavedFile) bool {
	archive, err := zip.OpenReader(p.Backup)
	if err != nil {
		return false
	}
	defer archive.Close()
	return holdsCopy(archive.File, name, fileEntries(files))
}

// SaveFiles keeps the files under one numbered name, like SaveAs for a folder.
func (p Placer) SaveFiles(name string, files []SavedFile) error {
	return p.saveArchive(name, func(old []*zip.File) bool {
		return holdsCopy(old, name, fileEntries(files))
	}, func(writer *zip.Writer, name string) error {
		for _, file := range files {
			header := &zip.FileHeader{Name: name + file.Suffix, Method: zip.Deflate}
			header.SetMode(file.Mode)
			entry, err := writer.CreateHeader(header)
			if err != nil {
				return err
			}
			if _, err := entry.Write(file.Data); err != nil {
				return err
			}
		}
		return nil
	})
}

// SavedEdit lists exactly the files that reached the archive, including
// ignored files when discarding a whole new skill. An empty record means
// the item was already deleted.
type SavedEdit struct {
	entries []savedEntry
	skip    func(string) bool
}

func (b SavedEdit) Matches(path string) bool {
	if len(b.entries) == 0 {
		_, err := os.Lstat(path)
		return errors.Is(err, fs.ErrNotExist)
	}
	current, err := readTree(path, b.skip, nil, "")
	return err == nil && slices.Equal(b.entries, current)
}

// Files yields the backed-up paths and exact versions. A directory has
// no content version and can only be removed while empty.
func (b SavedEdit) Files(yield func(string, string) bool) {
	for _, entry := range b.entries {
		if !yield(strings.TrimSuffix(entry.suffix, "/"), entry.version()) {
			return
		}
	}
}

func (e savedEntry) version() string {
	if e.mode.IsDir() {
		return ""
	}
	return fmt.Sprintf("%o %x", uint32(e.mode), e.sum)
}

// SavedVersion verifies the original after it has been moved aside.
func SavedVersion(path string) (string, error) {
	entries, err := readTree(path, nil, nil, "")
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || entries[0].mode.IsDir() {
		return "", fmt.Errorf("the backed up file at %s became a folder", path)
	}
	return entries[0].version(), nil
}

func (p Placer) SaveEdit(path, name string, skip func(string) bool) (SavedEdit, error) {
	var saved []savedEntry
	err := p.saveArchive(name, func(old []*zip.File) bool {
		var err error
		saved, err = readTree(path, skip, nil, "")
		return err == nil && holdsCopy(old, name, saved)
	}, func(writer *zip.Writer, name string) error {
		var err error
		saved, err = readTree(path, skip, writer, name)
		return err
	})
	return SavedEdit{entries: saved, skip: skip}, err
}

func (p Placer) saveArchive(name string, savedAlready func([]*zip.File) bool, add func(*zip.Writer, string) error) error {
	old, err := zip.OpenReader(p.Backup)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the existing backup at %s can't be read: %w", p.Show(p.Backup), err)
	}
	closeOld := func() {
		if old != nil {
			old.Close()
			old = nil
		}
	}
	defer closeOld()
	dest := name
	if old != nil {
		dest = freeName(name, old.File)
		if dest != name && savedAlready(old.File) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(p.Backup), 0o700); err != nil {
		return err
	}
	partial := p.Backup + ".tmp"
	out, err := os.OpenFile(partial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(partial)
	writer := zip.NewWriter(out)
	fail := func(err error) error {
		writer.Close()
		out.Close()
		return err
	}
	if old != nil {
		for _, item := range old.File {
			if err := writer.Copy(item); err != nil {
				return fail(err)
			}
		}
	}
	closeOld()
	err = add(writer, dest)
	if err != nil {
		return fail(err)
	}
	if err := writer.Close(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(partial, p.Backup)
}

// Keep one digest per entry so a batch needn't keep whole skills in memory.
func readTree(path string, skip func(string) bool, writer *zip.Writer, name string) ([]savedEntry, error) {
	var entries []savedEntry
	err := filepath.Walk(path, func(file string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if skip != nil && file != path && skip(file) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		suffix := ""
		if rel, _ := filepath.Rel(path, file); rel != "." {
			suffix = "/" + filepath.ToSlash(rel)
		}
		var data []byte
		switch {
		case info.IsDir():
			suffix += "/"
		case info.Mode()&fs.ModeSymlink != 0:
			var target string
			target, err = os.Readlink(file)
			data = []byte(target)
		default:
			data, err = readRegularFile(file, info)
		}
		if err != nil {
			return err
		}
		entries = append(entries, savedEntry{suffix, info.Mode(), sha256.Sum256(data)})
		if writer == nil {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name, header.Method = name+suffix, zip.Deflate
		entry, err := writer.CreateHeader(header)
		if err != nil || info.IsDir() {
			return err
		}
		_, err = entry.Write(data)
		return err
	})
	return entries, err
}

// ReadRegularFile rejects links and special files without waiting on a pipe.
func ReadRegularFile(file string) ([]byte, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	return readRegularFile(file, info)
}

func readRegularFile(file string, info fs.FileInfo) ([]byte, error) {
	if !info.Mode().IsRegular() {
		kind := "special file"
		if info.Mode()&fs.ModeNamedPipe != 0 {
			kind = "named pipe"
		}
		return nil, fmt.Errorf("%s is a %s. Move it out of the folder and try again", file, kind)
	}
	// A pipe can replace the file after Lstat. Open without waiting for a writer,
	// then check the open file before reading any bytes.
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("%s changed while it was being opened. Try again", file)
	}
	return io.ReadAll(f)
}

// Unlink turns a link into a real copy of what it points at, so the path keeps working once
// the library is gone. A link that points at nothing is removed.
func Unlink(path string) error {
	target := LinkTarget(path)
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		return os.Remove(path)
	} else if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(filepath.Dir(path), ".hangar-unlink-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	copied := filepath.Join(scratch, "copy")
	if err := copyTree(target, copied); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return os.Rename(copied, path)
}

func copyTree(from, to string) error {
	return filepath.Walk(from, func(file string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, file)
		dest := filepath.Join(to, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(dest, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(file)
			if err != nil {
				return err
			}
			return os.Symlink(link, dest)
		}
		data, err := readRegularFile(file, info)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, info.Mode().Perm())
	})
}
