package hangar

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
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
	Review  string    `json:"review,omitempty"`
}

// finished reports whether a queued decision already ran here. It leaves out Batch and
// Review, which an older Agent Hangar drops when it adds a decision to the queue.
func (l local) finished(req request) bool {
	return slices.ContainsFunc(l.Finished, func(done request) bool {
		return done.Item == req.Item && done.Action == req.Action && done.Version == req.Version && done.At.Equal(req.At)
	})
}

func (d *Hangar) readRequests(machine string) []request {
	data, _ := d.show(requestsRef(machine), "requests.json")
	return decodeRequests(data)
}

// A valid empty queue is []. A missing or unreadable one returns nil.
func decodeRequests(data []byte) []request {
	var list []request
	if json.Unmarshal(data, &list) != nil || slices.ContainsFunc(list, invalidRequest) {
		return nil
	}
	return list
}

// A queued Keep applies only to the copies the owner saw. A discard also
// depends on what would replace the draft, including no replacement at all.
func (d *Hangar) requestReview(head string, req request, p pendingItem) (string, error) {
	var replacement string
	if req.Action == "discard" {
		var err error
		replacement, err = d.repo.Run("ls-tree", "-z", head, "--", p.Item, manifest.File)
		if err != nil {
			return "", err
		}
		// The first reviewed discards covered only found copies, so the
		// origin was implicit. Still check every other part of that review.
		if req.Review != "" && p.Origin == "found" {
			old, _ := json.Marshal([]any{replacement, p.LiveOn, p.Next, p.Incomplete, p.Skipped})
			if fmt.Sprintf("%x", sha256.Sum256(old)) == req.Review {
				return req.Review, nil
			}
		}
	}
	data, _ := json.Marshal([]any{replacement, p.Origin, p.LiveOn, p.Next, p.Incomplete, p.Skipped})
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (d *Hangar) requestMatches(head string, req request, p pendingItem) (bool, error) {
	if req.Version != p.Version {
		return false, nil
	}
	if req.Review == "" {
		// An older request could not have included the omitted local files.
		return req.Action != "discard" || !p.Incomplete, nil
	}
	review, err := d.requestReview(head, req, p)
	return review == req.Review, err
}

// Older receivers ignore the review and act on the file version alone.
func (d *Hangar) receiver(machine string) (machineState, error) {
	state, known := d.readState(machine)
	if !known || state.ID != machine {
		return machineState{}, staleChange("couldn't read that machine's report. Run hangar sync, then review the changes again")
	}
	if state.Version < 2 {
		return state, fmt.Errorf("Update Agent Hangar on %s and let it sync before deciding on its copies from here", state.Name)
	}
	return state, nil
}

type requestResult struct {
	sent, skipped []string
}

// Send the whole selection for this machine in one push so it can't start
// discarding before the rest arrive. On each retry, leave any decision on
// a newer version alone and tell the caller which items we skipped.
func (d *Hangar) sendRequests(machine string, add ...request) (requestResult, error) {
	ref := requestsRef(machine)
	at := d.env.Now().UTC()
	var batch string
	if len(add) > 0 && add[0].Action == "discard" {
		batch = rand.Text()
	}
	var result requestResult
	for attempt := 0; attempt < 4; attempt++ {
		if err := d.fetch(); err != nil {
			return result, fmt.Errorf("couldn't reach the repository, so the decision wasn't sent: %w", err)
		}
		state, err := d.receiver(machine)
		if err != nil {
			return result, err
		}
		result = requestResult{}
		var ready []request
		replaced := make(map[string]string)
		for _, req := range add {
			if req.Action == "offer" && !canOffer(state, req.Item) {
				result.skipped = append(result.skipped, req.Item+" on "+state.Name)
				continue
			}
			if req.Version != "" {
				p, waiting := findPending(state.Pending, req.Item)
				match, err := d.requestMatches(originRef, req, p)
				if err != nil {
					return result, err
				}
				if !waiting || !match {
					result.skipped = append(result.skipped, req.Item+" on "+state.Name)
					continue
				}
			}
			req.At, req.Batch = at, batch
			ready = append(ready, req)
			replaced[req.Item] = req.Version
		}
		if len(ready) == 0 {
			return result, nil
		}
		old := d.rev(ref)
		list := d.readRequests(machine)
		if old != "" && list == nil {
			return result, fmt.Errorf("couldn't read the pending decisions for %s. Run hangar sync, then try again", state.Name)
		}
		for _, pending := range list {
			if version, ok := replaced[pending.Item]; ok && version == pending.Version {
				return result, staleChange("%s on %s already has a pending decision. Wait for it to sync", pending.Item, state.Name)
			}
		}
		list = slices.DeleteFunc(list, func(r request) bool {
			_, ok := replaced[r.Item]
			return ok
		})
		sent, err := d.pushRequests(ref, old, append(list, ready...))
		if sent {
			for _, req := range ready {
				result.sent = append(result.sent, req.Item+" on "+state.Name)
			}
		}
		if sent || err != nil {
			return result, err
		}
	}
	return result, errors.New("couldn't send the decision after four tries. Check that you can push to the repository, then try again")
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
	if err := d.push("--force-with-lease="+ref+":"+old, "origin", commit+":"+ref); err != nil {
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
		// Leave l.Finished alone, because rev is also empty when Git fails.
		return false, nil
	}
	list := d.readRequests(d.id.ID)
	if list == nil {
		return false, []string{"couldn't read this machine's pending decisions. Hangar will try again at the next sync."}
	}
	retry := make(map[string]bool)
	var batches [][]pendingItem
	batchIndex := make(map[string]int)
	for i, req := range list {
		if l.finished(req) {
			continue
		}
		if req.Action == "offer" {
			if canOffer(s.State, req.Item) {
				resurvey = d.offerHere(req.Item, l) || resurvey
			}
			continue
		}
		p, waiting := findPending(s.State.Pending, req.Item)
		if !waiting || decidable(p, req.Action) != nil {
			continue
		}
		match, err := d.requestMatches(s.State.Head, req, p)
		if err != nil {
			// No discards have run yet. Leave them and the rest of the queue for the next sync.
			failed = append(failed, fmt.Sprintf("couldn't check the replacement for %s: %v", p.Item, err))
			for j, waiting := range list {
				if j >= i || waiting.Action == "discard" {
					retry[waiting.Item] = true
				}
			}
			batches = nil
			break
		}
		if !match {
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
		for _, p := range batch {
			retry[p.Item] = true
		}
		if err := d.discardBatch(batch, l, retry); err != nil {
			failed = append(failed, fmt.Sprintf("couldn't finish the discard requested by another machine: %v.", err))
		}
	}
	// A completed decision must not run again if the same draft reappears. The push fails
	// if the queue grew or the network is down, so save what ran before trying it.
	var remaining, done []request
	for _, req := range list {
		if retry[req.Item] && !l.finished(req) {
			remaining = append(remaining, req)
		} else {
			done = append(done, req)
		}
	}
	l.Finished = done
	if err := d.saveLocal(*l); err != nil {
		return resurvey, append(failed, fmt.Sprintf("couldn't save the decisions this machine carried out: %v.", err))
	}
	if len(remaining) == 0 || len(done) > 0 {
		if sent, _ := d.pushRequests(ref, old, remaining); sent {
			l.Finished = nil
		}
	}
	return resurvey, failed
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

func canOffer(state machineState, item string) bool {
	return slices.Contains(state.Kept, item) && slices.ContainsFunc(state.Targets, func(t api.Target) bool {
		return slices.Contains(t.Offerable, item)
	})
}

// OfferAgain undoes KeepLocal for one file on one machine. Another machine carries it out
// at its next sync.
func (d *Hangar) OfferAgain(machine, item string) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	unavailable := fmt.Errorf("%s has no kept copy to review. Sync the machine and check its local files", item)
	if machine != d.id.ID {
		result, err := d.sendRequests(machine, request{Action: "offer", Item: item})
		if len(result.skipped) > 0 {
			return unavailable
		}
		return err
	}
	// A matching copy may have reached the library since this machine
	// last synced. In that case lifting Keep would leave nothing to review.
	if err := d.fetch(); err != nil {
		return fmt.Errorf("couldn't check the latest library. The copy stays local: %w", err)
	}
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	head, err := d.repo.Run("rev-parse", "--verify", originRef+"^{commit}")
	if err != nil {
		return err
	}
	if err := d.advance(head, &l); err != nil {
		return err
	}
	s, err := d.survey(&l)
	if err != nil {
		return err
	}
	if s.Unreadable {
		// The listed targets come from an older report, so they can't show what a review would offer.
		return errors.Join(fmt.Errorf("the library can't be read, so %s stays on this machine only. Repair the library, then try again", item), d.saveSurvey(&l, s))
	}
	if !canOffer(s.State, item) || !d.offerHere(item, &l) {
		return errors.Join(unavailable, d.saveSurvey(&l, s))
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
	var local []string
	for _, id := range ids {
		if item, ok := strings.CutPrefix(id, d.id.ID+":"); ok {
			local = append(local, item)
		}
	}
	// Refresh the list without running other queued decisions or auto mode.
	// Keep the original error even if we can't save the new report.
	failed := func(err error) error {
		if len(local) == 0 {
			return err
		}
		if s, surveyErr := d.survey(&l); surveyErr == nil {
			_ = d.saveSurvey(&l, s)
		}
		return err
	}
	var own *survey
	if len(versions) != 0 {
		base, err := d.repo.Run("rev-parse", "--verify", originRef+"^{commit}")
		if err != nil {
			return err
		}
		own, err = d.checkReview(&l, base, versions)
		if err != nil {
			return failed(err)
		}
	}
	sends := map[string][]request{}
	if err := d.decideEach(ids, action, versions, &l, sends, own); err != nil {
		return failed(err)
	}
	// Sending decisions to different machines isn't atomic. If one push
	// fails, name what already changed so the owner knows what to retry.
	var sent, newer []string
	partial := func(err error) error {
		if len(newer) > 0 {
			err = fmt.Errorf("Skipped newer copies of %s. %w", strings.Join(newer, ", "), err)
		}
		if len(sent) > 0 {
			err = fmt.Errorf("Already sent decisions for %s. %w", strings.Join(sent, ", "), err)
		}
		if len(local) > 0 {
			verb := "Discarded"
			if action == "keep-local" {
				verb = "Kept"
			}
			err = fmt.Errorf("%s %s on this machine. %w", verb, strings.Join(local, ", "), err)
		}
		return err
	}
	for _, machine := range slices.Sorted(maps.Keys(sends)) {
		result, err := d.sendRequests(machine, sends[machine]...)
		sent = append(sent, result.sent...)
		newer = append(newer, result.skipped...)
		if err != nil {
			if state, known := d.readState(machine); known && state.Name != "" {
				machine = state.Name
			}
			return partial(failed(fmt.Errorf("Decision for %s: %w", machine, err)))
		}
	}
	if _, err := d.sync(); err != nil {
		return partial(err)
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

// Check the selection against one survey per machine. No local file moves
// until every item passes. Discard checks the bytes again after backup.
func (d *Hangar) decideEach(ids []string, action string, versions map[string]string, l *local, sends map[string][]request, own *survey) error {
	var here []pendingItem
	var state machineState
	for _, id := range ids {
		machine, item, err := splitChangeID(id)
		if err != nil {
			return err
		}
		if machine != d.id.ID {
			if state.ID != machine {
				state, err = d.receiver(machine)
				if err != nil {
					return err
				}
			}
			p, waiting := findPending(state.Pending, item)
			if !waiting {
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
			req := request{Action: action, Item: item, Version: p.Version}
			if action == "discard" {
				selected := func(child string) bool {
					_, ok := slices.BinarySearch(ids, ChangeID(machine, child))
					return ok
				}
				if err := checkDiscardChildren(p, state.Pending, selected); err != nil {
					return err
				}
			}
			req.Review, err = d.requestReview(originRef, req, p)
			if err != nil {
				return err
			}
			sends[machine] = append(sends[machine], req)
			continue
		}
		if own == nil {
			s, err := d.survey(l)
			if err != nil {
				return err
			}
			own = &s
		}
		p, waiting := findPending(own.State.Pending, item)
		if !waiting {
			return staleChange("%s is no longer waiting on this machine", item)
		}
		if seen, _, _ := strings.Cut(versions[id], ":"); versions[id] != "" && seen != p.Version {
			return staleChange("%s changed after you opened it. Look at it again, then decide", item)
		}
		if err := decidable(p, action); err != nil {
			return err
		}
		here = append(here, p)
	}
	if len(here) == 0 {
		return nil
	}
	if action == "discard" {
		if err := checkDiscardBatch(here, own.State.Pending); err != nil {
			return err
		}
		if err := d.discardHere(here, l); err != nil {
			return err
		}
	} else {
		for _, p := range here {
			if err := d.keepHere(p, l); err != nil {
				return err
			}
		}
	}
	return d.saveLocal(*l)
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
	return d.acceptAll(ids, versions, false, "")
}

// AcceptSeparate takes an instructions file a machine has of its own, where the library
// assigns that tool a different one, and adds it to the library under its own name for
// the tools it was found on. The library's file and every other machine stay as they are.
func (d *Hangar) AcceptSeparate(ids []string, versions map[string]string) error {
	return d.acceptAll(ids, versions, true, "")
}

// Rebuild the preview after fetching the latest reports. A change in
// recipients matters even when neither the files nor the rules changed.
func (d *Hangar) checkReview(l *local, base string, versions map[string]string) (*survey, error) {
	// This machine can receive a copy even if every selected edit came from elsewhere.
	own, err := d.survey(l)
	if err != nil {
		return nil, err
	}
	page, err := d.overviewAt(base, &own)
	if err != nil {
		return nil, err
	}
	matched := 0
	for _, c := range page.Changes {
		expected, ok := versions[c.ID]
		if !ok {
			continue
		}
		if c.Request != nil {
			return nil, staleChange("%s already has a pending decision. Wait for its machine to sync", c.Item)
		}
		if c.Version != expected {
			name := c.Machine
			for _, m := range page.Machines {
				if m.ID == c.Machine {
					name = m.Name
					break
				}
			}
			return nil, staleChange("%s or its recipients changed on %s after you opened it. Look at it again, then decide", c.Item, name)
		}
		matched++
	}
	if matched != len(versions) {
		return nil, staleChange("the files or the tools that use them changed. Refresh and review the changes again")
	}
	return &own, nil
}

// AcceptAt ties a reviewed selection to the sharing rules that produced
// its preview. Recheck on every push attempt, even when the files match.
func (d *Hangar) AcceptAt(head string, ids []string, versions map[string]string, separate bool) error {
	if !fullCommit.MatchString(head) {
		return staleChange("refresh the dashboard and check who gets these files before accepting")
	}
	for _, id := range ids {
		if versions[id] == "" {
			return staleChange("refresh the changes and review the latest files before accepting")
		}
	}
	return d.acceptAll(ids, versions, separate, head)
}

func (d *Hangar) acceptAll(ids []string, versions map[string]string, separate bool, reviewed string) error {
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
	if len(picks) > 1 && items[manifest.File] {
		return fmt.Errorf("Accept %s on its own, then review who gets the other files. Nothing in this selection was accepted", manifest.File)
	}
	if err := d.accept(picks, Owner, separate, reviewed); err != nil {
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
func (d *Hangar) accept(picks []pick, by Actor, separate bool, reviewed string) error {
	l, err := d.loadLocal()
	if err != nil {
		return err
	}
	err = d.publish(&l, func(base string) (string, error) {
		if reviewed != "" && reviewed != base {
			if _, err := d.repo.Run("diff", "--quiet", "--no-ext-diff", "--no-textconv", reviewed, base, "--", manifest.File); err != nil {
				return "", staleChange("the library settings changed. Nothing was accepted. Refresh and check who gets each file")
			}
		}
		var own *survey
		if reviewed != "" {
			versions := make(map[string]string, len(picks))
			for _, pk := range picks {
				versions[ChangeID(pk.machine, pk.item)] = pk.version
			}
			var err error
			own, err = d.checkReview(&l, base, versions)
			if err != nil {
				return "", err
			}
		}
		head := base
		for _, pk := range picks {
			commit, err := d.acceptOne(&l, &own, base, head, pk, by, separate)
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
func (d *Hangar) acceptOne(l *local, own **survey, base, head string, pk pick, by Actor, separate bool) (string, error) {
	machine, item, version := pk.machine, pk.item, pk.version
	offered, rest, _ := strings.Cut(version, ":")
	library, _, _ := strings.Cut(rest, ":")
	var p pendingItem
	var source, from string
	var targets []api.Target
	var uploaded string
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
		if d.taken(machine, d.head(), base).offers[item+"@"+p.Version] {
			waiting = false
		}
	} else {
		state, _ := d.readState(machine)
		p, waiting = findPending(state.Pending, item)
		source, from, targets = d.rev(pendingRef(machine)), state.Name, state.Targets
		if source != "" && waiting && !p.Held {
			uploaded = d.itemVersion(source, item)
			p.restoreOfferMode(state.Version, uploaded)
		}
		// The library took this offer after the machine last reported.
		if d.taken(machine, state.Head, base).offers[item+"@"+p.Version] {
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
	case p.Origin == "found" && p.Version == "deleted":
		return "", staleChange("%s on %s has no file to accept. Check the path and sync that machine again", item, from)
	case version != "" && offered != p.Version:
		return "", staleChange("%s changed on %s after you opened it. Look at it again, then accept", item, from)
	case version != "" && d.itemVersion(base, item) != library:
		return "", staleChange("the library's copy of %s changed after you opened it, so the diff you read is out of date. Look at it again, then accept", item)
	}
	// The report and the upload are two refs. Copy only the content the report describes.
	if machine == d.id.ID {
		uploaded = d.itemVersion(source, item)
	}
	if uploaded != p.Version && (uploaded != "" || p.Version != "deleted") {
		return "", fmt.Errorf("%s's report and its upload of %s are out of step. Try again after its next sync", from, item)
	}
	if by == Auto {
		// The mode can have changed since this machine looked: fetched again, or on a retry.
		if m, _ := d.readManifest(base); m.Mode != manifest.ModeAuto {
			return "", fmt.Errorf("%s now needs a person: %w", item, errModeChanged)
		}
	}
	// The report can be older than the library, so ask the library itself.
	p.InLibrary = d.rev(head+":"+item) != ""
	kind, name := kindOf(item)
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
	// Older reports didn't include a digest. Preserve the same comparison
	// after acceptance so another machine's CRLF copy stays matched.
	if p.Origin == "found" && p.Comparison == "" && !p.Incomplete {
		p.Comparison = d.snapshotComparison(source, p)
	}
	if key, err := hex.DecodeString(p.Comparison); err != nil || len(key) != 32 {
		p.Comparison = ""
	}
	text := message(subject, map[string]string{
		"Kind": "accept", "Machine": machine, "Item": item, "By": string(by), "Took": item + "@" + p.Version,
		"Comparison": p.Comparison,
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
	names, err := d.repo.TreeNames(base, "--", "instructions/")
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
		if err := ix.put("instructions/"+name, content, strings.HasSuffix(p.Version, "+x")); err != nil {
			return err
		}
		return ix.put(manifest.File, m.Encode(), false)
	})
}

// autoAccept takes eligible edits after the quiet period. It reports why any was refused and
// the next time to check. It publishes the due edits together. When that fails, it tries them
// one by one, so an edit that is refused holds back no other and is reported with its own reason.
func (d *Hangar) autoAccept(s survey) (accepted bool, refused []string, recheck time.Time, err error) {
	var due []pick
	for _, p := range s.State.Pending {
		if p.Origin != "edit" || p.Held || p.Item == manifest.File {
			continue
		}
		passed := true
		for _, check := range p.Checks {
			passed = passed && check.OK
		}
		if !passed || p.stale {
			continue
		}
		if at := p.latest.Add(d.env.Quiet); d.env.Now().Before(at) {
			if recheck.IsZero() || at.Before(recheck) {
				recheck = at
			}
			continue
		}
		// Bound to the accepted version the edit was made on, so a newer one is never replaced.
		due = append(due, pick{d.id.ID, p.Item, offerVersion(p.Version, p.Base)})
	}
	if len(due) > 1 {
		err := d.accept(due, Auto, false, "")
		if err == nil || errors.Is(err, errApplying) {
			return err == nil, nil, recheck, err
		}
	}
	var unreachable error
	for _, pk := range due {
		// Once the repository can't be reached, the rest are refused for that too, because
		// each would wait for the same connection.
		err := unreachable
		if err == nil {
			err = d.accept([]pick{pk}, Auto, false, "")
		}
		if errors.Is(err, errUnreachable) {
			unreachable = err
		}
		var changed *StaleChangeError
		switch {
		case err == nil:
			accepted = true
		case errors.Is(err, errApplying):
			return accepted, refused, recheck, err
		case !errors.As(err, &changed) && !errors.Is(err, errMoved) && !errors.Is(err, errModeChanged):
			// The next sync settles those by itself. Anything else needs the owner. The other
			// machines read this, and Git's own message can hold what a local hook printed.
			var git *gitx.ExitError
			if errors.As(err, &git) {
				err = errors.New("Git couldn't update the repository. Accept it yourself to see why")
			}
			refused = append(refused, fmt.Sprintf("Auto mode couldn't accept %s: %v.", pk.item, err))
		}
	}
	return accepted, refused, recheck, nil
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
