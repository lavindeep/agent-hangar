package hangar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/checks"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// sourceFile sits inside an imported skill and records where it came from and which
// commit it was copied at. A copy never updates on its own.
const sourceFile = ".hangar-source.json"

// editManifest commits one change to hangar.toml straight to the library. Only a person
// calls these, from the dashboard or a terminal, so the call is the review.
func (d *Hangar) editManifest(subject string, edit func(m *manifest.Manifest, lib accepted) error) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	err = d.publish(&l, func(base string) (string, error) {
		lib, err := d.accepted(base)
		if err != nil {
			return "", err
		}
		m := lib.Manifest
		if err := edit(&m, lib); err != nil {
			return "", err
		}
		text := message(subject, map[string]string{"Kind": "assign"})
		return d.commitOn(base, text, d.owner(), func(ix *index) error {
			return ix.put(manifest.File, m.Encode(), false)
		})
	})
	if err != nil {
		return err
	}
	if err := d.saveLocal(l); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// AssignInstructions sets which instructions file a scope reads. scope is default, tool,
// machine or target, and an empty file clears the assignment.
func (d *Hangar) AssignInstructions(scope, key, file string) error {
	subject := fmt.Sprintf("Set instructions for %s to %s", d.label(scope, key), file)
	switch {
	case scope == "default":
		subject = "Set the default instructions to " + file
	case file == "":
		subject = fmt.Sprintf("Clear the instructions set for %s", d.label(scope, key))
	}
	return d.editManifest(subject, func(m *manifest.Manifest, lib accepted) error {
		if file != "" && !lib.Instructions[file] {
			return fmt.Errorf("instructions/%s isn't in the library", file)
		}
		if scope == "default" && file == "" {
			return errors.New("the default can't be cleared. Pick another file as the default instead")
		}
		return m.SetInstructions(scope, key, file)
	})
}

// AssignOnly limits a skill or subagent to the targets matching any selector. An empty
// list sends it everywhere.
func (d *Hangar) AssignOnly(kind, name string, only []string) error {
	subject := fmt.Sprintf("Send %s everywhere", name)
	if len(only) > 0 {
		labels := make([]string, len(only))
		for i, selector := range only {
			scope, key, _ := strings.Cut(selector, ":")
			labels[i] = d.label(scope, key)
		}
		subject = fmt.Sprintf("Limit %s to %s", name, strings.Join(labels, ", "))
	}
	return d.editManifest(subject, func(m *manifest.Manifest, lib accepted) error {
		known := lib.Skills[name]
		if kind == "agent" {
			known = lib.Agents[name+".md"]
		}
		if !known {
			return fmt.Errorf("%s %s isn't in the library", kind, name)
		}
		return m.SetOnly(kind, name, only)
	})
}

// label names a tool, machine or target the way the owner knows it, for a history subject.
func (d *Hangar) label(scope, key string) string {
	switch scope {
	case "tool":
		if layout, known := tools.For(tools.Tool(key)); known {
			return layout.Label
		}
	case "machine", "target":
		machine, _, _ := strings.Cut(key, "/")
		state, known := d.readState(machine)
		if !known {
			break
		}
		if scope == "machine" {
			return state.Name
		}
		for _, target := range state.Targets {
			if target.ID == key {
				return target.Name + " on " + state.Name
			}
		}
	}
	return key
}

// SetMode switches between review, where a person accepts every change, and auto.
func (d *Hangar) SetMode(mode string) error {
	if mode != manifest.ModeReview && mode != manifest.ModeAuto {
		return fmt.Errorf("%q isn't a mode. Use review or auto", mode)
	}
	return d.editManifest("Switch to "+mode+" mode", func(m *manifest.Manifest, _ accepted) error {
		m.Mode = mode
		return nil
	})
}

// Rollback undoes one accepted commit with a new commit, so later changes to other lines
// and other files stay.
func (d *Hangar) Rollback(commit string) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	err = d.publish(&l, func(base string) (string, error) {
		full, err := d.rollbackTarget(commit)
		if err != nil {
			return "", err
		}
		if _, err := d.repo.Run("merge-base", "--is-ancestor", full, base); err != nil {
			return "", fmt.Errorf("%s isn't part of the accepted history", short(full))
		}
		parent := d.rev(full + "^")
		tree, err := d.repo.Run("merge-tree", "--write-tree", "--merge-base="+full, base, parent)
		if gitx.Code(err) == 1 {
			return "", errors.New("a later change touched the same lines, so this can't be rolled back cleanly. Roll back the later change first")
		}
		if err != nil {
			return "", err
		}
		tree, _, _ = strings.Cut(tree, "\n")
		if tree == d.rev(base+"^{tree}") {
			return "", errors.New("there is nothing left to roll back. A later change already undid it")
		}
		// Git can undo a skill's addition cleanly while leaving files added later
		// in its folder. Without SKILL.md no tool could read that skill.
		files, err := d.diffFiles(base, tree, "skills")
		if err != nil {
			return "", err
		}
		for _, file := range files {
			item := itemOf(file.Path)
			if file.Status == "deleted" && file.Path == item+"/SKILL.md" && d.rev(tree+":"+item) != "" {
				return "", fmt.Errorf("rolling this back would leave %s without its SKILL.md. Remove the other files in that skill or roll back their changes first", item)
			}
		}
		subject, _ := d.repo.Run("log", "-1", "--format=%s", full)
		text := message("Roll back: "+subject, map[string]string{"Kind": "rollback", "Rollback": full})
		return d.commitTree(tree, []string{base}, text, d.owner())
	})
	if err != nil {
		return err
	}
	if err := d.saveLocal(l); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// CanRollBack says why commit can't be rolled back, so the owner isn't asked first.
func (d *Hangar) CanRollBack(commit string) error {
	_, err := d.rollbackTarget(commit)
	return err
}

func (d *Hangar) rollbackTarget(commit string) (string, error) {
	full := d.rev(commit + "^{commit}")
	if full == "" {
		return "", fmt.Errorf("%s isn't a commit in the library", commit)
	}
	if d.rev(full+"^") == "" {
		return "", errors.New("the first commit of the library can't be rolled back")
	}
	return full, nil
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ImportFiles writes dropped files into this machine's clone as a new library item. It
// then waits like any other change, so the owner sees what it holds before it spreads.
// kind is skill, instructions or agent. files maps a path inside the item to its content.
func (d *Hangar) ImportFiles(kind, name string, files map[string][]byte) error {
	if len(files) == 0 {
		return errors.New("nothing was dropped")
	}
	name = strings.TrimSuffix(strings.TrimSpace(name), ".md")
	if problem := nameProblem(name); problem != "" {
		return errors.New(problem)
	}
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	var item string
	out := map[string][]byte{}
	switch kind {
	case "skill":
		item = "skills/" + name
		// A dropped folder arrives as "name/SKILL.md". Take the folder's own name off.
		prefix := commonFolder(files)
		for rel, content := range files {
			rel = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
			rel = strings.TrimPrefix(rel, prefix)
			// A drop leaves out what a link's import does, such as .git in any letter case, or a
			// .gitignore, which would hide the skill's other files from review.
			if _, ok := importPath(rel); !ok {
				continue
			}
			out[item+"/"+rel] = content
		}
		if _, has := out[item+"/SKILL.md"]; !has {
			return errors.New("a skill needs a SKILL.md at its top level, and what was dropped has none")
		}
	case "instructions", "agent":
		if len(files) != 1 {
			return fmt.Errorf("drop one Markdown file for %s", kind)
		}
		item = map[string]string{"instructions": "instructions/", "agent": "agents/"}[kind] + name + ".md"
		for _, content := range files {
			out[item] = content
		}
	default:
		return fmt.Errorf("%q isn't skill, instructions or agent", kind)
	}
	if err := d.mustBeNew(item); err != nil {
		return err
	}
	// The item is claimed before anything is written, so a failure removes only what this
	// drop made. A skill's folder is claimed with Mkdir, a single file by creating it.
	claimed := false
	if kind == "skill" {
		if err := os.Mkdir(d.libraryPath(item), 0o755); err != nil {
			return err
		}
		claimed = true
	}
	for rel, content := range out {
		full := d.libraryPath(rel)
		if err = os.MkdirAll(filepath.Dir(full), 0o755); err == nil {
			err = createFile(full, content, dropMode(content))
		}
		claimed = claimed || err == nil
		if errors.Is(err, fs.ErrExist) {
			err = fmt.Errorf("%s names a file already written from this drop, as names that differ only in letter case do on this computer. Rename one of them and drop it again", path.Base(rel))
		}
		if err != nil {
			if claimed {
				os.RemoveAll(d.libraryPath(item))
			}
			return err
		}
	}
	_, err = d.sync()
	return err
}

// nameProblem says why name can't name a library item on every system, or returns "".
func nameProblem(name string) string {
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	device := len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9'
	switch {
	case !safeName.MatchString(name):
		return fmt.Sprintf("%q can't be a name. Use letters, digits, dots, dashes and underscores", name)
	case strings.HasSuffix(name, "."):
		return fmt.Sprintf("%q ends with a dot, which Windows drops from a name. Pick a name without one", name)
	case device || stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL":
		return fmt.Sprintf("%q is reserved on Windows. Pick another name", name)
	}
	return ""
}

func (d *Hangar) libraryNames(head, dir string) ([]string, error) {
	listing, err := d.repo.Raw(gitx.Cmd{}, "ls-tree", "--name-only", "-z", head, "--", dir)
	if err != nil {
		return nil, err
	}
	return strings.Split(string(listing), "\x00"), nil
}

// checkCase compares a proposed name with the library and, on import, the local folder too.
func (d *Hangar) checkCase(head, item string, entries []os.DirEntry) error {
	dir, _ := path.Split(item)
	others, err := d.libraryNames(head, dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		others = append(others, dir+entry.Name())
	}
	for _, other := range others {
		if other != item && strings.EqualFold(other, item) {
			return fmt.Errorf("%s differs from %s only in letter case, which macOS and Windows read as the same name. Pick another name", item, other)
		}
	}
	return nil
}

func (d *Hangar) mustBeNew(item string) error {
	if d.rev(d.head()+":"+item) != "" {
		return fmt.Errorf("%s is already in the library. Edit it in place, and the edit will wait here for you", item)
	}
	entries, err := os.ReadDir(d.libraryPath(path.Dir(item)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := d.checkCase(d.head(), item, entries); err != nil {
		return err
	}
	if _, err := os.Lstat(d.libraryPath(item)); err == nil {
		// A rollback leaves what the library never held, such as a .venv, in the folder. The
		// owner is told to delete it only when it is the clone's own, not through a link.
		edits, err := d.localEdits()
		parent, parentErr := os.Lstat(filepath.Dir(d.libraryPath(item)))
		if err == nil && parentErr == nil && parent.IsDir() && strings.HasPrefix(item, "skills/") && !slices.ContainsFunc(edits, func(e statusEntry) bool { return itemOf(e.Path) == item && !hasIgnoredPart(e.Path) }) {
			return fmt.Errorf("%s's folder is still here from before, and nothing in it waits for review. It can hold files Agent Hangar leaves out, such as a .venv. Delete %s, then import the skill again", item, d.libraryPath(item))
		}
		return fmt.Errorf("%s is already waiting for your review on this machine", item)
	}
	// An import writes files. The folder they go in must be the clone's own, not a link
	// that leads out of it.
	parent := filepath.Dir(d.libraryPath(item))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(parent)
	root, rootErr := filepath.EvalSymlinks(d.repo.Dir)
	if err != nil || rootErr != nil || !within(resolved, root) {
		return fmt.Errorf("%s isn't a plain folder inside the library, so nothing was written", parent)
	}
	return nil
}

// commonFolder returns "folder/" when every path starts with the same first folder.
func commonFolder(files map[string][]byte) string {
	first := ""
	for rel := range files {
		rel = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
		folder, _, nested := strings.Cut(rel, "/")
		if !nested || (first != "" && folder != first) {
			return ""
		}
		first = folder
	}
	if first == "" {
		return ""
	}
	return first + "/"
}

// ImportLink copies one skill out of someone else's git repository into this machine's
// clone, records the commit it was copied at, and leaves it waiting for review. link is a
// repository address, optionally a GitHub page address that points at a folder in it.
func (d *Hangar) ImportLink(link string) (string, error) {
	repoURL, tree, refType, folder, err := parseLink(link)
	if err != nil {
		return "", err
	}
	ref, inTree, format, err := findRef(repoURL, tree, refType)
	if err != nil {
		return "", err
	}
	// A page address names its own folder, even the top. What follows # there is a place on
	// the page, such as #readme.
	if tree != "" {
		folder = inTree
	}
	if folder, err = insideRepository(folder); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp("", "hangar-import-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	// The skill is read from git's own records, not from checked out files. A link in the
	// repository then can't lead the copy elsewhere on this machine, and sizes are known
	// before anything is read.
	src := gitx.Repo{Dir: temp}
	rev := "HEAD"
	if ref == "" {
		_, err = (gitx.Repo{}).Run("clone", "--quiet", "--depth", "1", "--no-checkout", "--", repoURL, temp)
	} else if _, err = src.Run("init", "--quiet", "--object-format="+format); err == nil {
		// git clone --branch takes neither a commit nor a full ref, so a page link's ref is
		// fetched, into a repository of the same object format as the one it comes from.
		_, err = src.Run("fetch", "--quiet", "--depth", "1", "--", repoURL, ref)
		rev = "FETCH_HEAD"
	}
	if err != nil {
		return "", fetchFailed(repoURL, err)
	}
	commit, err := src.Run("rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s at that link isn't a commit: %w", repoURL, err)
	}
	list := []string{"ls-tree", "-r", "-l", "-z", commit}
	if folder != "" {
		list = append(list, "--", folder)
	}
	listing, err := src.Raw(gitx.Cmd{}, list...)
	if err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", repoURL, err)
	}
	prefix := ""
	if folder != "" {
		prefix = folder + "/"
	}
	type blob struct {
		local, oid string
		executable bool
	}
	var files []blob
	var inside []string
	skillBlob, total := "", 0
	for _, record := range bytes.Split(listing, []byte{0}) {
		meta, file, found := strings.Cut(string(record), "\t")
		fields := strings.Fields(meta)
		rel, under := strings.CutPrefix(file, prefix)
		// Only plain files are copied. A link could point anywhere on this machine.
		if !found || !under || len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		if rel != "SKILL.md" && path.Base(rel) == "SKILL.md" {
			inside = append(inside, prefix+path.Dir(rel))
		}
		local, copied := importPath(rel)
		if !copied {
			continue
		}
		size, _ := strconv.Atoi(fields[3])
		total += size
		files = append(files, blob{local: local, oid: fields[2], executable: fields[0] == "100755"})
		if rel == "SKILL.md" {
			skillBlob = fields[2]
		}
	}
	if skillBlob == "" {
		switch {
		case len(inside) == 1:
			return "", fmt.Errorf("there is no SKILL.md at that link. The one below it is in %s. Import %s instead", inside[0], linkTo(repoURL, tree != "", commit, inside[0]))
		case len(inside) > 10:
			return "", fmt.Errorf("that folder holds %d skills: %s and %d more. A link such as %s imports one of them", len(inside), strings.Join(inside[:10], ", "), len(inside)-10, linkTo(repoURL, tree != "", commit, inside[0]))
		case len(inside) > 1:
			return "", fmt.Errorf("that folder holds %d skills: %s. A link such as %s imports one of them", len(inside), strings.Join(inside, ", "), linkTo(repoURL, tree != "", commit, inside[0]))
		}
		return "", errors.New("there is no SKILL.md at that link or in any folder under it, so it holds no skill. Paste a link to the folder that holds the skill's SKILL.md")
	}
	if total > scanLimit {
		return "", fmt.Errorf("that skill holds more than %d MiB of files, the most Agent Hangar copies", scanLimit>>20)
	}
	skillFile, err := src.Raw(gitx.Cmd{}, "cat-file", "blob", skillBlob)
	if err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", repoURL, err)
	}
	name := path.Base(folder)
	if folder == "" || nameProblem(name) != "" {
		name = checks.Frontmatter(skillFile)["name"]
	}
	if !safeName.MatchString(name) {
		given := fmt.Sprintf("its SKILL.md names it %q", name)
		if name == "" {
			given = "its SKILL.md gives no name"
		}
		if folder != "" {
			given = fmt.Sprintf("its folder is %q and %s", path.Base(folder), given)
		}
		return "", fmt.Errorf("the skill has no name the library can use: %s. A name starts with an ASCII letter or digit, then may also hold dots, dashes and underscores. In a copy of the repository, put such a name on the name: line of its SKILL.md, commit it, and import from the copy", given)
	}
	// A folder name that fails here was swapped for the SKILL.md name above, so SKILL.md is what to fix.
	if problem := nameProblem(name); problem != "" {
		return "", fmt.Errorf("%s. In a copy of the repository, put that name on the name: line of its SKILL.md, commit it, and import from the copy", problem)
	}
	release, err := d.lock()
	if err != nil {
		return "", err
	}
	defer release()
	item := "skills/" + name
	if err := d.mustBeNew(item); err != nil {
		return "", err
	}
	dest := d.libraryPath(item)
	// The source record goes in first, so a skill copied only in part still waits for a person.
	record, _ := json.MarshalIndent(map[string]string{"url": cleanURL(repoURL), "path": folder, "commit": commit}, "", "  ")
	// Mkdir claims the folder, so the cleanup below removes only what this import made.
	if err = os.Mkdir(dest, 0o755); err != nil {
		return "", err
	}
	err = os.WriteFile(filepath.Join(dest, sourceFile), append(record, '\n'), 0o644)
	for _, file := range files {
		if err != nil {
			break
		}
		var content []byte
		if content, err = src.Raw(gitx.Cmd{}, "cat-file", "blob", file.oid); err != nil {
			break
		}
		mode := os.FileMode(0o644)
		if file.executable {
			mode = 0o755
		}
		target := filepath.Join(dest, file.local)
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
			err = createFile(target, content, mode)
		}
		if errors.Is(err, fs.ErrExist) {
			err = fmt.Errorf("%s names a file the import already wrote, as names that differ only in letter case do on this computer. Ask the skill's author to rename it", file.local)
		}
	}
	if err != nil {
		os.RemoveAll(dest)
		return "", err
	}
	_, err = d.sync()
	return name, err
}

// dropMode picks a dropped file's mode. A browser doesn't pass the executable bit on, so a
// file that starts with #! is taken to be a script and kept runnable.
func dropMode(content []byte) os.FileMode {
	if bytes.HasPrefix(content, []byte("#!")) {
		return 0o755
	}
	return 0o644
}

// createFile writes a new file and fails if the name already holds one. On some disks two
// names reach the same file, and an import must not overwrite its own source record.
func createFile(path string, content []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// importPath turns a path inside an imported skill into one to write, or reports false for
// a file that is left out. The skill's ignore rules would hide files, the source record
// among them, from review. Windows drops a trailing dot or space, so such a name could
// stand for one of these.
func importPath(rel string) (string, bool) {
	local, err := filepath.Localize(rel)
	if err != nil || strings.EqualFold(rel, sourceFile) {
		return "", false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.TrimRight(part, ". ") != part || place.Ignored(part) || strings.EqualFold(part, ".git") || strings.EqualFold(part, ".gitignore") {
			return "", false
		}
	}
	return local, true
}

func within(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// fetchFailed says what to check when git couldn't reach a repository.
func fetchFailed(repoURL string, err error) error {
	return fmt.Errorf("couldn't fetch %s. Check the address. For a private repository, Agent Hangar uses git's own login, so make sure git on this machine can clone it: %w", repoURL, err)
}

// gitlabPage finds the first "/-/tree/" or "/-/blob/", which GitLab puts between the
// repository and the page, as in group/repo/-/tree/main/skills/pdf.
var gitlabPage = regexp.MustCompile(`(?s)^(.+?)/-/((?:tree|blob)/.+)$`)

var fullCommit = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// parseLink splits a link into a repository address, the "ref/folder" part of a GitHub or
// GitLab page address like github.com/owner/repo/tree/main/skills/pdf or
// gitlab.com/group/repo/-/tree/main/skills/pdf, and a folder given as "address#folder",
// which works for any git address. refType is GitLab's ?ref_type=heads or tags, which says
// whether the page shows a branch or a tag.
func parseLink(link string) (repoURL, tree, refType, folder string, err error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", "", "", "", errors.New("paste a link to a skill in a git repository")
	}
	if strings.HasPrefix(link, "-") {
		return "", "", "", "", fmt.Errorf("%q isn't a repository address", link)
	}
	link, folder, _ = strings.Cut(link, "#")
	repoURL, page := link, ""
	parsed, parseErr := url.Parse(link)
	if parseErr == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") {
		host := strings.TrimPrefix(strings.ToLower(parsed.Host), "www.")
		urlPath := strings.Trim(parsed.Path, "/")
		if host == "github.com" {
			parts := strings.SplitN(urlPath, "/", 3)
			if len(parts) < 2 {
				return "", "", "", "", fmt.Errorf("%s doesn't name a repository", link)
			}
			repoURL = "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
			if len(parts) == 3 {
				page = parts[2]
			}
		}
		if match := gitlabPage.FindStringSubmatch(urlPath); match != nil && host != "github.com" {
			repoURL = (&url.URL{Scheme: parsed.Scheme, User: parsed.User, Host: parsed.Host, Path: "/" + match[1]}).String()
			page, refType = match[2], strings.ToLower(parsed.Query().Get("ref_type"))
			if refType != "heads" && refType != "tags" {
				refType = "" // GitLab reads any other value as no ref_type
			}
		}
	}
	if kind, rest, found := strings.Cut(page, "/"); found && (kind == "tree" || kind == "blob") {
		parts := strings.Split(rest, "/")
		if kind == "blob" && len(parts) > 1 {
			parts = parts[:len(parts)-1] // a link to SKILL.md itself
		}
		tree = strings.Join(parts, "/")
	}
	return repoURL, tree, refType, folder, nil
}

// insideRepository cleans a folder named in a link. "." and "" both mean the top.
func insideRepository(folder string) (string, error) {
	folder = path.Clean("./" + strings.Trim(folder, "/"))
	switch {
	case folder == ".":
		return "", nil
	case folder == ".." || strings.HasPrefix(folder, "../"):
		return "", fmt.Errorf("%s is outside the repository. Name a folder inside it, like #skills/pdf", folder)
	}
	return folder, nil
}

// linkTo is a link to dir in the repository. A page link names the commit that was read,
// since a branch name followed by a folder can read as a longer tag. The closing slash
// keeps a space at the end of dir.
func linkTo(repoURL string, page bool, commit, dir string) string {
	link, err := url.Parse(repoURL)
	if !page || err != nil {
		return repoURL + "#" + dir + "/"
	}
	if link.Host == "github.com" {
		link.Path += "/tree/" + commit + "/" + dir
	} else {
		link.Path += "/-/tree/" + commit + "/" + dir
	}
	return link.String()
}

// findRef splits "ref/folder" from a page address into a ref to fetch and a folder.
// A branch or tag name can hold slashes, so the longest one the repository has that starts
// tree wins, and a branch beats a tag of the same name, as in git clone --branch. Otherwise
// the first part is the ref, which can be a commit. An empty tree means the default branch.
// refType "heads" or "tags" keeps only branches or only tags. format is the repository's
// object format, read from the length of the ids it lists.
func findRef(repoURL, tree, refType string) (ref, folder, format string, err error) {
	if tree == "" {
		return "", "", "", nil
	}
	// A full commit id is that commit, before any branch or tag, as GitLab reads it.
	if first, rest, _ := strings.Cut(tree, "/"); refType == "" && fullCommit.MatchString(first) {
		format = "sha1"
		if len(first) == 64 {
			format = "sha256"
		}
		return first, rest, format, nil
	}
	refs, err := (gitx.Repo{}).Run("ls-remote", "--refs", "--", repoURL)
	if err != nil {
		return "", "", "", fetchFailed(repoURL, err)
	}
	ref, folder, _ = strings.Cut(tree, "/")
	format = "sha1"
	best, bestIsBranch := "", false
	for _, line := range strings.Split(refs, "\n") {
		id, full, _ := strings.Cut(line, "\t")
		if len(id) == 64 {
			format = "sha256"
		}
		name, branch := strings.CutPrefix(full, "refs/heads/")
		tag := false
		if !branch {
			name, tag = strings.CutPrefix(full, "refs/tags/")
		}
		if !(branch || tag) || (refType == "heads" && !branch) || (refType == "tags" && !tag) || !strings.HasPrefix(tree+"/", name+"/") {
			continue
		}
		if len(name) > len(best) || (len(name) == len(best) && branch && !bestIsBranch) {
			best, bestIsBranch = name, branch
			ref, folder = full, strings.TrimPrefix(tree[len(name):], "/")
		}
	}
	// Fetching the first part as it stands could find a branch where the page showed a tag.
	if best == "" && refType != "" {
		kind := map[string]string{"heads": "branch", "tags": "tag"}[refType]
		return "", "", "", fmt.Errorf("%s has no %s that this link names. It may have been deleted or renamed. Copy the link again from the repository's page", repoURL, kind)
	}
	return ref, folder, format, nil
}
