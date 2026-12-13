package hangar

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/update"
)

// A CLI sync can run a different executable. Only the dashboard changes
// this pair, and it gets a new ID on every start.
type dashboardSession struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type liveUpdate struct {
	id       string
	original os.FileInfo
	client   *http.Client
	seen     map[string]bool
	waiting  map[string]updateReply
	lastPoll time.Time
}

type updateReply struct {
	version, ready, grant string
	expires               time.Time
}

func (d *Hangar) ListenForUpdates() {
	if !update.Stable(d.env.Version) || d.env.Exe == "" {
		return
	}
	file, err := update.Identity(d.env.Exe)
	if err != nil {
		log.Printf("can't check for updates: %v", err)
		return
	}
	if update.Replaced(d.env.Exe, d.env.Version, nil) {
		file = nil // replaced between process start and listening
	}
	d.live = &liveUpdate{id: rand.Text(), original: file, client: update.Client,
		seen: make(map[string]bool), waiting: make(map[string]updateReply)}
}

func (d *Hangar) Updated() bool {
	return d.live != nil && update.Replaced(d.env.Exe, d.env.Version, d.live.original)
}

// Unlike the file decision queue, this exchange never uses fetched refs.
// An invitation alone grants nothing. Only the live process that answered
// has the matching response, and only the owner can confirm that list.
const liveRoot = "refs/hangar-live/"

func updateRef(id string) string        { return liveRoot + "ask/" + id + "/" }
func readyRef(run string) string        { return liveRoot + "ready/" + run + "/" }
func grantRef(run, proof string) string { return liveRoot + "go/" + run + "/" + proof }
func validToken(id string) bool {
	return len(id) >= 26 && len(id) <= 64 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789") == ""
}

func (d *Hangar) liveRefs(ctx context.Context, patterns ...string) (map[string]string, error) {
	raw, err := d.repo.RunWith(gitx.Cmd{Context: ctx}, append([]string{"ls-remote", "--refs", "origin"}, patterns...)...)
	refs := map[string]string{}
	for line := range strings.SplitSeq(raw, "\n") {
		if hash, ref, ok := strings.Cut(line, "\t"); ok {
			refs[ref] = hash
		}
	}
	return refs, err
}

func (d *Hangar) pushLive(ctx context.Context, refs []string, remove bool) error {
	if len(refs) == 0 {
		return nil
	}
	args := []string{"push", "--quiet", "origin"}
	src := originRef
	if remove {
		src = ""
	}
	for _, ref := range refs {
		args = append(args, src+":"+ref)
	}
	_, err := d.repo.RunWith(gitx.Cmd{Context: ctx}, args...)
	return err
}

func (d *Hangar) withdraw(refs []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := d.pushLive(ctx, refs, true); err != nil {
		return fmt.Errorf("couldn't clear temporary update refs: %w", err)
	}
	return nil
}

// The repository poll owns the replies. Keep looking for new invitations
// and file changes while the owner is deciding, even if a sender went away.
func (d *Hangar) WaitingForUpdate() bool { return d.live != nil && len(d.live.waiting) != 0 }

func (d *Hangar) StopUpdates() {
	if d.WaitingForUpdate() {
		d.checkUpdate(context.Background(), "")
	}
}

func (d *Hangar) checkUpdate(ctx context.Context, refs string) string {
	var normal []string
	live := make(map[string]bool)
	for line := range strings.SplitSeq(refs, "\n") {
		_, ref, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(ref, liveRoot) {
			live[ref] = true
		} else {
			normal = append(normal, line)
		}
	}
	u := d.live
	now := time.Now().UTC()
	var remove, add []string
	for invite, reply := range u.waiting {
		// A laptop can suspend without a failed network call.
		if live[invite] && now.Before(reply.expires) && now.Sub(u.lastPoll) < 15*time.Second {
			if !live[reply.grant] {
				continue
			}
			if err := d.receiveUpdate(ctx, reply.version, reply.grant); err != nil && ctx.Err() == nil {
				log.Printf("couldn't update to %s: %v. Run hangar update to retry", reply.version, err)
			}
		}
		remove = append(remove, reply.ready)
		delete(u.waiting, invite)
	}
	if len(remove) != 0 {
		if err := d.withdraw(remove); err != nil {
			log.Print(err)
		}
	}
	for ref := range live {
		invite, ok := strings.CutPrefix(ref, updateRef(d.MachineID()))
		if !ok {
			continue
		}
		run, version, _ := strings.Cut(invite, "/")
		if !validToken(run) || !update.Newer(version, d.env.Version) || u.seen[run] {
			continue
		}
		u.seen[run] = true
		proof := rand.Text()
		ready := readyRef(run) + d.MachineID() + "/" + u.id + "/" + proof
		u.waiting[ref] = updateReply{version, ready, grantRef(run, proof), now.Add(3 * time.Minute)}
		add = append(add, ready)
	}
	u.lastPoll = now
	if err := d.pushLive(ctx, add, false); err != nil {
		log.Printf("couldn't answer update request: %v", err)
		// Git can publish some replies even when the push fails.
		if published, err := d.liveRefs(ctx, add...); err == nil {
			for ref, reply := range u.waiting {
				if slices.Contains(add, reply.ready) && published[reply.ready] == "" {
					delete(u.waiting, ref)
				}
			}
		}
	}
	return strings.Join(normal, "\n")
}

func (d *Hangar) receiveUpdate(ctx context.Context, version, grant string) error {
	r, err := update.Latest(ctx, d.live.client)
	if err != nil {
		return err
	}
	if r.Version != version {
		return errors.New("the requested version isn't the latest stable release")
	}
	return install(ctx, d.env, d, d.live.original, r, d.live.client, grant)
}

func install(ctx context.Context, env Env, d *Hangar, original os.FileInfo, r update.Release, client *http.Client, grant string) error {
	staged, err := r.Stage(ctx, client, env.Exe)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	if d != nil {
		release, err := waitForLock(ctx, env.lockPath(), d.CheckSetup)
		if err != nil {
			return err
		}
		defer release()
	}
	dir := update.Dir(env.Exe)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	release, err := waitForLock(ctx, filepath.Join(dir, "lock"), nil)
	if err != nil {
		return err
	}
	defer release()
	return r.Install(env.Exe, staged, original, func() error {
		// The swap is the commit point. A disconnect or cancellation before
		// this final check leaves the original executable in place.
		if grant != "" {
			refs, err := d.liveRefs(ctx, grant)
			if err != nil || refs[grant] == "" {
				return errors.New("the update request is no longer active")
			}
		}
		return ctx.Err()
	})
}

func Update(ctx context.Context, env Env, all bool, out io.Writer, confirm func(string) error) error {
	d, err := Open(env)
	if err != nil && (all || !errors.Is(err, ErrNotSetUp)) {
		return err
	}
	if !all && !update.Stable(env.Version) {
		return errors.New("this is a development build. Rebuild it from source or install a release")
	}
	file, localErr := update.Identity(env.Exe)
	r, assetErr := update.Latest(ctx, update.Client)
	if r.Version == "" {
		return assetErr
	}
	preflight := errors.Join(assetErr, localErr)
	local := func() error {
		switch {
		case !update.Stable(env.Version):
			fmt.Fprintln(out, "This is a development build. Rebuild it from source or install a release.")
		case !update.Newer(r.Version, env.Version):
			fmt.Fprintf(out, "This machine is up to date (%s).\n", env.Version)
		case preflight != nil:
			return preflight
		default:
			if err := install(ctx, env, d, file, r, update.Client, ""); err != nil {
				return fmt.Errorf("couldn't update %s: %w", env.Exe, err)
			}
			fmt.Fprintf(out, "Updated this machine from %s to %s.\n", env.Version, r.Version)
		}
		return nil
	}
	if !all {
		return local()
	}
	includeLocal := update.Newer(r.Version, env.Version)
	if includeLocal && preflight != nil {
		fmt.Fprintf(out, "Skipping this machine. %v\n", preflight)
		includeLocal = false
	}
	return d.updateAll(ctx, r.Version, out, func(peers string) error {
		if includeLocal {
			peers = d.Name() + ", " + peers
		}
		return confirm(fmt.Sprintf("Install Agent Hangar %s on %s?", r.Version, peers))
	}, local)
}

func (d *Hangar) updateReports(ctx context.Context) ([]machineState, error) {
	release, err := waitForLock(ctx, d.env.lockPath(), d.CheckSetup)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := d.fetchContext(ctx); err != nil {
		return nil, err
	}
	states, _, err := d.statesContext(ctx)
	return states, err
}

// A crashed dashboard can leave its reply behind. Count only the session
// in the latest machine report, including when a restart overlaps the prompt.
func (d *Hangar) responders(ctx context.Context, run string, eligible map[string]machineState, replies map[string]string) (map[string]machineState, []string, error) {
	proofs := map[string]string{}
	for ref := range replies {
		key, proof := path.Split(ref)
		if strings.HasPrefix(key, readyRef(run)) && validToken(proof) {
			proofs[key] = proof
		}
	}
	if len(proofs) == 0 {
		return nil, nil, nil
	}
	states, err := d.updateReports(ctx)
	if err != nil {
		return nil, nil, err
	}
	pending := map[string]machineState{}
	var grants []string
	for _, m := range states {
		before, ok := eligible[m.ID]
		if !ok || before.Name != m.Name || m.Session == nil {
			continue
		}
		if proof := proofs[readyRef(run)+m.ID+"/"+m.Session.ID+"/"]; proof != "" {
			pending[m.ID] = m
			grants = append(grants, grantRef(run, proof))
		}
	}
	return pending, grants, nil
}

func (d *Hangar) updateAll(ctx context.Context, version string, out io.Writer, confirm func(string) error, local func() error) (err error) {
	states, err := d.updateReports(ctx)
	if err != nil {
		return err
	}
	run := rand.Text()
	eligible := map[string]machineState{}
	var refs []string
	for _, m := range states {
		switch {
		case m.ID == d.id.ID:
			continue
		case m.Session == nil || !validToken(m.Session.ID) || !update.Stable(m.Session.Version):
			fmt.Fprintf(out, "Skipped %s. Start a release that supports updates there.\n", m.Name)
		case !update.Newer(version, m.Session.Version):
			fmt.Fprintf(out, "%s is up to date (%s).\n", m.Name, m.Session.Version)
		default:
			eligible[m.ID] = m
			refs = append(refs, updateRef(m.ID)+run+"/"+version)
		}
	}
	if len(eligible) == 0 {
		return local()
	}
	fmt.Fprintln(out, "Checking which machines are online. This takes up to 70 seconds.")
	defer func() { err = errors.Join(err, d.withdraw(refs)) }()
	discover, stop := context.WithTimeout(ctx, 70*time.Second)
	defer stop()
	if err := d.pushLive(discover, refs, false); err != nil {
		return err
	}
	var pending map[string]machineState
	var last map[string]string
	for len(pending) < len(eligible) && discover.Err() == nil {
		select {
		case <-discover.Done():
			continue
		case <-time.After(2 * time.Second):
		}
		// A restart can change the report without removing an old reply.
		replies, problem := d.liveRefs(discover, readyRef(run)+"*", stateRef("*"))
		if problem != nil || maps.Equal(replies, last) {
			continue
		}
		if current, _, err := d.responders(discover, run, eligible, replies); err == nil {
			last, pending = replies, current
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var names []string
	for _, m := range states {
		if _, ok := pending[m.ID]; ok {
			names = append(names, m.Name)
		} else if _, ok := eligible[m.ID]; ok {
			fmt.Fprintf(out, "Skipped %s. It didn't answer. Run hangar update --all again when it's online.\n", m.Name)
		}
	}
	if len(pending) == 0 {
		return local()
	}
	question := strings.Join(names, ", ")
	answer := make(chan error, 1)
	go func() { answer <- confirm(question) }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Minute):
		return errors.New("no confirmation within a minute. Run hangar update --all again when you're ready")
	case err := <-answer:
		if err != nil {
			return err
		}
	}
	replies, err := d.liveRefs(ctx, readyRef(run)+"*")
	if err != nil {
		return err
	}
	current, grants, err := d.responders(ctx, run, pending, replies)
	if err != nil {
		return err
	}
	for id, m := range pending {
		if _, ok := current[id]; !ok {
			fmt.Fprintf(out, "Skipped %s. Its dashboard stopped answering. Run hangar update --all again when it's online.\n", m.Name)
		}
	}
	refs = append(refs, grants...)
	if err := d.pushLive(ctx, grants, false); err != nil {
		return err
	}
	localErr := local()
	return errors.Join(localErr, d.confirmUpdates(ctx, version, current, out))
}

func (d *Hangar) confirmUpdates(ctx context.Context, version string, pending map[string]machineState, out io.Writer) error {
	window, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var problem error
	for len(pending) > 0 {
		select {
		case <-window.Done():
			for _, m := range pending {
				fmt.Fprintf(out, "No confirmation from %s. Check hangar version there and run hangar update to retry.\n", m.Name)
			}
			return errors.Join(ctx.Err(), problem)
		case <-time.After(5 * time.Second):
		}
		var states []machineState
		states, problem = d.updateReports(window)
		if problem != nil {
			continue
		}
		for _, m := range states {
			old, ok := pending[m.ID]
			if !ok || m.Session == nil || m.Session.ID == old.Session.ID {
				continue
			}
			if m.Session.Version == version || update.Newer(m.Session.Version, version) {
				fmt.Fprintf(out, "Updated %s to %s.\n", m.Name, m.Session.Version)
				delete(pending, m.ID)
			}
		}
	}
	return nil
}
