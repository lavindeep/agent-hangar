package hangar

import (
	"bytes"
	"context"
	"crypto/sha256"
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
	return d.statesContext(nil)
}

func (d *Hangar) statesContext(ctx context.Context) ([]machineState, map[string][]request, error) {
	var out []machineState
	var warnings bytes.Buffer
	refs, err := d.repo.RunWith(gitx.Cmd{Context: ctx, Stderr: &warnings}, "for-each-ref", "--format=%(refname)", stateRef(""), requestsRef(""))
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
	reports, blobErr := d.repo.BlobsContext(ctx, names)
	for _, name := range names {
		data := reports[name]
		if ref, ok := strings.CutSuffix(name, ":requests.json"); ok {
			if list := decodeRequests(data); list != nil {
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

// Read all item versions and skill entry points in one Git call.
func (d *Hangar) itemVersions(commit string) (map[string]string, error) {
	versions := map[string]string{}
	listing, err := d.repo.Raw(gitx.Cmd{}, "ls-tree", "-r", "-t", "-z", commit)
	for record := range bytes.SplitSeq(listing, []byte{0}) {
		meta, path, ok := strings.Cut(string(record), "\t")
		item := itemOf(path)
		entry := path == item+"/SKILL.md" && !strings.HasPrefix(meta, "040000 ")
		if ok && (path == item || entry) {
			versions[path] = entryVersion(meta)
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

// overviewKey holds everything an overview is read from that can change while this runs.
type overviewKey struct{ refs, state, local string }

type savedOverview struct {
	key  overviewKey
	page api.Overview
}

func (d *Hangar) overviewKey() (overviewKey, error) {
	// Unlike for-each-ref, show-ref also lists a detached HEAD.
	refs, refsErr := d.repo.RunWith(gitx.Cmd{Env: []string{"GIT_DIR=.git"}}, "show-ref", "--head")
	state, stateErr := os.ReadFile(d.statePath())
	local, localErr := os.ReadFile(filepath.Join(d.env.Dir, "local.json"))
	return overviewKey{refs, string(state), string(local)}, errors.Join(refsErr, stateErr, localErr)
}

// Overview is everything the dashboard shows, read from what the last sync left here.
// Open dashboards ask every few seconds, so an unchanged answer is reused. Callers share
// it and must not modify it.
func (d *Hangar) Overview() api.Overview {
	// Read the key first. A sync that lands during the read then misses next time.
	key, keyErr := d.overviewKey()
	if saved := d.page.Load(); keyErr == nil && saved != nil && saved.key == key {
		return saved.page
	}
	out, err := d.ReadOverview()
	// With changes waiting, a failed Git read can leave out a detail without an error.
	if keyErr == nil && err == nil && len(out.Changes) == 0 {
		d.page.Store(&savedOverview{key, out})
	}
	return out
}

// ReadOverview lets the CLI distinguish an empty list from a Git read failure.
// The dashboard can still show the saved machine reports while Git is down.
func (d *Hangar) ReadOverview() (api.Overview, error) {
	return d.overviewAt("", nil)
}

// Before a decision, use the just-fetched library and the current local
// files. The history and file browser aren't needed to recheck recipients.
func (d *Hangar) overviewAt(head string, own *survey) (api.Overview, error) {
	review := head != ""
	var headErr error
	if !review {
		head, headErr = d.readHead()
	}
	lib, acceptedErr := d.accepted(head)
	l, localErr := d.checkedLocal()
	states, queue, reportErr := d.states()
	out := api.Overview{
		Self: d.id.ID, Repo: cleanURL(d.id.Repo), Mode: lib.Manifest.Mode, Head: short(head),
		CheckedAt: l.CheckedAt, Machines: []api.Machine{}, Changes: []api.Change{},
	}
	// Older reports can borrow a comparison digest from an exact copy of the same item.
	comparisons := map[string]string{}
	copies := map[string]int{}
	skipped := map[string]string{}
	notesOnly := map[string]bool{}
	for index, state := range states {
		if own != nil && state.ID == d.id.ID {
			state = own.State
		}
		for _, p := range state.Pending {
			if p.Origin == "found" && !p.Held && !p.Incomplete {
				copies[p.Item]++
			}
			if !p.Held && !p.Incomplete && p.Comparison != "" {
				comparisons[p.Item+"@"+p.Version] = p.Comparison
			}
		}
		// A report written by another version may leave lists out. The dashboard expects lists.
		state.Targets = slices.Clone(orEmpty(state.Targets))
		for j := range state.Targets {
			// A missing Own distinguishes older reports from tools with no local copies.
			t := &state.Targets[j]
			t.Skills, t.Agents, t.Kept = orEmpty(t.Skills), orEmpty(t.Agents), orEmpty(t.Kept)
		}
		if localErr != nil && state.ID == d.id.ID {
			state.Problems = append(state.Problems, localErr.Error())
		}
		state.Problems = orEmpty(state.Problems)
		states[index] = state
		out.Machines = append(out.Machines, api.Machine{
			ID: state.ID, Name: state.Name, OS: state.OS, Self: state.ID == d.id.ID, SeenAt: state.SeenAt,
			Head: short(state.Head), Behind: state.Head != head, Version: state.Hangar,
			Targets: state.Targets, Problems: state.Problems, Kept: orEmpty(state.Kept), Offered: offered(state, queue[state.ID]),
			LeftAlone: orEmpty(state.LeftAlone),
		})
	}
	origin := head
	var originErr error
	if !review {
		origin, originErr = d.repo.Run("rev-parse", "--verify", originRef+"^{commit}")
	}
	if originErr != nil {
		originErr = fmt.Errorf("couldn't read %s: %w. Run hangar sync to refresh it", originRef, originErr)
	}
	var versions map[string]string
	for i, state := range states {
		if len(state.Pending) == 0 {
			continue
		}
		if versions == nil && originErr == nil {
			versions, originErr = d.itemVersions(origin)
		}
		d.restoreReportModes(&state)
		source := pendingRef(state.ID)
		if state.ID == d.id.ID {
			source = state.Snapshot
		}
		var snapshot map[string]string
		if source != "" && slices.ContainsFunc(state.Pending, func(p pendingItem) bool {
			if p.Held || p.Version == "deleted" {
				return false
			}
			if strings.HasPrefix(p.Item, "skills/") {
				return p.Origin == "edit"
			}
			return state.Version < 2
		}) {
			var err error
			snapshot, err = d.itemVersions(source)
			if err != nil {
				reportErr = errors.Join(reportErr, fmt.Errorf("couldn't check the files from %s: %w. Run hangar sync to refresh them", state.Name, err))
			}
		}
		requests := map[string]string{}
		for _, req := range queue[state.ID] {
			requests[req.Item+"@"+req.Version] = req.Action
		}
		took, err := d.readTaken(state.ID, state.Head, origin)
		if err != nil {
			reportErr = errors.Join(reportErr, err)
		}
		for _, p := range state.Pending {
			// Older machines could report an empty folder as a deleted file.
			if p.Origin == "found" && p.Version == "deleted" {
				out.Machines[i].Problems = append(out.Machines[i].Problems, fmt.Sprintf("Check the local copy of %s on %s. Update Agent Hangar there and run hangar sync.", p.Item, state.Name))
				continue
			}
			current := versions[p.Item]
			reported := p.Item + "@" + p.Version
			p.restoreOfferMode(state.Version, snapshot[p.Item])
			offer := p.Item + "@" + p.Version
			legacy := p.Origin == "found" && !p.Held && !p.Incomplete && p.Comparison == ""
			unverified := legacy && strings.HasPrefix(p.Item, "skills/")
			if legacy && copies[p.Item] > 1 {
				if _, known := comparisons[offer]; !known {
					comparisons[offer] = d.snapshotComparison(source, p)
				}
				p.Comparison = comparisons[offer]
			}
			if originErr == nil {
				p.InLibrary = current != ""
				// The folder may hold notes after the owner removes the skill.
				// Keep its tree for the diff, but it can't replace a tool's own skill.
				if p.Origin == "found" && strings.HasPrefix(p.Item, "skills/") {
					p.InLibrary = versions[p.Item+"/SKILL.md"] != ""
				}
				// A snapshot that skipped local entries can match the library even
				// though the machine still has its own copy after sync.
				if !p.Held && !p.Incomplete && !unverified && requests[reported] == "" {
					if current == p.Version || (current == "" && p.Version == "deleted") || took.offers[offer] {
						continue
					}
					// The machine will link a text match at its next sync, unless
					// it has an explicit request to carry out first.
					if p.Origin == "found" && p.Comparison != "" && took.comparisons[p.Item+"@"+current] == p.Comparison {
						continue
					}
				}
			}
			kind, name := kindOf(p.Item)
			change := api.Change{
				ID: ChangeID(state.ID, p.Item), Machine: state.ID, Item: p.Item, Kind: kind, Name: name,
				Origin: p.Origin, InLibrary: p.InLibrary, Files: p.Files, Since: p.Since, Held: p.Held,
				Checks: append([]api.Check{}, p.Checks...), LiveOn: orEmpty(p.LiveOn), Next: orEmpty(p.Next),
				Version: offerVersion(p.Version, current), Comparison: p.Comparison, Incomplete: p.Incomplete, Unverified: unverified,
			}
			if change.Files == nil {
				change.Files = []api.FileChange{}
			}
			// A notes-only draft can predate the restoration of SKILL.md.
			// Compare the reported tree with the library the owner sees now.
			if kind == "skill" && p.Origin == "edit" && !p.Held && p.Version != "deleted" {
				entry := p.Item + "/SKILL.md"
				if snapshot[p.Item] == p.Version && snapshot[entry] == "" {
					change.RemovesSkill = versions[entry] != ""
					if !change.RemovesSkill {
						notesOnly[change.ID] = true
					}
				}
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
			if action, sent := requests[reported]; sent {
				change.Request = &action
			}
			if p.Skipped != "" {
				skipped[change.ID] = p.Skipped
			}
			out.Changes = append(out.Changes, change)
		}
	}
	previewDelivery(&out, lib.Manifest, notesOnly)
	for i := range out.Changes {
		c := &out.Changes[i]
		// Keep the file versions first for diffs and matching copies. A
		// decision also names the tools and machines the owner reviewed.
		data, _ := json.Marshal([]any{c.Origin, c.LiveOn, c.Next, c.Reaches, c.ReceivingTargets, c.LocalTargets, c.Unassigned,
			c.Held, c.Stale, c.Request, c.Incomplete, c.Unverified, skipped[c.ID]})
		c.Version += fmt.Sprintf(":%x", sha256.Sum256(data))
	}
	if review {
		return out, errors.Join(reportErr, acceptedErr, localErr, originErr)
	}
	var libraryErr, historyErr error
	out.Library, libraryErr = d.library(head, lib, states)
	out.History, historyErr = d.history(head)
	if headErr != nil {
		return out, headErr
	}
	return out, errors.Join(reportErr, originErr, acceptedErr, libraryErr, historyErr)
}

// Like advance, protect the draft's files while allowing edits to the rest
// of an existing skill. A new or deleted skill stays together.
func reachesDraft(change, draft *api.Change) bool {
	if !draft.Held && draft.Version == change.Version {
		return true
	}
	if change.Kind != "skill" || !change.InLibrary || draft.RemovesSkill ||
		strings.HasPrefix(draft.Version, "deleted:") || len(draft.Files) == 0 {
		return false
	}
	edited := make(map[string]bool, len(draft.Files))
	for _, file := range draft.Files {
		edited[file.Path] = true
	}
	return slices.ContainsFunc(change.Files, func(f api.FileChange) bool { return !edited[f.Path] })
}

// Keep each remote target for review even when Reaches summarizes several
// targets as one machine.
func previewDelivery(out *api.Overview, m manifest.Manifest, notesOnly map[string]bool) {
	pending := make(map[string]*api.Change, len(out.Changes))
	for i := range out.Changes {
		c := &out.Changes[i]
		pending[c.ID] = c
	}
	for i := range out.Changes {
		c := &out.Changes[i]
		c.Reaches, c.LocalTargets, c.Unassigned, c.ReceivingTargets = []string{}, []string{}, nil, nil
		if notesOnly[c.ID] {
			continue
		}
		deleting := c.RemovesSkill || strings.HasPrefix(c.Version, "deleted:")
		linked := c.Kind != "settings" && c.Kind != "manifest"
		removing := deleting && linked
		root, _, _ := strings.Cut(c.Item, "/")
		for _, machine := range out.Machines {
			here := machine.ID == c.Machine
			if here && c.Origin == "found" && c.InLibrary {
				for _, t := range machine.Targets {
					if slices.Contains(c.LiveOn, t.ID) && !readsItem(t, c.Kind, c.Name) && !receives(*c, machine.ID, t, m) {
						c.Unassigned = append(c.Unassigned, t.ID)
					}
				}
			}
			if c.Held || c.Request != nil || here && deleting {
				continue
			}
			other := pending[ChangeID(machine.ID, c.Item)]
			edited := other != nil && other.Origin == "edit"
			if linked && !here && !removing && edited && !reachesDraft(c, other) {
				continue
			}
			// A full deletion keeps the whole draft behind an alias. A partial
			// removal still deletes an untouched SKILL.md.
			keepsDraft := removing && edited && (!c.RemovesSkill || slices.ContainsFunc(other.Files, func(f api.FileChange) bool {
				return f.Path == c.Item+"/SKILL.md"
			}))
			before := len(c.ReceivingTargets)
			for _, t := range machine.Targets {
				if here && slices.Contains(c.LiveOn, t.ID) {
					continue
				}
				// Only a link outside Hangar's control can outlive a change in sharing.
				reader := readsItem(t, c.Kind, c.Name)
				foreign := slices.Contains(t.BlockedDirs, root) || slices.Contains(t.BlockedItems, c.Item)
				if removing {
					if !reader || foreign && keepsDraft {
						continue
					}
				} else if !(reader && foreign) && !receives(*c, machine.ID, t, m) {
					continue
				}
				if !reader && linked && localBlocks(c, other, machine.Kept, t) {
					continue
				}
				if here {
					c.LocalTargets = append(c.LocalTargets, t.ID)
				} else {
					c.ReceivingTargets = append(c.ReceivingTargets, t.ID)
				}
			}
			if len(c.ReceivingTargets) > before {
				c.Reaches = append(c.Reaches, machine.ID)
			}
		}
	}
}

// A tool with its own copy links to the accepted file only when the two match.
func localBlocks(c, other *api.Change, kept []string, t api.Target) bool {
	blocks := func(item string) bool {
		return item == c.Item || c.Kind == "instructions" && strings.HasPrefix(item, "instructions/")
	}
	live := other != nil && slices.Contains(other.LiveOn, t.ID)
	if t.Own == nil {
		// Older reports don't say which tool keeps the file.
		if slices.ContainsFunc(kept, blocks) {
			return true
		}
		if other == nil || other.Origin != "found" || !live && !slices.Contains(other.Next, t.ID) {
			return false
		}
	} else if !slices.ContainsFunc(t.Own, blocks) {
		return false
	}
	if !live || other.Held || other.Incomplete || other.Unverified || other.Request != nil {
		return true
	}
	return other.Version != c.Version && (c.Comparison == "" || c.Comparison != other.Comparison)
}

// Preview the assignment after acceptance, including rules made before a
// file was removed and tools that haven't synced yet.
func receives(c api.Change, machine string, t api.Target, m manifest.Manifest) bool {
	root, _, _ := strings.Cut(c.Item, "/")
	if slices.Contains(t.BlockedDirs, root) || slices.Contains(t.BlockedItems, c.Item) {
		return false
	}
	ref := manifest.Target{ID: t.ID, Machine: machine, Tool: tools.Tool(t.Tool)}
	switch c.Kind {
	case "manifest":
		return machine != c.Machine
	case "settings":
		return ref.Tool != "" && tools.SettingsTool(c.Name) == ref.Tool
	case "instructions":
		if !c.InLibrary && c.Origin == "found" && m.Instructions.Default == "" && c.Name == "default.md" {
			m.Instructions.Default = c.Name
		}
		file, _ := m.InstructionsFor(ref)
		return file == c.Name
	case "skill":
		return manifest.Matches(m.Skills[c.Name].Only, ref)
	case "agent":
		return ref.Tool == tools.Claude && manifest.Matches(m.Agents[c.Name].Only, ref)
	}
	return false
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
	holders := func(kind, name string) []string {
		ids := []string{}
		for _, state := range states {
			for _, t := range state.Targets {
				if readsItem(t, kind, name) {
					ids = append(ids, t.ID)
				}
			}
		}
		return ids
	}
	sizes := map[string]int{}
	listing, err := d.repo.Tree(head, "instructions")
	for _, entry := range listing {
		sizes[strings.TrimPrefix(entry.Path, "instructions/")] = entry.Size
	}
	for _, file := range sortedKeys(lib.Instructions) {
		out.Instructions = append(out.Instructions, api.InstructionFile{
			File: file, Bytes: sizes[file],
			UsedBy: holders("instructions", file),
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
			Recipients: holders("skill", name),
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
			Recipients: holders("agent", name),
		})
	}
	for _, file := range sortedKeys(lib.Settings) {
		if tool := string(tools.SettingsTool(file)); tool != "" {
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
		if req.Action == "offer" && canOffer(state, req.Item) {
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
		entry.RollbackOf = strings.TrimSpace(fields[6])
		if entry.RollbackOf != "" && !rolledBack[entry.Commit] {
			rolledBack[entry.RollbackOf] = true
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
	if err == nil && version != "" && version != current && !strings.HasPrefix(version, current+":") {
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
	offered := d.itemVersion(source, item)
	if offered == "" {
		offered = "deleted"
	}
	diff, err := d.diff(base, source, item)
	return diff, offerVersion(offered, d.itemVersion(base, item)), err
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
	diff, err := d.diff(parent, full, "")
	if err != nil {
		return diff, err
	}
	// Restoring SKILL.md can make an existing folder a skill again. Its
	// reversal removes the entry point without archiving a whole folder.
	var before map[string]string
	for i, file := range diff.Files {
		item := itemOf(file.Path)
		if file.Status != "added" || file.Path != item+"/SKILL.md" {
			continue
		}
		if before == nil {
			before, err = d.itemVersions(parent)
			if err != nil {
				return diff, err
			}
		}
		diff.Files[i].ExistingFolder = before[item] != ""
	}
	if len(diff.Files) == 1 && diff.Files[0].Path == manifest.File {
		from, to := parent+":"+manifest.File, full+":"+manifest.File
		files, err := d.repo.Blobs([]string{from, to})
		if err != nil {
			return diff, err
		}
		if rules := changedRules(files[from], files[to]); len(rules) > 0 {
			diff.Instructions, diff.AdditionalRules = &rules[0], rules[1:]
		}
	}
	return diff, nil
}

// Read both versions. A patch may leave out the section heading that identifies a rule.
func changedRules(from, to []byte) []api.RuleChange {
	before, err := manifest.Parse(from)
	if err != nil {
		return nil
	}
	after, err := manifest.Parse(to)
	if err != nil {
		return nil
	}

	// The dashboard substitutes the rule summary for the manifest diff.
	// Do so only when these rules explain every byte that would change.
	onlyRules := before
	onlyRules.Instructions = after.Instructions
	if !bytes.Equal(before.Encode(), from) || !bytes.Equal(onlyRules.Encode(), to) {
		return nil
	}

	var changes []api.RuleChange
	add := func(key, a, b string) {
		if a == b {
			return
		}
		change := api.RuleChange{Target: key}
		if a != "" {
			change.Before = &a
		}
		if b != "" {
			change.After = &b
		}
		if id, ok := strings.CutPrefix(key, "target:"); ok && (a == "" || b == "") {
			inherited := before
			if b == "" {
				inherited = after
			}
			change.Inherited = inheritedInstructions(inherited, id)
		}
		changes = append(changes, change)
	}

	addScope := func(prefix string, old, next map[string]string) {
		keys := map[string]bool{}
		for key := range old {
			keys[key] = true
		}
		for key := range next {
			keys[key] = true
		}
		for _, key := range sortedKeys(keys) {
			add(prefix+key, old[key], next[key])
		}
	}

	// Show the broad rule before any exceptions saved with it.
	a, b := before.Instructions, after.Instructions
	add("default", a.Default, b.Default)
	addScope("tool:", a.Tool, b.Tool)
	addScope("machine:", a.Machine, b.Machine)
	addScope("target:", a.Target, b.Target)
	return changes
}

// Standard and extra installs use machine/tool and machine/tool.slug, even after a
// machine stops reporting. Resolve against the manifest at the time of the change.
func inheritedInstructions(m manifest.Manifest, id string) *string {
	machine, install, ok := strings.Cut(id, "/")
	tool, name, extra := strings.Cut(install, ".")
	if !ok || machine == "" || (extra && (name == "" || slug(name) != name)) {
		return nil
	}
	if _, known := tools.For(tools.Tool(tool)); !known {
		return nil
	}
	file, err := m.InstructionsFor(manifest.Target{ID: id, Machine: machine, Tool: tools.Tool(tool)})
	if err != nil {
		return nil
	}
	return &file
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

// DashboardFiles describes local storage without opening the backup or publishing its path.
func (d *Hangar) DashboardFiles() (api.Dashboard, error) {
	info := api.Dashboard{LibraryDir: d.placer.Show(d.repo.Dir), Backup: d.placer.Show(d.placer.Backup), Devices: []api.PairedDevice{}}
	file, err := os.Stat(d.placer.Backup)
	if err == nil {
		at := file.ModTime()
		info.BackedUpAt = &at
	} else if !os.IsNotExist(err) {
		return api.Dashboard{}, fmt.Errorf("couldn't check the backup: %w", err)
	}
	return info, nil
}
