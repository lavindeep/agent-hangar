package hangar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/checks"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// states reads this machine's report from disk, the others and any queued decisions
// from the refs the last fetch brought in.
func (d *Hangar) states() ([]machineState, map[string][]request, error) {
	var out []machineState
	var warnings bytes.Buffer
	refs, err := d.repo.RunWith(gitx.Cmd{Stderr: &warnings}, "for-each-ref", "--format=%(refname)", stateRef(""), requestsRef(""))
	// Git skips broken refs with a warning and still exits successfully.
	for line := range strings.SplitSeq(warnings.String(), "\n") {
		if err == nil && strings.Contains(line, "ignoring broken ref refs/hangar/") {
			err = fmt.Errorf("git for-each-ref: %s. Run hangar sync to refresh it", line)
		}
	}
	var published bool
	var names []string
	for _, ref := range strings.Fields(refs) {
		switch {
		case strings.HasPrefix(ref, requestsRef("")):
			names = append(names, ref+":requests.json")
		case ref == stateRef(d.id.ID):
			published = true
		default:
			names = append(names, ref+":state.json")
		}
	}
	var self machineState
	problem := readJSON(d.statePath(), &self)
	switch {
	case problem == nil && (self.ID == "" || self.ID != d.id.ID):
		problem = errors.New("missing or incorrect machine ID")
	case problem == nil && !validPending(self.Pending):
		problem = errors.New("missing or invalid list of pending changes")
	case problem == nil:
		out = append(out, self)
	case errors.Is(problem, fs.ErrNotExist) && !published:
		// Even an offline sync writes local.json before the report.
		if _, statErr := os.Stat(filepath.Join(d.env.Dir, "local.json")); errors.Is(statErr, fs.ErrNotExist) {
			problem = nil
		}
	}
	if problem != nil {
		problem = fmt.Errorf("couldn't read the machine report in %s: %w. Run hangar sync to refresh it", d.statePath(), problem)
	}
	queue := map[string][]request{}
	// A missing object is a successful cat-file response. Don't silently
	// replace the numbered changes with a partial list when this happens.
	reports, blobErr := d.repo.Blobs(names)
	for _, name := range names {
		data := reports[name]
		if ref, ok := strings.CutSuffix(name, ":requests.json"); ok {
			var list []request
			if json.Unmarshal(data, &list) == nil && list != nil && !slices.ContainsFunc(list, invalidRequest) {
				queue[strings.TrimPrefix(ref, requestsRef(""))] = list
			} else if problem == nil {
				problem = fmt.Errorf("couldn't read the pending decisions in %s. Run hangar sync to refresh them", ref)
			}
			continue
		}
		var state machineState
		if json.Unmarshal(data, &state) == nil && state.ID != "" && validPending(state.Pending) && name == stateRef(state.ID)+":state.json" {
			out = append(out, state)
		} else if problem == nil {
			problem = fmt.Errorf("couldn't read the machine report in %s. Run hangar sync to refresh it", name)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if !out[a].CreatedAt.Equal(out[b].CreatedAt) {
			return out[a].CreatedAt.Before(out[b].CreatedAt)
		}
		return out[a].ID < out[b].ID
	})
	return out, queue, errors.Join(err, blobErr, problem)
}

func validPending(items []pendingItem) bool {
	if items == nil {
		return false
	}
	for _, item := range items {
		// A held file can have no snapshot version.
		if item.Item == "" || itemOf(item.Item) != item.Item || item.Origin == "" || !item.Held && item.Version == "" {
			return false
		}
	}
	return true
}

func invalidRequest(r request) bool {
	switch r.Action {
	case "offer":
		return r.Item == ""
	case "discard", "keep-local":
		return r.Item == "" || r.Version == ""
	default:
		return true
	}
}

// An offer compares a skill's whole tree, but a single blob for instructions or agents.
func (d *Hangar) itemVersions(commit string) (map[string]string, error) {
	versions := map[string]string{}
	listing, err := d.repo.Raw(gitx.Cmd{}, "ls-tree", "-r", "-t", "-z", commit)
	for record := range bytes.SplitSeq(listing, []byte{0}) {
		meta, path, ok := strings.Cut(string(record), "\t")
		if !ok || itemOf(path) != path {
			continue
		}
		if fields := strings.Fields(meta); len(fields) == 3 {
			versions[path] = fields[2]
		}
	}
	return versions, err
}

func (d *Hangar) readHead() (string, error) {
	return d.repo.RunWith(gitx.Cmd{Env: []string{"GIT_DIR=.git"}}, "rev-parse", "--verify", "HEAD^{commit}")
}

// ReadHistory only needs the library, even if a machine's report is unreadable.
func (d *Hangar) ReadHistory() ([]api.HistoryEntry, error) {
	head, err := d.readHead()
	if err != nil {
		return nil, err
	}
	return d.history(head)
}

// Overview is everything the dashboard shows, read from what the last sync left here.
func (d *Hangar) Overview() api.Overview {
	out, _ := d.ReadOverview()
	return out
}

// ReadOverview lets the CLI distinguish an empty list from a Git read failure.
// The dashboard can still show the saved machine reports while Git is down.
func (d *Hangar) ReadOverview() (api.Overview, error) {
	head, headErr := d.readHead()
	lib, acceptedErr := d.accepted(head)
	l, localErr := d.checkedLocal()
	states, queue, reportErr := d.states()
	out := api.Overview{
		Self: d.id.ID, Repo: cleanURL(d.id.Repo), Mode: lib.Manifest.Mode, Head: short(head),
		CheckedAt: l.CheckedAt, Machines: []api.Machine{}, Changes: []api.Change{},
	}
	for index, state := range states {
		// A report written by another version may leave lists out. The dashboard expects lists.
		targets := []api.Target{}
		for _, t := range state.Targets {
			// Own stays missing in an older report, which names a tool's own files only by its waiting changes.
			t.Skills, t.Agents, t.Kept = orEmpty(t.Skills), orEmpty(t.Agents), orEmpty(t.Kept)
			targets = append(targets, t)
		}
		if localErr != nil && state.ID == d.id.ID {
			state.Problems = append(state.Problems, localErr.Error())
		}
		state.Targets, state.Problems = targets, orEmpty(state.Problems)
		states[index] = state
		out.Machines = append(out.Machines, api.Machine{
			ID: state.ID, Name: state.Name, OS: state.OS, Self: state.ID == d.id.ID, SeenAt: state.SeenAt,
			Head: short(state.Head), Behind: state.Head != head, Version: state.Hangar, Tag: index % 6,
			Targets: state.Targets, Problems: state.Problems, Kept: orEmpty(state.Kept), Offered: offered(state, queue[state.ID]),
			LeftAlone: orEmpty(state.LeftAlone),
		})
	}
	origin, originErr := d.repo.Run("rev-parse", "--verify", originRef+"^{commit}")
	if originErr != nil {
		originErr = fmt.Errorf("couldn't read %s: %w. Run hangar sync to refresh it", originRef, originErr)
	}
	var versions map[string]string
	for _, state := range states {
		if len(state.Pending) == 0 {
			continue
		}
		if versions == nil && originErr == nil {
			versions, originErr = d.itemVersions(origin)
		}
		requests := map[string]string{}
		for _, req := range queue[state.ID] {
			requests[req.Item+"@"+req.Version] = req.Action
		}
		_, took, err := d.readTaken(state.ID, state.Head, origin)
		if err != nil {
			reportErr = errors.Join(reportErr, err)
		}
		for _, p := range state.Pending {
			// A report can be a minute old, or older when its machine is off. A change the
			// library holds, or took since that report, no longer waits.
			current := versions[p.Item]
			if !p.Held && originErr == nil && (current == p.Version || (current == "" && p.Version == "deleted") || took[p.Item+"@"+p.Version]) {
				continue
			}
			if originErr == nil {
				p.InLibrary = current != ""
			}
			kind, name := kindOf(p.Item)
			change := api.Change{
				ID: ChangeID(state.ID, p.Item), Machine: state.ID, Item: p.Item, Kind: kind, Name: name,
				Origin: p.Origin, InLibrary: p.InLibrary, Files: p.Files, Since: p.Since, Held: p.Held,
				Checks: append([]api.Check{}, p.Checks...), LiveOn: orEmpty(p.LiveOn), Next: orEmpty(p.Next), Version: offerVersion(p.Version, current),
			}
			if change.Files == nil {
				change.Files = []api.FileChange{}
			}
			// The accepted version moved on after this machine made its edit.
			if p.Origin == "edit" && originErr == nil && current != p.Base {
				change.Stale = true
				detail := "The library has a newer version than the one this edit was made to. Accepting replaces it."
				switch {
				case p.Version == "deleted":
					detail = "The library has a newer version than the one this machine deleted. Accepting deletes it."
				case p.Base == "":
					detail = fmt.Sprintf("The library has another version, which %s didn't have when this one was made. No tool on %s reads this one until you accept it. Accepting replaces the library's version with this one.", state.Name, state.Name)
				}
				change.Checks = append(change.Checks, api.Check{Name: "stale", OK: false, Detail: detail})
			}
			if action, sent := requests[p.Item+"@"+p.Version]; sent {
				change.Request = &action
			}
			change.Reaches = reaches(states, state.ID, p, kind, name, lib.Manifest)
			out.Changes = append(out.Changes, change)
		}
	}
	var libraryErr, historyErr error
	out.Library, libraryErr = d.library(head, lib, states)
	out.History, historyErr = d.history(head)
	if headErr != nil {
		return out, headErr
	}
	return out, errors.Join(reportErr, originErr, acceptedErr, libraryErr, historyErr)
}

// reaches lists the other machines that get a change once it is accepted. An item already
// in the library goes where the library sends it, whether or not a machine has synced since.
func reaches(states []machineState, from string, p pendingItem, kind, name string, m manifest.Manifest) []string {
	out := []string{}
	for _, state := range states {
		if state.ID == from {
			continue
		}
		gets := false
		for _, t := range state.Targets {
			ref := manifest.Target{ID: t.ID, Machine: state.ID, Tool: tools.Tool(t.Tool)}
			switch {
			case kind == "manifest":
				gets = true
			case kind == "settings":
				// applySettings reads only these two names, each in its own tool.
				gets = gets || (name == "claude.json" && t.Tool == string(tools.Claude)) || (name == "codex.toml" && t.Tool == string(tools.Codex))
			case !p.InLibrary && kind == "instructions":
				// With no default yet, a found default.md becomes everyone's. Any other stays
				// with the targets it was found on until the owner assigns it.
				gets = gets || (p.Origin == "found" && m.Instructions.Default == "" && name == "default.md")
			case !p.InLibrary:
				// New to the library, so it goes wherever its kind can go.
				gets = gets || kind != "agent" || t.Tool == string(tools.Claude)
			case kind == "instructions":
				file, _ := m.InstructionsFor(ref)
				gets = gets || file == name
			case kind == "skill":
				gets = gets || manifest.Matches(m.Skills[name].Only, ref)
			case kind == "agent":
				gets = gets || (t.Tool == string(tools.Claude) && manifest.Matches(m.Agents[name].Only, ref))
			}
		}
		if gets {
			out = append(out, state.ID)
		}
	}
	return out
}

// cleanURL removes what could be a secret from an address. An ssh address keeps its user name,
// which it needs to connect, and loses a password. Any other address loses its whole user part,
// since a token sits in the user name of an https one.
func cleanURL(raw string) string {
	if !strings.Contains(raw, "://") {
		return raw
	}
	raw, _, _ = strings.Cut(raw, "?")
	raw, _, _ = strings.Cut(raw, "#")
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if parsed.User == nil {
		return raw
	}
	switch parsed.Scheme {
	case "ssh", "git+ssh", "ssh+git":
		if _, set := parsed.User.Password(); !set {
			return raw
		}
		parsed.User = url.User(parsed.User.Username())
	default:
		parsed.User = nil
	}
	return parsed.String()
}

func (d *Hangar) library(head string, lib accepted, states []machineState) (api.Library, error) {
	m := lib.Manifest
	out := api.Library{
		Instructions: []api.InstructionFile{}, Skills: []api.Skill{}, Agents: []api.AgentFile{}, Settings: []api.SettingsFile{},
		Assignment: api.Assignment{
			Default: m.Instructions.Default,
			Tool:    orEmptyMap(m.Instructions.Tool), Machine: orEmptyMap(m.Instructions.Machine), Target: orEmptyMap(m.Instructions.Target),
		},
	}
	holders := func(has func(api.Target) bool) []string {
		ids := []string{}
		for _, state := range states {
			for _, t := range state.Targets {
				if has(t) {
					ids = append(ids, t.ID)
				}
			}
		}
		return ids
	}
	sizes := map[string]int{}
	listing, err := d.repo.Raw(gitx.Cmd{}, "ls-tree", "-r", "-l", "-z", head, "--", "instructions")
	for _, record := range bytes.Split(bytes.TrimRight(listing, "\x00"), []byte{0}) {
		meta, path, found := strings.Cut(string(record), "\t")
		if fields := strings.Fields(meta); found && len(fields) == 4 {
			var size int
			fmt.Sscan(fields[3], &size)
			sizes[strings.TrimPrefix(path, "instructions/")] = size
		}
	}
	for _, file := range sortedKeys(lib.Instructions) {
		out.Instructions = append(out.Instructions, api.InstructionFile{
			File: file, Bytes: sizes[file],
			UsedBy: holders(func(t api.Target) bool { return t.Instructions != nil && *t.Instructions == file }),
		})
	}
	skills := sortedKeys(lib.Skills)
	var names []string
	for _, name := range skills {
		dir := head + ":skills/" + name + "/"
		names = append(names, dir+"SKILL.md", dir+sourceFile)
	}
	files, blobErr := d.repo.Blobs(names)
	for _, name := range skills {
		dir := head + ":skills/" + name + "/"
		skill := api.Skill{
			Name: name, Only: onlyOrNil(m.Skills[name].Only),
			Recipients: holders(func(t api.Target) bool { return slices.Contains(t.Skills, name) }),
		}
		if data, found := files[dir+"SKILL.md"]; found {
			skill.Description = checks.Frontmatter(data)["description"]
		} else if blobErr == nil {
			blobErr = fmt.Errorf("couldn't read skills/%s/SKILL.md from the library", name)
		}
		if data, found := files[dir+sourceFile]; found {
			var source api.Source
			if json.Unmarshal(data, &source) == nil && source.URL != "" {
				skill.Source = &source
			}
		}
		out.Skills = append(out.Skills, skill)
	}
	for _, file := range sortedKeys(lib.Agents) {
		name := strings.TrimSuffix(file, ".md")
		out.Agents = append(out.Agents, api.AgentFile{
			Name: name, Only: onlyOrNil(m.Agents[name].Only),
			Recipients: holders(func(t api.Target) bool { return slices.Contains(t.Agents, name) }),
		})
	}
	for _, file := range sortedKeys(lib.Settings) {
		tool := ""
		switch file {
		case "claude.json":
			tool = string(tools.Claude)
		case "codex.toml":
			tool = string(tools.Codex)
		}
		if tool != "" {
			out.Settings = append(out.Settings, api.SettingsFile{File: file, Tool: tool})
		}
	}
	return out, errors.Join(err, blobErr)
}

func orEmptyMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// offered lists the files a machine keeps that an offer was sent for, which it has not run yet.
func offered(state machineState, requests []request) []string {
	out := []string{}
	if len(state.Kept) == 0 {
		return out
	}
	for _, req := range requests {
		if req.Action == "offer" && slices.Contains(state.Kept, req.Item) {
			out = append(out, req.Item)
		}
	}
	return out
}

func onlyOrNil(only []string) []string {
	if len(only) == 0 {
		return nil
	}
	return only
}

// history lists the newest accepted commits, newest first.
func (d *Hangar) history(head string) ([]api.HistoryEntry, error) {
	format := "%x1e%H%x1f%s%x1f%aI%x1f" + trailer("By") + "%x1f" + trailer("Kind") + "%x1f" + trailer("Machine") + "%x1f" + trailer("Rollback") + "%x1f%P%x1f"
	out, err := d.repo.Run("log", "-n", "200", "--name-only", "--no-renames", "--format="+format, head)
	entries := []api.HistoryEntry{}
	if err != nil {
		return entries, err
	}
	rolledBack := map[string]bool{}
	for _, record := range strings.Split(out, "\x1e")[1:] {
		fields := strings.SplitN(record, "\x1f", 9)
		if len(fields) < 9 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, fields[2])
		// Only the owner and auto mode decide. The git author is whoever set up the clone.
		by := "you"
		if strings.TrimSpace(fields[3]) == string(Auto) {
			by = "auto mode"
		}
		entry := api.HistoryEntry{
			Commit: fields[0], Subject: fields[1], At: at, By: by,
			Kind: strings.TrimSpace(fields[4]), First: fields[7] == "", Items: []string{},
		}
		if entry.Kind == "" {
			entry.Kind = "other"
		}
		if machine := strings.TrimSpace(fields[5]); machine != "" {
			entry.Machine = &machine
		}
		// Newer commits come first, so a rollback that was itself rolled back is known by
		// now, and the change it undid is in effect again.
		if target := strings.TrimSpace(fields[6]); target != "" && !rolledBack[fields[0]] {
			rolledBack[target] = true
		}
		seen := map[string]bool{}
		for _, path := range strings.Split(strings.TrimSpace(fields[8]), "\n") {
			if item := itemOf(strings.TrimSpace(path)); item != "" && !seen[item] {
				seen[item] = true
				entry.Items = append(entry.Items, item)
			}
		}
		entries = append(entries, entry)
	}
	for index := range entries {
		entries[index].RolledBack = rolledBack[entries[index].Commit]
	}
	return entries, nil
}

// offerVersion is what a decision is made on: the content a change offers, and the
// library's content of the same item that the diff compared it with. Accepting refuses
// when either one moved on, because the diff the owner read no longer says what happens.
func offerVersion(offered, library string) string { return offered + ":" + library }

// ChangeDiff shows what accepting a change would do to the library. Given a version, it
// refuses when the change holds another, so the diff shown always matches what a decision sends.
func (d *Hangar) ChangeDiff(id, version string) (api.Diff, error) {
	diff, current, err := d.Offered(id)
	if err == nil && version != "" && version != current {
		return api.Diff{}, errors.New("this change moved on since it was listed. It shows again after the next sync")
	}
	return diff, err
}

// Offered is ChangeDiff with the version of what it shows, to pass back with a decision.
func (d *Hangar) Offered(id string) (api.Diff, string, error) {
	machine, item, err := splitChangeID(id)
	if err != nil {
		return api.Diff{}, "", err
	}
	var source string
	var p pendingItem
	waiting := false
	if machine == d.id.ID {
		// A read changes nothing, so this machine's diff comes from the state its last sync
		// wrote, as the list of changes does. A sync replaces that file whole, so reading it
		// doesn't wait for one.
		state, _ := d.readState(machine)
		source = state.Snapshot
		p, waiting = findPending(state.Pending, item)
	} else {
		state, _ := d.readState(machine)
		source = d.rev(pendingRef(machine))
		p, waiting = findPending(state.Pending, item)
	}
	// Each of these has no diff to show, and no version an accept could be checked against.
	switch {
	case !waiting:
		return api.Diff{}, "", fmt.Errorf("%s is no longer waiting. Run hangar changes", item)
	case p.Held:
		return api.Diff{}, "", fmt.Errorf("%s stays on its machine, so there is no diff to show: %s", item, firstFailure(p))
	case source == "":
		return api.Diff{}, "", fmt.Errorf("%s hasn't been uploaded yet. Try again after its machine's next sync", item)
	}
	base := d.rev(originRef)
	if base == "" {
		base = d.head()
	}
	offered := d.rev(source + ":" + item)
	if offered == "" {
		offered = "deleted"
	}
	diff, err := d.diff(base, source, item)
	return diff, offerVersion(offered, d.rev(base+":"+item)), err
}

// HistoryDiff shows what one accepted commit changed.
func (d *Hangar) HistoryDiff(commit string) (api.Diff, error) {
	full := d.rev(commit + "^{commit}")
	if full == "" {
		return api.Diff{}, fmt.Errorf("%s isn't a commit in the library", commit)
	}
	parent := d.rev(full + "^")
	if parent == "" {
		parent = "4b825dc642cb6eb9a060e54bf8d69288fbee4904" // git's empty tree
	}
	return d.diff(parent, full, "")
}

func (d *Hangar) diff(from, to, path string) (api.Diff, error) {
	args := []string{"diff", "--no-color", "--no-renames", "--no-ext-diff", "-U3", from, to}
	if path != "" {
		args = append(args, "--", path)
	}
	out, err := d.repo.Run(args...)
	if err != nil {
		return api.Diff{}, err
	}
	diff := api.Diff{Files: []api.DiffFile{}}
	for _, section := range strings.Split("\n"+out, "\ndiff --git ")[1:] {
		header, body, hasHunks := strings.Cut(section, "\n@@")
		file := api.DiffFile{Status: "modified"}
		for _, line := range strings.Split(header, "\n") {
			switch {
			case strings.HasPrefix(line, "new file mode"):
				file.Status = "added"
				if line == "new file mode 100755" {
					file.Mode = "+x"
				}
			case strings.HasPrefix(line, "deleted file mode"):
				file.Status = "deleted"
			case line == "new mode 100755":
				file.Mode = "+x"
			case line == "new mode 100644":
				file.Mode = "-x"
			case strings.HasPrefix(line, "Binary files"), strings.HasPrefix(line, "GIT binary patch"):
				file.Binary = true
			case strings.HasPrefix(line, "+++ b/"):
				file.Path = strings.TrimPrefix(line, "+++ b/")
			case strings.HasPrefix(line, "--- a/") && file.Path == "":
				file.Path = strings.TrimPrefix(line, "--- a/")
			}
		}
		if file.Path == "" {
			// A binary or empty file has no --- or +++ line. Its path is in "a/x b/x".
			first, _, _ := strings.Cut(header, "\n")
			if _, after, found := strings.Cut(first, " b/"); found {
				file.Path = after
			}
		}
		if hasHunks {
			file.Patch = "@@" + body
		}
		diff.Files = append(diff.Files, file)
	}
	return diff, nil
}

// File returns one accepted library file for reading.
func (d *Hangar) File(path string) (api.FileContent, error) {
	if itemOf(path) == "" {
		return api.FileContent{}, fmt.Errorf("%s isn't a library file", path)
	}
	data, found := d.show(d.head(), path)
	if !found {
		return api.FileContent{}, fmt.Errorf("%s isn't in the library", path)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return api.FileContent{Path: path, Binary: true}, nil
	}
	return api.FileContent{Path: path, Content: string(data)}, nil
}
