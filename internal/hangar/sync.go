package hangar

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/checks"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// pendingItem is one difference between this machine and the library that waits for the owner.
type pendingItem struct {
	Item      string           `json:"item"`
	Origin    string           `json:"origin"`
	InLibrary bool             `json:"inLibrary"`
	Files     []api.FileChange `json:"files"`
	Since     time.Time        `json:"since"`
	Held      bool             `json:"held"`
	Checks    []api.Check      `json:"checks"`
	LiveOn    []string         `json:"liveOn"`
	Next      []string         `json:"next,omitempty"`
	// Base is the id of the item's accepted content when the change was first noticed.
	// When the library's copy no longer matches it, the change is stale.
	Base string `json:"base"`
	// Version is the id of the item's content in this machine's snapshot. A decision names
	// the version it was made on, so it never lands on content the owner didn't see.
	Version    string `json:"version"`
	Comparison string `json:"comparison,omitempty"`
	Incomplete bool   `json:"incomplete,omitempty"`
	Skipped    string `json:"skipped,omitempty"` // fingerprint of local entries the Git snapshot omits

	source string    // for a found item, the real path
	stale  bool      // the library's copy no longer matches Base
	latest time.Time // when this machine first saw its current version
}

// Version 2 checks the reviewed tools and replacement before applying a
// queued decision and includes the executable bit in single-file versions.
const reportVersion = 2

// machineState is state.json, one machine's report to the others.
type machineState struct {
	Version   int               `json:"version"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	OS        string            `json:"os"`
	Hangar    string            `json:"hangar"`
	Session   *dashboardSession `json:"session,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
	SeenAt    time.Time         `json:"seenAt"`
	Head      string            `json:"head"`
	Targets   []api.Target      `json:"targets"`
	Problems  []string          `json:"problems"`
	Pending   []pendingItem     `json:"pending"`
	Kept      []string          `json:"kept,omitempty"`
	LeftAlone []string          `json:"leftAlone,omitempty"`
	// Snapshot is the survey's commit of the waiting changes. Only this machine's state.json
	// keeps it, beside the list it belongs to, so a diff can be read without a new survey.
	Snapshot string `json:"snapshot,omitempty"`
	// OwnerOnly is Report.OwnerOnly, for a session that starts from this file. It stays on
	// this machine too.
	OwnerOnly []string `json:"ownerOnly,omitempty"`
}

// survey is one look at this machine: what it links, what it found, what waits.
type survey struct {
	State     machineState
	Library   accepted
	Snapshot  string // commit holding main plus every waiting change that may leave the machine
	OwnerOnly []string
	// Unreadable means the accepted library couldn't be read, so State leaves out this
	// machine's own files. A decision on one isn't stale because its file isn't listed.
	Unreadable bool
}

// Report is what one sync did, for the command line.
type Report struct {
	Problems []string
	// OwnerOnly holds the Problems an agent can't fix, so agent sessions leave them out.
	OwnerOnly []string
	// LeftAlone names the links to folders outside Agent Hangar that it doesn't touch.
	LeftAlone    []string
	Targets      int
	Waiting      int
	Online       bool
	UploadFailed bool
	// Recheck is when an edit that auto mode can't accept yet becomes old enough. Zero
	// when there is none.
	Recheck time.Time
}

// Sync brings this machine in line with the library and reports its state to the others.
func (d *Hangar) Sync() (Report, error) {
	return d.SyncContext(context.Background())
}

// SyncContext lets shutdown cancel the wait for the setup lock. Once a sync has
// the lock, it runs to completion.
func (d *Hangar) SyncContext(ctx context.Context) (Report, error) {
	release, err := d.lockContext(ctx, false)
	if err != nil {
		return Report{}, err
	}
	defer release()
	return d.sync()
}

// SyncSession is Sync for an agent session that waits for it. The setup lock and the
// repository share the limit. When it runs out, the session starts with what this machine
// has, and the report says so. Work on this machine's files always runs to completion.
func (d *Hangar) SyncSession(limit time.Duration) (Report, error) {
	began := d.env.Now()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	release, err := d.lockContext(ctx, false)
	if errors.Is(err, context.DeadlineExceeded) {
		last, _ := d.readState(d.id.ID)
		return Report{
			Problems: []string{"another Agent Hangar run on this machine is still working, so this session may start on older instructions."},
			Waiting:  len(last.Pending),
		}, nil
	}
	if err != nil {
		return Report{}, err
	}
	defer release()
	// Sessions that start together share the first sync whose fetch began after they did. It
	// saw everything accepted before they started. A time in the future means the clock went
	// back, so it proves nothing.
	if at := d.readLocal().FetchBegan; at != nil && at.After(began) && !at.After(d.env.Now()) {
		if report, ok := d.finishedReport(); ok {
			return report, nil
		}
	}
	session := *d
	session.network = ctx
	return session.sync()
}

// finishedReport returns this machine's last report, and false when a sync still has
// something to fetch, apply, send or decide. It changes nothing.
func (d *Hangar) finishedReport() (Report, bool) {
	last, known := d.readState(d.id.ID)
	if !known || last.Hangar != d.env.Version || d.readLocal().RemoteDigest == "" {
		return Report{}, false
	}
	// The clone's main and the fetched main must be the commit in the report. A decision
	// queued for this machine would add a line.
	refs, err := d.repo.Run("for-each-ref", "--format=%(objectname)", mainRef, originRef, requestsRef(d.id.ID))
	if err != nil || refs != last.Head+"\n"+last.Head {
		return Report{}, false
	}
	return Report{Problems: last.Problems, OwnerOnly: last.OwnerOnly, Waiting: len(last.Pending)}, true
}

func (d *Hangar) sync() (Report, error) {
	l, err := d.loadLocal()
	if err != nil {
		return Report{}, err
	}
	if d.network == nil { // a session doesn't wait for it
		d.tidy(&l)
	}
	var problems []string
	online := true
	began := d.env.Now()
	if err := d.fetch(); err != nil {
		online = false
		problems = append(problems, fmt.Sprintf("couldn't reach the repository, so this machine may be behind: %v.", err))
	} else {
		now := d.env.Now()
		l.CheckedAt, l.FetchBegan = &now, &began
	}
	if origin := d.rev(originRef); origin != "" {
		if err := d.advance(origin, &l); err != nil {
			if _, pending := os.Stat(d.movePath()); !errors.Is(pending, fs.ErrNotExist) {
				return Report{}, fmt.Errorf("couldn't finish applying the library. Run hangar sync to retry: %w", err)
			}
			problems = append(problems, fmt.Sprintf("couldn't apply the newest accepted changes: %v.", err))
		}
	}
	s, err := d.survey(&l)
	if err != nil {
		return Report{}, err
	}
	var recheck time.Time
	late := false
	if online && !s.Unreadable {
		resurvey, failed := d.runRequests(&l, s)
		if resurvey {
			if s, err = d.survey(&l); err != nil {
				if len(failed) > 0 {
					return Report{}, errors.Join(errors.New(strings.Join(failed, " ")), err)
				}
				return Report{}, err
			}
		}
		problems = append(problems, failed...)
		if s.Library.Manifest.Mode == manifest.ModeAuto && len(s.State.Pending) > 0 {
			// Each accept fetches again. A decision that arrives with it is too late for this
			// sync, so the next repository check must see it as new.
			queue, main := d.rev(requestsRef(d.id.ID)), d.rev(originRef)
			// Accepting loads and saves these records too, and checks them against the report.
			// Share both, or saving this copy later would forget which edits it found out of date.
			if err := d.saveSurvey(&l, s); err != nil {
				return Report{}, err
			}
			var accepted bool
			var refused []string
			if accepted, refused, recheck, err = d.autoAccept(s); err != nil {
				return Report{}, err
			}
			problems = append(problems, refused...)
			if l, err = d.loadLocal(); err != nil {
				return Report{}, err
			}
			newest := d.rev(originRef)
			late = d.rev(requestsRef(d.id.ID)) != queue || newest != main && newest != d.head()
			if accepted {
				if s, err = d.survey(&l); err != nil {
					return Report{}, err
				}
			}
		}
	}
	s.State.Problems = orEmpty(append(problems, s.State.Problems...))
	if err := d.saveSurvey(&l, s); err != nil {
		return Report{}, err
	}
	uploadFailed := false
	if online {
		if err := d.report(s, &l); err != nil {
			uploadFailed = true
			s.State.Problems = append(s.State.Problems, fmt.Sprintf("couldn't report this machine's state: %v.", err))
			_ = writeJSON(d.statePath(), s.State)
		} else if late {
			l.RemoteDigest = ""
		}
	}
	if err := d.saveLocal(l); err != nil {
		return Report{}, err
	}
	return Report{
		Problems: s.State.Problems, OwnerOnly: s.OwnerOnly, LeftAlone: s.State.LeftAlone,
		Targets: len(s.State.Targets), Waiting: len(s.State.Pending),
		Online: online, UploadFailed: uploadFailed, Recheck: recheck,
	}, nil
}

// tidy packs the loose objects that old reports leave in the clone, once there are about
// 5,000. At about 6,700, each fetch starts git gc --auto, which leaves unreachable objects
// loose until they are two weeks old, so the next fetch starts it again. A full gc packs
// them, and keeps them for the same two weeks. Git 2.54 and newer pack them too, so the loop
// is only in older versions. An owner who set when Git cleans up keeps that choice.
//
// It runs before the fetch, because only one gc can run at a time and the fetch may start
// its own. Nothing depends on it, so a failure only waits for the next try.
func (d *Hangar) tidy(l *local) {
	// Like Git, count one of the 256 folders that share the objects evenly.
	loose, _ := os.ReadDir(d.libraryPath(".git/objects/17"))
	if len(loose) < 20 || d.env.Now().Sub(l.TidiedAt) < 6*time.Hour {
		return
	}
	if _, err := d.repo.Run("config", "--get-regexp", `^(gc|maintenance)\.auto$`); gitx.Code(err) != 1 {
		return // one of them is set
	}
	// Saved first, so a sync that fails later doesn't start another one at once.
	l.TidiedAt = d.env.Now()
	if d.saveLocal(*l) != nil {
		return
	}
	_, _ = d.repo.Run("gc", "--cruft", "--quiet")
}

// local.json goes first. Once state.json holds the new head, local.json is all that
// remembers which of this machine's own files the library took meanwhile.
// Until the report succeeds, the next repository check must retry this sync.
func (d *Hangar) saveSurvey(l *local, s survey) error {
	l.RemoteDigest = ""
	if err := d.saveLocal(*l); err != nil {
		return err
	}
	return writeJSON(d.statePath(), s.State)
}

func (d *Hangar) noticeItem(l *local, head, item string) {
	if seen, known := l.Seen[item]; item != "" && (!known || seen.Origin == "found") {
		l.Seen[item] = noticed{At: d.env.Now(), Base: d.itemVersion(head, item)}
	}
}

func (d *Hangar) statePath() string { return filepath.Join(d.env.Dir, "state.json") }

// recall takes when each waiting edit was first seen, and what the library held then, from
// this machine's last report when local.json lost it. Seen first from a newer main, an
// addition the library got by name meanwhile would count as a live edit of the library's.
func (d *Hangar) recall(l *local) {
	last, known := d.readState(d.id.ID)
	if !known {
		data, found := d.show(stateRef(d.id.ID), "state.json")
		known = found && json.Unmarshal(data, &last) == nil
	}
	// Without a matching report a legacy blob could have either mode.
	// Keep it stale even if the library has since dropped the execute bit.
	if !known || last.Version < 2 {
		for item, seen := range l.Seen {
			if seen.Origin != "found" && !strings.HasPrefix(item, "skills/") && fullCommit.MatchString(seen.Base) {
				seen.Base += "+?"
				l.Seen[item] = seen
			}
		}
	}
	d.restoreReportModes(&last)
	head := "" // Most calls need no commit, so it is looked up on first use.
	for _, p := range last.Pending {
		if !known || p.Origin != "edit" {
			continue
		}
		if seen, ok := l.Seen[p.Item]; ok {
			// Only restore a lost mode for the same edit. A newer local
			// record may already describe a different base.
			if seen.Origin != "found" && seen.At.Equal(p.Since) && seen.Version == p.Version &&
				strings.TrimSuffix(seen.Base, "+?") == strings.TrimSuffix(p.Base, "+x") {
				seen.Base = p.Base
				l.Seen[p.Item] = seen
			}
			continue
		}
		// The report can be older than the library taking this machine's copy. A take
		// counts only while the library still holds what it wrote: the newest commit that
		// touched the item is that take.
		base := p.Base
		if base == "" {
			if head == "" {
				head = d.head()
			}
			if d.rev(head+":"+p.Item) != "" {
				out, _ := d.repo.Run("log", "-1", "--format="+trailer("Machine")+"%x1f"+trailer("Took"), head, "--", p.Item)
				machine, took, _ := strings.Cut(out, "\x1f")
				if strings.TrimSpace(machine) == d.id.ID && strings.TrimSpace(took) == p.Item+"@"+p.Version {
					base = d.itemVersion(head, p.Item)
				}
			}
		}
		l.Seen[p.Item] = noticed{At: p.Since, Base: base}
	}
}

// survey applies the accepted library to this machine and lists what waits.
func (d *Hangar) survey(l *local) (survey, error) {
	if err := d.settleCheckout(l, false); err != nil {
		return survey{}, err
	}
	if err := d.addExcludes(); err != nil {
		return survey{}, err
	}
	head := d.head()
	if head == "" {
		return survey{}, fmt.Errorf("the library clone at %s has no commit. Move %s somewhere else, because it holds backup.zip and may hold edits nobody accepted, then run hangar init again", d.repo.Dir, d.env.Dir)
	}
	var problems []string
	lib, err := d.accepted(head)
	unreadable := err != nil
	noticedBefore := l.Seen
	applied := applyResult{}
	if unreadable {
		// A broken manifest must not unlink everything. Leave the machine as it is. Edits in
		// the clone are still listed, because one of them can be the repair.
		problems = append(problems, fmt.Sprintf("%v, so Agent Hangar changed nothing on this machine. This machine's own files and the decisions sent to it wait until the library can be read.", err))
		last, _ := d.readState(d.id.ID)
		applied.Placements, applied.LeftAlone = last.Targets, last.LeftAlone
		l.TakenFrom = cmp.Or(l.TakenFrom, last.Head)
	} else {
		applied = d.apply(lib, *l)
		problems = append(problems, applied.Problems...)
		problems = append(problems, d.applySettings(lib, d.targets(*l))...)
	}
	pending, err := d.pending(head, applied, l)
	if err != nil {
		return survey{}, err
	}
	snapshot, err := d.snapshot(head, pending)
	if err != nil {
		return survey{}, err
	}
	if unreadable {
		for item, seen := range noticedBefore {
			if _, listed := l.Seen[item]; !listed && seen.Origin == "found" {
				l.Seen[item] = seen
			}
		}
	} else if kept := d.dropConsumed(head, pending, l); len(kept) != len(pending) {
		pending = kept
		if snapshot, err = d.snapshot(head, pending); err != nil {
			return survey{}, err
		}
	}
	// A file's modification time can be set back, so the quiet period runs from when this
	// machine first saw each version.
	for index := range pending {
		p := &pending[index]
		seen := l.Seen[p.Item]
		if seen.Version != p.Version {
			seen.Version, seen.VersionAt = p.Version, d.env.Now()
		}
		seen.Origin = p.Origin
		l.Seen[p.Item] = seen
		p.latest = seen.VersionAt
	}
	state := machineState{
		Version: reportVersion, ID: d.id.ID, Name: d.id.Name, OS: d.env.OS, Hangar: d.env.Version,
		CreatedAt: d.id.CreatedAt, SeenAt: d.env.Now(), Head: head,
		Targets: orEmpty(applied.Placements), Problems: orEmpty(problems), Pending: pending, Kept: l.KeepLocal, Snapshot: snapshot,
		LeftAlone: applied.LeftAlone, OwnerOnly: applied.OwnerOnly,
	}
	return survey{State: state, Library: lib, Snapshot: snapshot, OwnerOnly: applied.OwnerOnly, Unreadable: unreadable}, nil
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// dropConsumed leaves out a file this machine has of its own when the library took that
// same version and no longer has it, as after a rollback made while this machine was off.
// New content is a new offer, and rolling back the rollback brings the file back.
func (d *Hangar) dropConsumed(head string, pending []pendingItem, l *local) []pendingItem {
	took := map[string]bool{}
	if last, known := d.readState(d.id.ID); known {
		took = d.taken(d.id.ID, cmp.Or(l.TakenFrom, last.Head), head).offers
	}
	consumed := map[string]string{}
	kept := []pendingItem{}
	for _, p := range pending {
		if p.Origin == "found" && !p.InLibrary && p.Version != "" &&
			(took[p.Item+"@"+p.Version] || l.Consumed[p.Item] == p.Version) {
			consumed[p.Item] = p.Version
			continue
		}
		kept = append(kept, p)
	}
	l.Consumed, l.TakenFrom = consumed, ""
	return kept
}

// applySettings sets the library's settings keys and Agent Hangar's own hooks in each tool.
func (d *Hangar) applySettings(lib accepted, targets []target) []string {
	settings := place.Settings{Placer: d.placer}
	var head string
	if len(lib.Settings) > 0 {
		head = d.head()
	}
	hookFor := func(tool tools.Tool) []place.Hook {
		if d.env.Exe == "" {
			return nil
		}
		path := filepath.ToSlash(d.env.Exe)
		if runtime.GOOS != "windows" {
			// A POSIX shell still reads $, `, " and \ inside double quotes.
			path = strings.NewReplacer(`\`, `\\`, `$`, `\$`, "`", "\\`", `"`, `\"`).Replace(path)
		}
		exe := `"` + path + `"`
		return []place.Hook{
			{Event: "SessionStart", Command: exe + " hook session-start --tool " + string(tool), Timeout: 15},
			{Event: "PreToolUse", Matcher: "Bash|PowerShell", Command: exe + " hook guard --tool " + string(tool), Timeout: 10},
		}
	}
	shared := make(map[tools.Tool][]byte)
	for _, file := range sortedKeys(lib.Settings) {
		if tool := tools.SettingsTool(file); tool != "" {
			shared[tool], _ = d.show(head, "settings/"+file)
		} else {
			settings.Problems = append(settings.Problems, fmt.Sprintf("settings/%s in the library isn't a file Agent Hangar applies, so no tool gets it. Shared settings go in settings/claude.json or settings/codex.toml.", file))
		}
	}
	for _, t := range targets {
		hooks := hookFor(t.Layout.Tool)
		config := filepath.Join(t.Dir, t.Layout.Settings)
		switch t.Layout.Tool {
		case tools.Claude:
			settings.Claude(config, shared[tools.Claude], hooks)
		case tools.Codex:
			settings.Codex(filepath.Join(t.Dir, "hooks.json"), config, shared[tools.Codex], hooks)
		case tools.Antigravity:
			// apply already reports a linked config folder, because the skills folder is in it.
			path := filepath.Join(t.Dir, "config", "hooks.json")
			if d.placer.ForeignParent(t.Dir, path) == "" && hooks != nil {
				settings.AntigravityHooks(path, hooks)
			}
		}
	}
	return settings.Problems
}

func hasIgnoredPart(path string) bool {
	for _, part := range strings.Split(path, "/") {
		if place.Ignored(part) {
			return true
		}
	}
	return false
}

// pending lists this machine's waiting changes: edits made in place to library files, and
// real files in the tools' folders that the library didn't put there.
func (d *Hangar) pending(head string, applied applyResult, l *local) ([]pendingItem, error) {
	edits, err := d.pendingEdits(l)
	if err != nil {
		return nil, err
	}
	byItem := map[string]*pendingItem{}
	for _, entry := range edits {
		item := itemOf(entry.Path)
		if item == "" || hasIgnoredPart(entry.Path) {
			continue
		}
		p, seen := byItem[item]
		if !seen {
			p = &pendingItem{Item: item, Origin: "edit"}
			byItem[item] = p
		}
		p.Files = append(p.Files, api.FileChange{Path: entry.Path, Status: entry.Status})
	}
	for _, f := range applied.Found {
		// The machine's own copies wait behind its edit, as other copies wait behind a found one.
		if p, edited := byItem[f.Item]; edited {
			p.Next = append(append(p.Next, f.Targets...), f.Next...)
			continue
		}
		byItem[f.Item] = &pendingItem{Item: f.Item, Origin: "found", InLibrary: f.InLibrary, LiveOn: f.Targets, Next: f.Next, source: f.Source}
	}

	now := d.env.Now()
	seen := map[string]noticed{}
	out := make([]pendingItem, 0, len(byItem))
	items := sortedKeys(byItem)
	accepted, err := d.versionsOf(head, items)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		p := byItem[item]
		kind, name := kindOf(item)
		root := d.libraryPath(item)
		if p.Origin == "found" {
			root = p.source
		} else {
			p.InLibrary = accepted[item] != ""
			for _, t := range applied.Placements {
				if readsItem(t, kind, name) {
					p.LiveOn = append(p.LiveOn, t.ID)
				}
			}
		}
		first, known := l.Seen[item]
		// A found file's record says when the machine's own copy was seen. An edit in the
		// clone is a different change, so it starts its own.
		if !known || first.Origin == "found" && p.Origin == "edit" {
			first = noticed{At: now, Base: accepted[item]}
		}
		p.Since, p.Base = first.At, first.Base
		p.stale = accepted[item] != first.Base
		seen[item] = first
		files := readFiles(root, item)
		// An edit is judged on the files it touched. An accepted file is not judged again.
		changed := map[string]bool{}
		for _, file := range p.Files {
			changed[file.Path] = true
		}
		var skillFile []byte
		var scanned []checks.File
		for _, file := range files {
			if file.Path == item+"/SKILL.md" {
				skillFile = file.Content
			}
			if p.Origin == "found" || changed[file.Path] {
				scanned = append(scanned, file)
			}
		}
		check := func(name string, ok bool, detail string) {
			p.Checks = append(p.Checks, api.Check{Name: name, OK: ok, Detail: detail})
		}
		if reason := checks.Secret(scanned); reason != "" {
			p.Held = true
			check("secrets", false, d.secretWarning(reason))
		} else {
			check("secrets", true, "Nothing in it looks like a key or a password.")
		}
		switch kind {
		case "skill":
			if len(files) > 0 {
				if reason := checks.SkillFormat(skillFile); reason != "" {
					check("skill-format", false, reason+".")
				} else {
					check("skill-format", true, "SKILL.md has a name and a description.")
				}
			}
		case "settings":
			check("settings", false, "Shared settings change what agents may do on every machine, so this waits for you in auto mode too.")
			for _, file := range files {
				if reason := checks.SettingsFormat(file.Path, file.Content); reason != "" {
					check("settings-format", false, reason+". Fix it before you accept it.")
				}
			}
		case "manifest":
			check("manifest", false, manifest.File+" sets the mode and which tools get each file, so this waits for you in auto mode too.")
		}
		// A new import can have a source record hidden by Git ignore rules.
		record := filepath.Join(root, sourceFile)
		if p.Origin == "edit" && (changed[item+"/"+sourceFile] || first.Base == "" && place.IsRegular(record)) {
			check("import", false, importNote(record))
		}
		if p.Origin == "found" && p.Held {
			for _, file := range files {
				p.Files = append(p.Files, api.FileChange{Path: file.Path, Status: "added"})
			}
		}
		p.LiveOn = orEmpty(p.LiveOn)
		out = append(out, *p)
	}
	l.Seen = seen
	return out, nil
}

// importNote says where an imported skill came from. Its check never passes, so someone
// else's code waits for a person in auto mode too. The note goes into this machine's
// report, so it shows the address without a login, a query, or anything secret-like.
func importNote(path string) string {
	var source struct{ URL, Commit string }
	if data, err := place.ReadRegularFile(path); err == nil {
		_ = json.Unmarshal(data, &source)
	}
	const waits = "Someone else wrote it, so it waits for you in auto mode too."
	shown := ""
	if parsed, err := url.Parse(source.URL); err == nil && parsed.Host != "" {
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		shown = parsed.String()
	}
	if shown == "" || checks.Secret([]checks.File{{Content: []byte(shown)}}) != "" {
		return "Imported from another repository. " + waits
	}
	return fmt.Sprintf("Imported from %s at commit %s. %s", shown, short(source.Commit), waits)
}

// Local change detection skips unreadable and ignored paths. The snapshot
// checks the actual committed bytes before any pending content can leave.
func scanPaths(root string, visit func(string, fs.DirEntry)) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !place.Ignored(entry.Name()) {
			visit(path, entry)
		} else if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
}

// readFiles reads a file or folder as library paths under item. A missing path reads as
// no files.
func readFiles(root, item string) []checks.File {
	var files []checks.File
	scanPaths(root, func(path string, entry fs.DirEntry) {
		if !entry.Type().IsRegular() {
			return
		}
		info, err := entry.Info()
		if err != nil || info.Size() > 2<<20 {
			return
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return
		}
		name := item
		if rel, _ := filepath.Rel(root, path); rel != "." {
			name = item + "/" + filepath.ToSlash(rel)
		}
		files = append(files, checks.File{Path: name, Content: content})
	})
	return files
}

// snapshot builds a commit holding the accepted library plus every waiting change that may
// leave this machine, and fills in each change's version and files. It returns "" when
// nothing waits. A held change is left out, so a secret never reaches the repository.
func (d *Hangar) snapshot(head string, pending []pendingItem) (string, error) {
	var items, edited []string // what isn't held, and the edits among it
	for _, p := range pending {
		if !p.Held {
			items = append(items, p.Item)
			if p.Origin != "found" {
				edited = append(edited, p.Item)
			}
		}
	}
	commit, err := d.commitOn(head, "waiting changes", machineSignature, func(ix *index) error {
		var found []*pendingItem
		for i := range pending {
			p := &pending[i]
			switch {
			case p.Held:
				p.Comparison = ""
				p.Version = d.heldVersion(*p)
			case p.Origin == "found":
				found = append(found, p)
			}
		}
		if err := ix.addFound(found); err != nil {
			return err
		}
		if err := ix.addItems(edited); err != nil {
			return fmt.Errorf("couldn't record the edits on this machine: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if commit == "" {
		// A queued Keep still needs to match the machine's exact copy.
		var snapshot string
		versions, err := d.versionsOf(head, items)
		if err != nil {
			return "", err
		}
		for i, p := range pending {
			if !p.Held && p.Origin == "found" {
				pending[i].Version = versions[p.Item]
				if p.Incomplete {
					// The files match, but a skipped entry keeps this offer open for review.
					snapshot = head
				}
			}
		}
		return snapshot, nil
	}
	// The check that counts is on the exact bytes about to be uploaded. A file can change
	// after the first look, and the first look skips large files.
	changed, reasons := d.secretsIn(head, commit, items)
	heldMore := false
	for index := range pending {
		p := &pending[index]
		if reason := reasons[p.Item]; reason != "" {
			p.Held, heldMore = true, true
			for at := range p.Checks {
				if p.Checks[at].Name == "secrets" {
					p.Checks[at] = api.Check{Name: "secrets", OK: false, Detail: reason}
				}
			}
		}
	}
	if heldMore {
		return d.snapshot(head, pending)
	}
	versions, err := d.versionsOf(commit, items)
	if err != nil {
		return "", err
	}
	for index := range pending {
		p := &pending[index]
		if p.Held {
			continue
		}
		p.Version = versions[p.Item]
		if p.Version == "" {
			p.Version = "deleted"
		}
		if p.Origin == "found" {
			p.Files = []api.FileChange{}
			for _, file := range changed[p.Item] {
				p.Files = append(p.Files, file.FileChange)
			}
		}
	}
	return commit, nil
}

// heldVersion stands in for the version of a held change, whose content never reaches the
// repository. It comes from each file's name, size and modification time, so it moves when
// the content does and says nothing about the content.
func (d *Hangar) heldVersion(p pendingItem) string {
	root := p.source
	if p.Origin != "found" {
		root = d.libraryPath(p.Item)
	}
	hash := sha256.New()
	scanPaths(root, func(path string, entry fs.DirEntry) {
		if info, err := entry.Info(); err == nil && entry.Type().IsRegular() {
			fmt.Fprintf(hash, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		} else if target, err := os.Readlink(path); err == nil {
			// A link pointed somewhere else is a new version too.
			fmt.Fprintf(hash, "%s -> %s\n", path, target)
		}
	})
	return "held-" + hex.EncodeToString(hash.Sum(nil)[:8])
}

// scanLimit is the largest file Agent Hangar reads to look for secrets. A larger one is held.
const scanLimit = 32 << 20

func (d *Hangar) secretWarning(reason string) string {
	return reason + ". Remove the possible secret on " + d.id.Name + " before sharing this file."
}

// secretsIn lists the files commit changes in each item against head, and checks the
// committed bytes. It returns a reason for each item that has to be held.
func (d *Hangar) secretsIn(head, commit string, items []string) (changed map[string][]fileDiff, reasons map[string]string) {
	// What can't be read can't be called clean, so every failure here holds the item.
	unreadable := " couldn't be checked for secrets. Check that Hangar can read it on " + d.id.Name + "."
	changed, reasons = map[string][]fileDiff{}, map[string]string{}
	wanted := map[string]bool{}
	for _, item := range items {
		wanted[item] = true
	}
	files, err := d.diffFiles(head, commit)
	if err != nil {
		for _, item := range items {
			reasons[item] = item + unreadable
		}
		return changed, reasons
	}
	var ids []string
	for _, file := range files {
		for _, item := range itemsAbove(wanted, file.Path) {
			changed[item] = append(changed[item], file)
		}
		ids = append(ids, file.oid)
	}
	sizes := d.repo.Sizes(ids)

	type blob struct {
		item, path, oid string
		size            int
	}
	var blobs []blob
	// blocked says why an item's first file that can't be read holds it. The files before
	// that one are still checked, because a secret in them is the reason to show.
	blocked := map[string]string{}
	for _, item := range items {
		for _, file := range changed[item] {
			size, known := sizes[file.oid]
			switch {
			case file.Status == "deleted":
				continue
			case file.mode == "120000":
				blocked[item] = file.Path + " is a link. Replace it with a regular file on " + d.id.Name + " so Hangar can check it for secrets."
			case !known: // a submodule, or an object git can't read
				blocked[item] = file.Path + unreadable
			case size > scanLimit:
				blocked[item] = fmt.Sprintf("%s is too large to check for secrets. Reduce it to %d MiB or less on %s.", file.Path, scanLimit>>20, d.id.Name)
			}
			if blocked[item] != "" {
				break
			}
			blobs = append(blobs, blob{item, file.Path, file.oid, size})
		}
	}
	// Bound each batch by the size we already allow for one file. One object git can't read
	// ends its whole batch, so from then on each item is read alone.
	alone := false
	for len(blobs) > 0 {
		var ids []string
		total := 0
		for _, b := range blobs {
			if total += b.size; total > scanLimit || alone && b.item != blobs[0].item {
				break
			}
			ids = append(ids, b.oid)
		}
		batch := blobs[:len(ids)]
		contents, err := d.repo.Blobs(ids)
		if err != nil && batch[0].item != batch[len(batch)-1].item {
			alone = true
			continue
		}
		for _, b := range batch {
			if reasons[b.item] != "" {
				continue
			}
			if content, ok := contents[b.oid]; !ok || len(content) != b.size {
				reasons[b.item] = b.path + unreadable
			} else if reason := checks.Secret([]checks.File{{Path: b.path, Content: content}}); reason != "" {
				reasons[b.item] = d.secretWarning(reason)
			}
		}
		blobs = blobs[len(batch):]
	}
	for item, reason := range blocked {
		reasons[item] = cmp.Or(reasons[item], reason)
	}
	return changed, reasons
}

// fileDiff is a file that differs between two commits, with its mode and blob in the second.
type fileDiff struct {
	api.FileChange
	mode, oid string
}

func (d *Hangar) diffFiles(from, to string, paths ...string) ([]fileDiff, error) {
	args := []string{"diff", "--raw", "--no-abbrev", "-z", "--no-renames", from, to, "--"}
	out, err := d.repo.Raw(gitx.Cmd{}, append(args, paths...)...)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	var files []fileDiff
	for index := 0; index+1 < len(fields); index += 2 {
		meta := strings.Fields(fields[index])
		if len(meta) != 5 {
			return nil, fmt.Errorf("couldn't read Git's change for %s", fields[index+1])
		}
		status := "modified"
		switch meta[4] {
		case "A":
			status = "added"
		case "D":
			status = "deleted"
		}
		files = append(files, fileDiff{api.FileChange{Path: fields[index+1], Status: status}, meta[1], meta[3]})
	}
	return files, nil
}

// report pushes this machine's state and its snapshot of waiting changes. The state is
// pushed when something in it changed, and otherwise every 5 minutes so the other machines
// can tell this one is awake.
func (d *Hangar) report(s survey, l *local) error {
	state := s.State
	state.SeenAt, state.Snapshot, state.OwnerOnly = time.Time{}, "", nil
	// CLI syncs keep the running dashboard's address. Only that process
	// listens for it. Starting a dashboard always creates a fresh address.
	if d.live != nil {
		l.Session = &dashboardSession{d.live.id, d.env.Version}
	}
	state.Session = l.Session
	body, _ := json.Marshal(state)
	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:8])
	now := d.env.Now()
	if digest == l.ReportDigest && now.Sub(l.ReportedAt) < 5*time.Minute {
		state.SeenAt = l.ReportedAt
	} else {
		state.SeenAt = now.UTC().Truncate(time.Second)
	}
	content, _ := json.MarshalIndent(state, "", "  ")
	var refspecs []string
	updates := map[string]string{}
	if published, found := d.show(stateRef(d.id.ID), "state.json"); !found || !bytes.Equal(published, content) {
		commit, err := d.fileCommit("state.json", content)
		if err != nil {
			return err
		}
		refspecs = append(refspecs, "+"+commit+":"+stateRef(d.id.ID))
		updates[stateRef(d.id.ID)] = commit
	}
	if current := d.rev(pendingRef(d.id.ID)); current != s.Snapshot {
		if s.Snapshot == "" {
			refspecs = append(refspecs, ":"+pendingRef(d.id.ID))
		} else {
			refspecs = append(refspecs, "+"+s.Snapshot+":"+pendingRef(d.id.ID))
		}
		updates[pendingRef(d.id.ID)] = s.Snapshot
	}
	if len(refspecs) > 0 {
		if err := d.push(append([]string{"origin"}, refspecs...)...); err != nil {
			return err
		}
		for ref, value := range updates {
			if value == "" {
				_, _ = d.repo.Run("update-ref", "-d", ref)
			} else {
				_, _ = d.repo.Run("update-ref", ref, value)
			}
		}
	}
	l.ReportDigest, l.ReportedAt = digest, state.SeenAt
	l.RemoteDigest = d.fetchedDigest()
	return nil
}

// Fingerprint changes whenever something Agent Hangar watches on this machine changes: the
// library clone's files and the tools' folders. The background program compares it every
// couple of seconds, which costs a few hundred stat calls and no git.
func (d *Hangar) Fingerprint() string {
	hash := sha256.New()
	walk := func(root string) {
		scanPaths(root, func(path string, entry fs.DirEntry) {
			if info, err := entry.Info(); err == nil {
				fmt.Fprintf(hash, "%s %d %d %s\n", path, info.Size(), info.ModTime().UnixNano(), info.Mode())
			}
		})
	}
	for _, root := range contentRoots {
		walk(d.libraryPath(root))
	}
	for _, t := range d.targets(d.readLocal()) {
		fmt.Fprintf(hash, "target %s\n", t.Dir)
		walk(t.Layout.InstructionsPath(t.Dir))
		for _, dir := range []string{t.Layout.SkillsPath(t.Dir), t.Layout.AgentsPath(t.Dir)} {
			if dir == "" {
				continue
			}
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				path := filepath.Join(dir, entry.Name())
				if place.IsLink(path) {
					fmt.Fprintf(hash, "link %s %s\n", path, place.LinkTarget(path))
				} else {
					walk(path)
				}
			}
		}
	}
	return hex.EncodeToString(hash.Sum(nil)[:12])
}

// RemoteChanged asks the repository whether any ref moved since the last sync, without
// downloading anything. It also retries an unsent report and checks the 5-minute heartbeat.
func (d *Hangar) RemoteChanged(ctx context.Context) bool {
	l := d.readLocal()
	due := l.RemoteDigest == "" || d.env.Now().Sub(l.ReportedAt) >= 5*time.Minute
	args := []string{"ls-remote", "--sort=refname", "origin", mainRef, "refs/hangar/*"}
	if d.live != nil {
		args = append(args, updateRef(d.MachineID())+"*")
		for _, reply := range d.live.waiting {
			args = append(args, reply.grant)
		}
	} else if due {
		return true
	}
	refs, err := d.repo.RunWith(gitx.Cmd{Context: ctx}, args...)
	if err != nil {
		d.StopUpdates()
		return true
	}
	if d.live != nil {
		refs = d.checkUpdate(ctx, refs)
	}
	return due || refDigest(refs) != l.RemoteDigest
}
