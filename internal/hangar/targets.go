package hangar

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// target is one agent tool's config folder on this machine.
type target struct {
	ID       string
	Name     string
	Dir      string
	Standard bool
	Layout   tools.Layout
}

func (t target) ref(machine string) manifest.Target {
	return manifest.Target{ID: t.ID, Machine: machine, Tool: t.Layout.Tool}
}

// targets lists the standard installs that exist here, then the extra ones the owner added.
func (d *Hangar) targets(l local) []target {
	var out []target
	for _, layout := range tools.All() {
		dir := filepath.Join(d.env.Home, layout.HomeDir)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			out = append(out, target{
				ID: d.id.ID + "/" + string(layout.Tool), Name: layout.Label, Dir: dir, Standard: true, Layout: layout,
			})
		}
	}
	for _, extra := range l.Targets {
		layout, known := tools.For(tools.Tool(extra.Tool))
		if !known {
			continue
		}
		out = append(out, target{
			ID: d.id.ID + "/" + extra.Tool + "." + extra.Slug, Name: extra.Name, Dir: extra.Dir, Layout: layout,
		})
	}
	return out
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(text string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(text), "-"), "-")
}

// AddTarget registers a second install of a tool by its config folder.
func (d *Hangar) AddTarget(tool, dir, name string) (string, error) {
	layout, known := tools.For(tools.Tool(tool))
	if !known {
		return "", fmt.Errorf("%q isn't a tool Agent Hangar knows. Use claude, codex or antigravity", tool)
	}
	if strings.HasPrefix(dir, "~") {
		dir = filepath.Join(d.env.Home, strings.TrimPrefix(dir, "~"))
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s isn't a folder. Start the tool with that config folder once, then add it", dir)
	}
	if name == "" {
		name = layout.Label + " " + filepath.Base(dir)
	}
	release, err := d.lock()
	if err != nil {
		return "", err
	}
	defer release()
	l, err := d.loadLocal()
	if err != nil {
		return "", err
	}
	entry := extraTarget{Tool: tool, Slug: slug(name), Name: name, Dir: dir}
	if entry.Slug == "" {
		return "", fmt.Errorf("the name %q has no letters or digits to make an id from", name)
	}
	for _, existing := range d.targets(l) {
		if samePath(existing.Dir, dir) {
			return "", fmt.Errorf("%s is already the target %q", d.placer.Show(dir), existing.Name)
		}
		if existing.ID == d.id.ID+"/"+tool+"."+entry.Slug {
			return "", fmt.Errorf("a target named %q already exists. Pick another name", name)
		}
	}
	l.Targets = append(l.Targets, entry)
	return d.id.ID + "/" + tool + "." + entry.Slug, d.saveLocal(l)
}

// samePath compares the folders themselves, so another spelling of one on a file system
// that ignores case, such as macOS's, still matches.
func samePath(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return os.SameFile(infoA, infoB)
}

// accepted is what the newest accepted commit holds, which is all that gets linked into
// the tools. An unaccepted new skill sits in the clone and is linked nowhere.
type accepted struct {
	Manifest     manifest.Manifest
	Instructions map[string]bool
	Skills       map[string]bool
	Agents       map[string]bool // file names, with .md
	Settings     map[string]bool
}

// readManifest returns review-mode defaults when the manifest is missing or invalid.
// Callers that change the library also need the parse error.
func (d *Hangar) readManifest(commit string) (manifest.Manifest, error) {
	data, err := d.repo.Raw(gitx.Cmd{}, "cat-file", "blob", commit+":"+manifest.File)
	if err != nil {
		// Only a tree without a manifest can use the defaults after a failed read.
		if entry, treeErr := d.repo.Run("ls-tree", commit, "--", manifest.File); treeErr == nil && entry == "" {
			return manifest.New(), nil
		}
		return manifest.New(), err
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return manifest.New(), err
	}
	return m, nil
}

func (d *Hangar) accepted(commit string) (accepted, error) {
	m, err := d.readManifest(commit)
	out := accepted{
		Manifest:     m,
		Instructions: map[string]bool{}, Skills: map[string]bool{}, Agents: map[string]bool{}, Settings: map[string]bool{},
	}
	if err != nil {
		return out, err
	}
	paths, err := d.treeFiles(commit)
	if err != nil {
		return out, err
	}
	for _, path := range paths {
		parts := strings.Split(path, "/")
		switch {
		case parts[0] == "instructions" && len(parts) >= 2:
			out.Instructions[strings.Join(parts[1:], "/")] = true
		case parts[0] == "skills" && len(parts) == 3 && parts[2] == "SKILL.md":
			out.Skills[parts[1]] = true
		case parts[0] == "agents" && len(parts) == 2 && strings.HasSuffix(parts[1], ".md"):
			out.Agents[parts[1]] = true
		case parts[0] == "settings" && len(parts) >= 2:
			out.Settings[strings.Join(parts[1:], "/")] = true
		}
	}
	return out, nil
}

// placement is what one target ends up reading.
type placement struct {
	Target       target
	Instructions string
	Skills       []string
	Agents       []string
	BlockedDirs  []string
	BlockedItems []string
	// Own lists the items this target reads a copy of its own of, not the library's. Kept lists
	// those this machine keeps.
	Own       []string
	Kept      []string
	Offerable []string
}

// found is a real file or folder in a tool's config folder that did not come from the library.
type found struct {
	Item      string
	Source    string // the real path on this machine
	InLibrary bool
	Targets   []string
	Next      []string // targets that hold other versions, which wait until this one is decided
}

type applyResult struct {
	Placements []placement
	Found      []found
	Problems   []string
	// OwnerOnly holds the Problems an agent can't fix, which agent sessions aren't told.
	OwnerOnly []string
	LeftAlone []string
}

func (d *Hangar) libraryPath(item string) string {
	return filepath.Join(d.repo.Dir, filepath.FromSlash(item))
}

// apply links the accepted library into every target on this machine and reports what it
// found there that isn't the library's. It never replaces a real file with its own content:
// that file becomes a change the owner decides on.
func (d *Hangar) apply(lib accepted, l local) applyResult {
	var result applyResult
	problem := func(format string, args ...any) {
		message := fmt.Sprintf(format, args...)
		if slices.Contains(result.Problems, message) {
			return
		}
		result.Problems = append(result.Problems, message)
	}
	// A keep covers the targets it was made on, and any other target that reads the same
	// file or folder there.
	kept := func(item string, t target, path string) bool {
		if !slices.Contains(l.KeepLocal, item) {
			return false
		}
		on, some := l.KeptOn[item]
		if !some || slices.Contains(on, t.ID) {
			return true
		}
		for id, dest := range d.destinations(item, l) {
			if slices.Contains(on, id) && samePath(dest, path) {
				return true
			}
		}
		return false
	}
	// A link the owner made to somewhere else, such as a dotfiles folder, is theirs. It is
	// listed, so a fresh library doesn't look like it took nothing. It isn't a problem: an
	// owner may keep links on purpose, and agent sessions shouldn't hear about it each time.
	leftAlone := func(path string) {
		note := fmt.Sprintf("%s links to %s", d.placer.Show(path), place.LinkTarget(path))
		if !slices.Contains(result.LeftAlone, note) {
			result.LeftAlone = append(result.LeftAlone, note)
		}
	}
	ownBy, keptBy := map[string][]string{}, map[string][]string{}
	offerableBy := map[string][]string{}
	library := d.placer.Library
	if resolved, err := filepath.EvalSymlinks(library); err == nil {
		library = resolved
	}
	// fromLibrary names the accepted library item of one kind ("instructions", "skills" or
	// "agents") that file leads to through any links. For a skill, file is its SKILL.md.
	fromLibrary := func(root, file string) (string, bool) {
		resolved, err := filepath.EvalSymlinks(file)
		if err != nil || !within(resolved, library) {
			return "", false
		}
		rel, _ := filepath.Rel(library, resolved)
		name, found := strings.CutPrefix(filepath.ToSlash(rel), root+"/")
		if !found {
			return "", false
		}
		switch root {
		case "skills":
			name = strings.TrimSuffix(name, "/SKILL.md")
			return name, lib.Skills[name]
		case "agents":
			return name, lib.Agents[name]
		}
		return name, lib.Instructions[name]
	}
	// Each library item counts once for a target, however many entries lead to it.
	counted := map[string]bool{}
	count := func(t target, placed *[]string, item, name string) {
		if key := t.ID + " " + item; !counted[key] {
			counted[key] = true
			*placed = append(*placed, name)
		}
	}
	own := func(item string, t target, path string) {
		file := path
		if strings.HasPrefix(item, "skills/") {
			file = filepath.Join(path, "SKILL.md")
		}
		root, _, _ := strings.Cut(item, "/")
		_, libraryFile := fromLibrary(root, file)
		if libraryFile || d.placer.Owns(path) || !readable(file) || slices.Contains(ownBy[t.ID], item) {
			return
		}
		ownBy[t.ID] = append(ownBy[t.ID], item)
		if kept(item, t, path) {
			keptBy[t.ID] = append(keptBy[t.ID], item)
		}
	}
	foundAt := map[string]int{}
	addFound := func(item, source string, inLibrary bool, t target) {
		own(item, t, source)
		if kept(item, t, source) {
			if slices.Contains(keptBy[t.ID], item) && !place.IsLink(source) {
				offerableBy[t.ID] = append(offerableBy[t.ID], item)
			}
			return
		}
		if place.IsLink(source) {
			if !d.placer.Owns(source) {
				leftAlone(source)
			}
			return
		}
		if at, seen := foundAt[item]; seen {
			if place.SameContent(source, result.Found[at].Source) {
				result.Found[at].Targets = append(result.Found[at].Targets, t.ID)
			} else {
				result.Found[at].Next = append(result.Found[at].Next, t.ID)
			}
			return
		}
		foundAt[item] = len(result.Found)
		result.Found = append(result.Found, found{Item: item, Source: source, InLibrary: inLibrary, Targets: []string{t.ID}})
	}
	waiting, err := d.unread(l)
	if err != nil {
		problem("Agent Hangar couldn't list this machine's waiting changes, so it changed nothing on this machine: %v.", err)
		return result
	}
	// On a disk that ignores case, skills/Twin is the folder of a waiting skills/twin.
	unread := func(item string) bool {
		for _, other := range waiting[strings.ToLower(item)] {
			if other == item {
				return true
			}
			a, errA := os.Stat(d.libraryPath(item))
			b, errB := os.Stat(d.libraryPath(other))
			if errA == nil && errB == nil && os.SameFile(a, b) {
				return true
			}
		}
		return false
	}
	// Two targets can read the same physical folder. Then they can't be given different things.
	claimed := map[string]string{}
	var queuedKeeps map[string]bool
	link := func(t target, dest, item string) bool {
		source := d.libraryPath(item)
		key := dest
		if resolved, err := filepath.EvalSymlinks(filepath.Dir(dest)); err == nil {
			key = filepath.Join(resolved, filepath.Base(dest))
		}
		if other, taken := claimed[key]; taken && other != item {
			problem("%s is read by two targets that are set to get %s and %s. Give them the same one, or point one tool at its own folder.",
				d.placer.Show(dest), other, item)
			own(item, t, dest)
			return false
		}
		claimed[key] = item
		state := d.placer.Inspect(dest, source)
		// A kept item stays this machine's own, even once the library's copy matches it.
		if kept(item, t, dest) {
			switch state {
			case place.Same, place.SameText, place.Foreign, place.Inside:
				own(item, t, dest)
				return false
			}
		}
		// The clone holds this machine's own version, which no tool here read before, so
		// no tool reads it until a person accepts it. A real file of the owner's is handled
		// below as before.
		if unread(item) && state != place.Differs && state != place.Foreign {
			switch state {
			case place.Linked, place.Owned:
				if err := os.Remove(dest); err != nil {
					problem("couldn't remove the link at %s to an unaccepted %s: %v.", d.placer.Show(dest), item, err)
				}
			case place.Same, place.SameText:
				own(item, t, dest)
			}
			return false
		}
		switch state {
		case place.Linked, place.Inside:
			return true
		case place.Foreign:
			own(item, t, dest)
			message := fmt.Sprintf("%s links to %s, so Agent Hangar didn't put the library's %s there. Remove that link to let Agent Hangar put it there.",
				d.placer.Show(dest), place.LinkTarget(dest), item)
			problem("%s", message)
			result.OwnerOnly = append(result.OwnerOnly, message)
			return false
		case place.Same, place.SameText:
			// A Keep can arrive in the same fetch as a matching library copy.
			// Let runRequests check the version before we link over it.
			if l.Seen[item].Origin != "found" {
				break
			}
			if queuedKeeps == nil {
				queuedKeeps = map[string]bool{}
				for _, req := range d.readRequests(d.id.ID) {
					queuedKeeps[req.Item] = req.Action == "keep-local"
				}
			}
			if !queuedKeeps[item] {
				break
			}
			fallthrough
		case place.Differs:
			addFound(item, dest, true, t)
			return false
		}
		if err := d.placer.Link(dest, source); err != nil {
			problem("couldn't link %s: %v.", d.placer.Show(dest), err)
			return false
		}
		return true
	}

	for _, t := range d.targets(l) {
		ref := t.ref(d.id.ID)
		p := placement{Target: t}
		// Instructions.
		dest := t.Layout.InstructionsPath(t.Dir)
		if place.IsLink(dest) && !d.placer.Owns(dest) {
			p.BlockedDirs = append(p.BlockedDirs, "instructions")
		}
		file, err := lib.Manifest.InstructionsFor(ref)
		switch {
		case err != nil:
			problem("Agent Hangar can't tell which library instructions %s gets: %v.", t.Name, err)
		case file != "" && !lib.Instructions[file]:
			problem("%s is set to read instructions/%s, which isn't in the library.", t.Name, file)
			file = ""
		}
		if blocksFile(dest) {
			p.BlockedDirs = append(p.BlockedDirs, "instructions")
			problem("%s needs to be a file. Move it aside, then run hangar sync.", d.placer.Show(dest))
		} else if file != "" {
			if link(t, dest, "instructions/"+file) {
				p.Instructions = file
			} else if name, found := fromLibrary("instructions", dest); found && readable(dest) {
				p.Instructions = name // reached through another link
			}
		} else if d.placer.Owns(dest) {
			os.Remove(dest)
		} else if ownFile(dest, dest) {
			if name, found := fromLibrary("instructions", dest); found {
				p.Instructions = name // a link of the owner's into the library
			}
			// A link is named by the file it points at, so a kept file moved behind one keeps its name.
			named := dest
			if resolved, err := filepath.EvalSymlinks(dest); err == nil {
				named = resolved
			}
			item := d.proposeInstructions(lib, l, t, named, result.Found)
			// A blank file still blocks delivery, but has nothing to offer.
			if err != nil || blank(dest) {
				own(item, t, dest)
			} else {
				addFound(item, dest, false, t)
			}
		}

		blockedItems := map[string]bool{}
		// Settings apply to the tool's own file. Hangar never writes through a link.
		switch t.Layout.Tool {
		case tools.Claude:
			if place.IsLink(filepath.Join(t.Dir, "settings.json")) {
				blockedItems["settings/claude.json"] = true
			}
		case tools.Codex:
			if place.IsLink(filepath.Join(t.Dir, "config.toml")) {
				blockedItems["settings/codex.toml"] = true
			}
		}

		// Skills and subagents.
		for _, group := range []struct {
			dir      string
			names    map[string]bool
			limits   map[string]manifest.Limit
			root     string
			isFolder bool
			placed   *[]string
		}{
			{t.Layout.SkillsPath(t.Dir), lib.Skills, lib.Manifest.Skills, "skills", true, &p.Skills},
			{t.Layout.AgentsPath(t.Dir), lib.Agents, lib.Manifest.Agents, "agents", false, &p.Agents},
		} {
			if group.dir == "" {
				continue
			}
			blocked := d.placer.ForeignParent(t.Dir, filepath.Join(group.dir, "x"))
			// An owner's link reserves its name even when it dangles. If it leads
			// to a library item under another name, that item stays linked too.
			readsLibrary := func(path string) bool {
				if blocked == "" && place.IsLink(path) && !d.placer.Owns(path) {
					blockedItems[group.root+"/"+filepath.Base(path)] = true
				}
				file := path
				if group.isFolder {
					file = filepath.Join(path, "SKILL.md")
				}
				name, found := fromLibrary(group.root, file)
				if found && readable(file) {
					item := group.root + "/" + name
					_, limitName := kindOf(item)
					count(t, group.placed, item, limitName)
					if blocked == "" && !d.viaManagedLink(path, filepath.Join(group.dir, name)) {
						blockedItems[item] = true
					}
				}
				return found
			}
			if blocked != "" {
				p.BlockedDirs = append(p.BlockedDirs, group.root)
				problem("%s links to %s, so Agent Hangar won't write into it.", d.placer.Show(blocked), place.LinkTarget(blocked))
				// The tool still reads what is in there.
				entries, _ := os.ReadDir(group.dir)
				for _, entry := range entries {
					name, path := entry.Name(), filepath.Join(group.dir, entry.Name())
					switch {
					case place.Ignored(name) || !group.isFolder && !strings.HasSuffix(name, ".md"):
					case readsLibrary(path):
					default:
						own(group.root+"/"+name, t, path)
					}
				}
				continue
			}
			if blocked := blockedFolder(t.Dir, group.dir); blocked != "" {
				p.BlockedDirs = append(p.BlockedDirs, group.root)
				problem("Agent Hangar can't use %s as a folder. Check the path and run hangar sync.", d.placer.Show(blocked))
				continue
			}
			wanted := map[string]bool{}
			for _, name := range sortedKeys(group.names) {
				item := group.root + "/" + name
				_, limitName := kindOf(item)
				if !manifest.Matches(group.limits[limitName].Only, ref) {
					continue
				}
				wanted[name] = true
				dest := filepath.Join(group.dir, name)
				if !group.isFolder && blocksFile(dest) {
					blockedItems[item] = true
					problem("%s needs to be a file. Move it aside, then run hangar sync.", d.placer.Show(dest))
				} else if link(t, dest, item) {
					count(t, group.placed, item, limitName)
				} else {
					readsLibrary(dest)
				}
			}
			d.placer.Prune(group.dir, wanted)
			entries, _ := os.ReadDir(group.dir)
			for _, entry := range entries {
				name, path := entry.Name(), filepath.Join(group.dir, entry.Name())
				if wanted[name] || place.Ignored(name) || place.SameAsKept(group.dir, name, wanted) {
					continue
				}
				item := group.root + "/" + name
				switch {
				case !group.isFolder && !strings.HasSuffix(name, ".md"):
				case readsLibrary(path):
				default:
					own(item, t, path)
				}
				if !group.isFolder && blocksFile(path) {
					blockedItems[item] = true
					continue
				}
				if group.isFolder {
					if !ownFile(path, filepath.Join(path, "SKILL.md")) {
						continue
					}
				} else if !strings.HasSuffix(name, ".md") || !ownFile(path, path) {
					continue
				}
				inLibrary := group.names[name]
				if inLibrary && place.SameContent(path, d.libraryPath(item)) {
					continue // a copy of something the library sends elsewhere
				}
				addFound(item, path, inLibrary, t)
			}
		}
		p.BlockedItems = sortedKeys(blockedItems)
		p.Own, p.Kept, p.Offerable = ownBy[t.ID], keptBy[t.ID], offerableBy[t.ID]
		result.Placements = append(result.Placements, p)
	}
	sort.Slice(result.Found, func(a, b int) bool { return result.Found[a].Item < result.Found[b].Item })
	return result
}

// An alias that depends on Hangar's own link stops working when it is pruned.
func (d *Hangar) viaManagedLink(path, managed string) bool {
	if !d.placer.Owns(managed) {
		return false
	}
	seen := map[string]bool{}
	for path != "" && !seen[path] {
		if path == managed {
			return true
		}
		seen[path] = true
		path = place.LinkTarget(path)
	}
	return false
}

// Git could mistake a folder of ignored files for a deletion. Inspect handles links.
func blocksFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && !info.Mode().IsRegular() && !place.IsLink(path)
}

// Windows can report config/skills as missing when config is a file.
func blockedFolder(root, dir string) string {
	rel, _ := filepath.Rel(root, dir)
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Stat(root)
		if os.IsNotExist(err) {
			break
		}
		if err != nil || !info.IsDir() {
			return root
		}
	}
	return ""
}

// unread lists the items this machine changed in its clone that no tool here read before,
// such as an import or an upload: the library didn't have the item when the change was
// first seen, before any sync moved main. The library can get an item by that name from
// elsewhere meanwhile, but the clone still holds this machine's version, which nobody
// accepted. An import counts by its source record too, in case that first sight is lost.
// It maps each item in lower case to the spellings that wait.
func (d *Hangar) unread(l local) (map[string][]string, error) {
	out := map[string][]string{}
	edits, err := d.localEdits()
	if err != nil {
		return nil, err
	}
	head := d.head()
	checked := map[string]bool{}
	for _, entry := range edits {
		item := itemOf(entry.Path)
		if item == "" || checked[item] || hasIgnoredPart(entry.Path) {
			continue
		}
		checked[item] = true
		imported := false
		if record, err := place.ReadRegularFile(filepath.Join(d.libraryPath(item), sourceFile)); err == nil && strings.HasPrefix(item, "skills/") {
			accepted, _ := d.show(head, item+"/"+sourceFile)
			imported = !bytes.Equal(record, accepted)
		}
		if seen, known := l.Seen[item]; known && seen.Base == "" && seen.Origin != "found" || imported {
			out[strings.ToLower(item)] = append(out[strings.ToLower(item)], item)
		}
	}
	return out, nil
}

func sortedKeys[V any](set map[string]V) []string {
	return slices.Sorted(maps.Keys(set))
}

func realFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// ownFile reports whether file, inside item or item itself, is a regular file. When item is
// a link, such as into a dotfiles folder, links are followed.
func ownFile(item, file string) bool {
	if !place.IsLink(item) {
		return realFile(file)
	}
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

// readable reports whether path is a regular file, following links, that opens for reading.
func readable(path string) bool {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	return file.Close() == nil
}

func blank(path string) bool {
	data, err := os.ReadFile(path)
	return err != nil || len(bytes.TrimSpace(data)) == 0
}

// proposeInstructions names the library file an instructions file found on this machine
// would become. The first one found for an empty library becomes the default. A target that
// kept its file under that name keeps it, and a different file on another target doesn't get it.
func (d *Hangar) proposeInstructions(lib accepted, l local, t target, source string, already []found) string {
	if lib.Manifest.Instructions.Default == "" {
		taken := false
		for _, other := range already {
			if other.Item == "instructions/default.md" && !place.SameContent(source, other.Source) {
				taken = true
			}
		}
		keptOn := l.KeptOn["instructions/default.md"]
		for id, dest := range d.destinations("instructions/default.md", l) {
			if !slices.Contains(keptOn, id) || slices.Contains(keptOn, t.ID) {
				continue
			}
			if resolved, err := filepath.EvalSymlinks(dest); err == nil {
				dest = resolved
			}
			if !place.SameContent(dest, source) {
				taken = true
			}
		}
		if !taken && !lib.Instructions["default.md"] {
			return "instructions/default.md"
		}
	}
	name := slug(d.id.Name) + "-" + string(t.Layout.Tool)
	if !t.Standard {
		name = slug(d.id.Name) + "-" + slug(t.Name)
	}
	return "instructions/" + name + ".md"
}
