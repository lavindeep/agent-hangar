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

// Rules and reversals publish directly, then apply the accepted result on this machine.
func (d *Hangar) editLibrary(build func(base string) (string, error)) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	err = d.publish(&l, build)
	if err != nil {
		return err
	}
	if err := d.saveLocal(l); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// editManifest commits one change to hangar.toml straight to the library. Only a person
// calls these, from the dashboard or a terminal, so the call is the review.
func (d *Hangar) editManifest(subject string, edit func(m *manifest.Manifest, lib accepted) error) error {
	return d.editManifestAt("", subject, edit)
}

func (d *Hangar) editManifestAt(head, subject string, edit func(m *manifest.Manifest, lib accepted) error) error {
	return d.editLibrary(func(base string) (string, error) {
		if head != "" && head != base {
			return "", errors.New("the library changed. Refresh and reopen the rule to review it again")
		}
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
}

// AssignInstructions sets which instructions file a scope reads. scope is default, tool,
// machine or target, and an empty file clears the assignment.
func (d *Hangar) AssignInstructions(scope, key, file string) error {
	return d.AssignInstructionsAt("", scope, key, file, nil)
}

// AssignInstructionsAt saves a reviewed rule and the choices for every target where it
// conflicts. Older callers without a library commit can still set a single rule.
func (d *Hangar) AssignInstructionsAt(head, scope, key, file string, overrides map[string]string) error {
	if head == "" && overrides != nil {
		return errors.New("reopen the rule to check the latest library before saving")
	}
	subject := fmt.Sprintf("Set instructions for %s to %s", d.label(scope, key), file)
	switch {
	case scope == "default":
		subject = "Set the default instructions to " + file
	case file == "":
		subject = fmt.Sprintf("Clear the instructions set for %s", d.label(scope, key))
	}
	if n := len(overrides); n == 1 {
		subject += " with one exception"
	} else if n > 1 {
		subject += fmt.Sprintf(" with %d exceptions", n)
	}
	return d.editManifestAt(head, subject, func(m *manifest.Manifest, lib accepted) error {
		set := func(scope, key, file string) error {
			if file != "" && !lib.Instructions[file] {
				return fmt.Errorf("instructions/%s isn't in the library", file)
			}
			if scope == "default" && file == "" {
				return errors.New("the default can't be cleared. Pick another file as the default instead")
			}
			if scope != "default" && key == "" {
				return errors.New("choose a tool or machine for this rule")
			}
			return m.SetInstructions(scope, key, file)
		}
		if err := set(scope, key, file); err != nil || head == "" {
			return err
		}
		// Recheck conflicts after fetching. A machine may have reported another tool.
		selector := []string{scope + ":" + key}
		states, _, err := d.states()
		if err != nil {
			return err
		}
		applied := 0
		for _, state := range states {
			for _, t := range state.Targets {
				ref := manifest.Target{ID: t.ID, Tool: tools.Tool(t.Tool), Machine: state.ID}
				if !manifest.Matches(selector, ref) {
					continue
				}
				if _, err := m.InstructionsFor(ref); err == nil {
					continue
				}
				if scope == "target" {
					return fmt.Errorf("the tool and machine rules disagree. Change one before removing the rule for %s on %s", t.Name, state.Name)
				}
				if overrides[t.ID] == "" {
					return fmt.Errorf("choose a file for %s on %s before saving", t.Name, state.Name)
				}
				if err := set("target", t.ID, overrides[t.ID]); err != nil {
					return err
				}
				applied++
			}
		}
		if applied != len(overrides) {
			return errors.New("the tools that need a choice changed. Refresh and reopen this rule")
		}
		return nil
	})
}

// AssignOnly limits a skill or subagent to the targets matching any selector. An empty
// list sends it everywhere.
func (d *Hangar) AssignOnly(kind, name string, only []string) error {
	return d.AssignOnlyAt("", kind, name, only)
}

// AssignOnlyAt rejects saving an outdated dashboard preview.
func (d *Hangar) AssignOnlyAt(head, kind, name string, only []string) error {
	subject := fmt.Sprintf("Send %s everywhere", name)
	if len(only) > 0 {
		labels := make([]string, len(only))
		for i, selector := range only {
			scope, key, _ := strings.Cut(selector, ":")
			labels[i] = d.label(scope, key)
		}
		subject = fmt.Sprintf("Limit %s to %s", name, strings.Join(labels, ", "))
	}
	return d.editManifestAt(head, subject, func(m *manifest.Manifest, lib accepted) error {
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
	return d.RollbackAt("", commit)
}

// RollbackAt checks the version the owner reviewed after each fetch, including push retries.
func (d *Hangar) RollbackAt(head, commit string) error {
	return d.editLibrary(func(base string) (string, error) {
		if head != "" && head != base {
			return "", errors.New("the library changed. Refresh History and review the change again")
		}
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
		// Undoing a new skill must not strand files added later. A folder
		// already present in the parent can return to its notes-only state.
		files, err := d.diffFiles(base, tree, "skills")
		if err != nil {
			return "", err
		}
		for _, file := range files {
			item := itemOf(file.Path)
			if file.Status != "deleted" || file.Path != item+"/SKILL.md" {
				continue
			}
			if d.rev(tree+":"+item) != "" && d.rev(parent+":"+item) == "" {
				return "", fmt.Errorf("rolling this back would leave %s without its SKILL.md. Remove the other files in that skill or roll back their changes first", item)
			}
		}
		subject, _ := d.repo.Run("log", "-1", "--format=%s", full)
		text := message("Roll back: "+subject, map[string]string{"Kind": "rollback", "Rollback": full})
		return d.commitTree(tree, []string{base}, text, d.owner())
	})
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
	batch := make(map[string]importFile, len(files))
	switch kind {
	case "skill":
		item = "skills/" + name
		// A dropped folder arrives as "name/SKILL.md". Take the folder's own name off.
		prefix := commonFolder(files)
		paths := importPaths{}
		for rel, content := range files {
			rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
			rel = strings.TrimPrefix(rel, prefix)
			copyFile, err := paths.add(rel)
			if err != nil {
				return err
			}
			if !copyFile {
				continue
			}
			if err := checkLFS(rel, content); err != nil {
				return err
			}
			batch[rel] = droppedFile(content)
		}
		if _, hasSkill := batch["SKILL.md"]; !hasSkill {
			return errors.New("a skill needs a SKILL.md at its top level, and what was dropped has none")
		}
		if config, ok := batch[".gitmodules"]; ok {
			if err := paths.checkSubmodules(config.content); err != nil {
				return err
			}
		}
	case "instructions", "agent":
		if len(files) != 1 {
			return fmt.Errorf("drop one Markdown file for %s", kind)
		}
		item = map[string]string{"instructions": "instructions/", "agent": "agents/"}[kind] + name + ".md"
		for _, content := range files {
			batch[""] = droppedFile(content)
		}
	default:
		return fmt.Errorf("%q isn't skill, instructions or agent", kind)
	}
	if err := d.writeImport(item, batch, nil); err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// nameProblem says why name can't name a library item on every system, or returns "".
func nameProblem(name string) string {
	switch {
	case !safeName.MatchString(name):
		return fmt.Sprintf("%q can't be a name. Use letters, digits, dots, dashes and underscores", name)
	case strings.HasSuffix(name, "."):
		return fmt.Sprintf("%q ends with a dot, which Windows drops from a name. Pick a name without one", name)
	case windowsDevice.MatchString(name):
		return fmt.Sprintf("%q is reserved on Windows. Pick another name", name)
	}
	return ""
}

// checkCase compares a proposed name with the library and, on import, the local folder too.
func (d *Hangar) checkCase(head, item string, entries []os.DirEntry) error {
	dir, _ := path.Split(item)
	others, err := d.repo.TreeNames(head, "--", dir)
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
	if err != nil || rootErr != nil || !place.Within(resolved, root) {
		return fmt.Errorf("%s isn't a plain folder inside the library, so nothing was written", parent)
	}
	return nil
}

// commonFolder returns "folder/" when every path starts with the same first folder.
func commonFolder(files map[string][]byte) string {
	first := ""
	for rel := range files {
		rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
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
	// With one of these set, git would write the import's remote and partial clone settings
	// into that other repository.
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		if _, set := os.LookupEnv(name); set {
			return "", fmt.Errorf("%s is set, which points git at another repository. Unset it, then import the skill again", name)
		}
	}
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
	src := gitx.Repo{Dir: filepath.Join(temp, "partial"), NoFetch: true}
	err = fetchCommit(src.Dir, repoURL, ref, format, "--filter=blob:none")
	// Whatever stops the short way, except a server too slow for either, the whole commit
	// is the other way to get the skill.
	whole := func() error {
		src.Dir = filepath.Join(temp, "whole")
		return fetchCommit(src.Dir, repoURL, ref, format)
	}
	if err != nil && gitx.Code(err) != gitx.TimedOut {
		err = whole()
	}
	if err != nil {
		return "", fetchFailed(repoURL, err)
	}
	rev := "HEAD"
	if ref != "" {
		rev = "FETCH_HEAD"
	}
	commit, err := src.Run("rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s at that link isn't a commit: %w", repoURL, err)
	}
	listing, err := src.TreeWithoutSizes(commit, folder)
	if err != nil {
		return "", fmt.Errorf("couldn't read %s: %w", repoURL, err)
	}
	prefix := ""
	if folder != "" {
		prefix = folder + "/"
	}
	var files []gitx.Entry
	var ids []string
	var inside []string
	paths := importPaths{{"", foldImportName(sourceFile)}: sourceFile}
	var pathErr error
	hasSkill := false
	for _, entry := range listing {
		file, mode := entry.Path, entry.Mode
		if file == folder && mode == "160000" {
			return "", missingSubmodule(file)
		}
		rel, under := strings.CutPrefix(file, prefix)
		if !under {
			continue
		}
		// A link could point anywhere on this machine. A submodule needs a separate repository.
		if mode != "100644" && mode != "100755" && mode != "160000" {
			continue
		}
		if mode != "160000" && path.Base(rel) == "SKILL.md" {
			if rel == "SKILL.md" {
				hasSkill = true
			} else {
				inside = append(inside, prefix+path.Dir(rel))
			}
		}
		// A link to a collection should still suggest the individual skills below it.
		if pathErr != nil {
			continue
		}
		var copied bool
		copied, pathErr = paths.add(rel)
		if !copied {
			continue
		}
		if mode == "160000" {
			pathErr = missingSubmodule(rel)
			continue
		}
		ids = append(ids, entry.OID)
		entry.Path = rel
		files = append(files, entry)
	}
	if !hasSkill {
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
	if pathErr != nil {
		return "", pathErr
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	sizes, total := src.Sizes(ids), 0
	// A server without the filter has sent everything already.
	if len(sizes) < len(ids) {
		if err = fetchFiles(src.Dir, ids); err != nil && gitx.Code(err) != gitx.TimedOut {
			err = whole()
		}
		if err != nil {
			return "", fetchFailed(repoURL, err)
		}
		sizes = src.Sizes(ids)
	}
	for _, file := range files {
		size, known := sizes[file.OID]
		if !known {
			return "", fmt.Errorf("couldn't read %s from %s", file.Path, repoURL)
		}
		total += size
	}
	if total > scanLimit {
		return "", fmt.Errorf("that skill holds more than %d MiB of files, the most Agent Hangar copies", scanLimit>>20)
	}
	contents, err := src.Blobs(ids)
	if err != nil {
		return "", fmt.Errorf("couldn't read the skill from %s: %w", repoURL, err)
	}
	batch := make(map[string]importFile, len(files))
	for _, file := range files {
		content, ok := contents[file.OID]
		if !ok {
			return "", fmt.Errorf("couldn't read %s from %s", file.Path, repoURL)
		}
		if err := checkLFS(file.Path, content); err != nil {
			return "", err
		}
		batch[file.Path] = importFile{content, file.Mode == "100755"}
	}
	name := path.Base(folder)
	if folder == "" || nameProblem(name) != "" {
		name = checks.Frontmatter(batch["SKILL.md"].content)["name"]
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
	record, _ := json.MarshalIndent(map[string]string{"url": cleanURL(repoURL), "path": folder, "commit": commit}, "", "  ")
	if err := d.writeImport(item, batch, append(record, '\n')); err != nil {
		return "", err
	}
	_, err = d.sync()
	return name, err
}

// importRemote is a name no owner's git settings are likely to hold settings for.
const importRemote = "hangar-import"

// fetchCommit fetches one commit into a new repository at dir. An empty ref is the default
// branch.
func fetchCommit(dir, repoURL, ref, format string, filter ...string) error {
	git, fresh := gitx.Repo{Dir: dir}, gitx.Repo{}
	if ref == "" {
		args := append([]string{"clone", "--quiet", "--depth", "1", "--no-checkout", "--origin", importRemote}, filter...)
		_, err := fresh.Run(append(args, "--", repoURL, dir)...)
		return err
	}
	// git clone --branch takes neither a commit nor a full ref, so a page link's ref is
	// fetched, into a repository of the same object format as the one it comes from.
	if _, err := fresh.Run("init", "--quiet", "--object-format="+format, "--", dir); err != nil {
		return err
	}
	if _, err := git.Run("remote", "add", "--", importRemote, repoURL); err != nil {
		return err
	}
	args := append([]string{"fetch", "--quiet", "--depth", "1", "--no-tags"}, filter...)
	_, err := git.Run(append(args, "--", importRemote, ref)...)
	return err
}

// fetchFiles gets files by id in one trip, into a repository that has their commit.
// --refetch stops git from telling the server it has the commit, and so all its files. A
// check for submodules would fetch .gitmodules alone.
func fetchFiles(dir string, ids []string) error {
	_, err := gitx.Repo{Dir: dir}.RunWith(gitx.Cmd{Stdin: []byte(strings.Join(ids, "\n") + "\n")},
		"fetch", "--quiet", "--refetch", "--recurse-submodules=no", "--no-auto-maintenance", "--no-tags",
		"--no-write-fetch-head", "--filter=blob:none", "--stdin", importRemote)
	return err
}

type importFile struct {
	content    []byte
	executable bool
}

// Browsers omit the executable bit. Keep scripts with a shebang runnable.
func droppedFile(content []byte) importFile {
	return importFile{content, bytes.HasPrefix(content, []byte("#!"))}
}

// A skill claims its folder with Mkdir. A single file claims its name
// with exclusive creation. Clean up only what this import created.
func (d *Hangar) writeImport(item string, files map[string]importFile, record []byte) error {
	if err := d.mustBeNew(item); err != nil {
		return err
	}
	dest := d.libraryPath(item)
	skill := strings.HasPrefix(item, "skills/")
	if skill {
		if err := os.Mkdir(dest, 0o755); err != nil {
			return err
		}
	}
	// Record the source first so even a partial copy waits for review.
	var err error
	if record != nil {
		err = createFile(filepath.Join(dest, sourceFile), record, 0o644)
	}
	for _, rel := range sortedKeys(files) {
		if err != nil {
			break
		}
		file := files[rel]
		target := filepath.Join(dest, filepath.FromSlash(rel))
		mode := os.FileMode(0o644)
		if file.executable {
			mode = 0o755
		}
		if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
			err = createFile(target, file.content, mode)
		}
		if errors.Is(err, fs.ErrExist) {
			if record != nil {
				err = fmt.Errorf("%s names a file the import already wrote, as names that differ only in letter case do on this computer. Ask the skill's author to rename it", rel)
			} else {
				err = fmt.Errorf("%s names a file already written from this drop, as names that differ only in letter case do on this computer. Rename one of them and drop it again", filepath.Base(target))
			}
		}
	}
	if err != nil && skill {
		os.RemoveAll(dest)
	}
	return err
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
			// The id saves git from asking the server again what the name points to.
			ref, folder = id, strings.TrimPrefix(tree[len(name):], "/")
		}
	}
	// Fetching the first part as it stands could find a branch where the page showed a tag.
	if best == "" && refType != "" {
		kind := map[string]string{"heads": "branch", "tags": "tag"}[refType]
		return "", "", "", fmt.Errorf("%s has no %s that this link names. It may have been deleted or renamed. Copy the link again from the repository's page", repoURL, kind)
	}
	return ref, folder, format, nil
}
