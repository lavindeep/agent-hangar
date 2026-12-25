// Package hangar is the whole of what one machine does: it keeps a clone of the library,
// links it into the agent tools, notices edits, and carries the owner's decisions out.
// The command line and the dashboard are two callers of the same few methods.
package hangar

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
)

// Env is everything Agent Hangar takes from the machine it runs on. Tests build one per fake machine.
type Env struct {
	// Home is the user's home folder, where the agent tools keep their config.
	Home string
	// Dir is Agent Hangar's own folder: this machine's identity, the library clone and backups.
	Dir     string
	Host    string
	OS      string
	Version string
	// Exe is the hangar binary the tools' hooks should run. Empty installs no hooks.
	Exe string
	Now func() time.Time
	// Quiet is how long an edit must sit untouched before auto mode accepts it.
	Quiet time.Duration
}

// DefaultEnv describes the real machine. HANGAR_DIR moves Agent Hangar's own folder.
func DefaultEnv(version string) (Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Env{}, fmt.Errorf("couldn't find your home folder: %w", err)
	}
	dir := os.Getenv("HANGAR_DIR")
	if dir == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return Env{}, fmt.Errorf("couldn't find your config folder: %w", err)
		}
		dir = filepath.Join(config, "agent-hangar")
	}
	host, _ := os.Hostname()
	exe, _ := os.Executable()
	return Env{
		Home: home, Dir: dir, Host: host, OS: runtime.GOOS, Version: version,
		Exe: resolvedPath(exe), Now: time.Now, Quiet: 30 * time.Second,
	}, nil
}

// identity is machine.json: who this machine is. The id never changes, so renaming the
// machine or reusing its hostname elsewhere doesn't move anything assigned to it.
type identity struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Repo      string    `json:"repo"`
	CreatedAt time.Time `json:"createdAt"`
}

// extraTarget is a second install of a tool, added by its config folder.
type extraTarget struct {
	Tool string `json:"tool"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

type noticed struct {
	At   time.Time `json:"at"`
	Base string    `json:"base"`
	// Version is the change's content when this machine last saw it change, at VersionAt.
	// Auto mode's quiet period runs from then.
	Version   string    `json:"version,omitempty"`
	VersionAt time.Time `json:"versionAt"`
	// Origin is the change's origin at that version. A take of an edit's version is a take
	// of the clone's copy. A take of a found file is not.
	Origin string `json:"origin,omitempty"`
}

// local is local.json: what this machine remembers between runs. None of it is shared.
type local struct {
	Targets []extraTarget `json:"targets,omitempty"`
	// KeepLocal lists library paths this machine keeps its own version of.
	KeepLocal []string `json:"keepLocal,omitempty"`
	// KeptOn lists the targets whose copy of a kept item was kept. A different copy in
	// another target is still offered. An item missing here is kept on every target.
	KeptOn map[string][]string `json:"keptOn,omitempty"`
	// Consumed maps a file this machine has of its own to the version the library took,
	// for a file the library no longer has. That version isn't offered again.
	Consumed map[string]string `json:"consumed,omitempty"`
	// Finished lists decisions from other machines that ran here and may still be queued.
	Finished []request `json:"finished,omitempty"`
	// TakenFrom is the last commit Consumed covers, set while the library can't be read.
	// Reports made meanwhile name newer commits.
	TakenFrom string `json:"takenFrom,omitempty"`
	// Seen is when each waiting change was first noticed, and what the accepted version of
	// its item was then.
	Seen      map[string]noticed `json:"seen,omitempty"`
	CheckedAt *time.Time         `json:"checkedAt,omitempty"`
	// FetchBegan is when the fetch behind CheckedAt began. A session that started before then
	// can use that sync's result.
	FetchBegan *time.Time `json:"fetchBegan,omitempty"`
	// RemoteDigest is what the remote's refs looked like at the last fetch.
	RemoteDigest string `json:"remoteDigest,omitempty"`
	// ReportedAt is the seenAt of the last state this machine pushed, and ReportDigest
	// identifies what that state said.
	ReportedAt   time.Time         `json:"reportedAt,omitempty"`
	ReportDigest string            `json:"reportDigest,omitempty"`
	Session      *dashboardSession `json:"session,omitempty"`
	// TidiedAt is when this machine last tried to pack its clone's leftover objects.
	TidiedAt time.Time `json:"tidiedAt,omitzero"`
}

type Hangar struct {
	env    Env
	id     identity
	repo   gitx.Repo
	placer place.Placer
	live   *liveUpdate
	// network ends a session start's fetches and pushes in time. It is nil otherwise, and no
	// step that moves files uses it.
	network context.Context
}

var ErrNotSetUp = errors.New("Agent Hangar isn't set up on this machine. Run: hangar init <address>, with your library's address. To start a new library, run hangar init alone with the GitHub CLI signed in")

func (e Env) libraryDir() string   { return filepath.Join(e.Dir, "library") }
func (e Env) identityPath() string { return filepath.Join(e.Dir, "machine.json") }
func (e Env) lockPath() string     { return filepath.Join(e.Dir, "hangar.lock") }

// Open loads this machine's identity and library clone.
func Open(env Env) (*Hangar, error) {
	id, err := env.readIdentity()
	if err != nil {
		return nil, err
	}
	return newHangar(env, id), nil
}

func (e Env) readIdentity() (identity, error) {
	var id identity
	if err := readJSON(e.identityPath(), &id); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return identity{}, ErrNotSetUp
		}
		return identity{}, fmt.Errorf("couldn't read %s: %w", e.identityPath(), err)
	}
	if id.ID == "" {
		return identity{}, fmt.Errorf("%s has no machine ID. Restore the file and try again", e.identityPath())
	}
	return id, nil
}

func resolvedPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func newHangar(env Env, id identity) *Hangar {
	library := resolvedPath(env.libraryDir())
	return &Hangar{
		env:    env,
		id:     id,
		repo:   gitx.Repo{Dir: library},
		placer: place.Placer{Home: env.Home, Library: library, Backup: filepath.Join(env.Dir, "backup.zip")},
	}
}

func (d *Hangar) MachineID() string { return d.id.ID }
func (d *Hangar) Name() string      { return d.id.Name }

// Folder is this machine's copy of the library, the folder the tools' links point into.
func (d *Hangar) Folder() string { return d.repo.Dir }

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return ReplaceJSON(path, value)
}

// ReplaceJSON publishes a complete state or config file to concurrent readers.
// The caller holds the writer lock and supplies an existing directory.
func ReplaceJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, append(data, '\n'), 0o600); err != nil {
		return err
	}
	// Windows refuses to replace a file another reader has open, such as the dashboard
	// reading state.json. The reader lets go within milliseconds.
	for try := 0; ; try++ {
		err := os.Rename(temporary, path)
		if err == nil || runtime.GOOS != "windows" || try == 20 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// A decision needs the record of the edits this machine saw before the last sync.
func (d *Hangar) loadLocal() (local, error) {
	l, err := d.checkedLocal()
	if err != nil {
		return local{}, err
	}
	d.recall(&l)
	return l, nil
}

// Only the background checks can use an empty record when the file is unreadable.
func (d *Hangar) readLocal() local {
	l, _ := d.checkedLocal()
	return l
}

// The first sync writes local.json before state.json. Once a report exists, a missing
// file could mean we'd forget an added tool folder and leave its links behind.
func (d *Hangar) checkedLocal() (local, error) {
	path := filepath.Join(d.env.Dir, "local.json")
	var l *local
	err := readJSON(path, &l)
	if errors.Is(err, fs.ErrNotExist) {
		if _, statErr := os.Stat(d.statePath()); errors.Is(statErr, fs.ErrNotExist) {
			l, err = &local{}, nil
		}
	}
	if err == nil && l == nil {
		err = errors.New("expected a JSON object")
	}
	if err != nil {
		return local{}, fmt.Errorf("couldn't read %s: %w. It lists the tool folders you added. Repair or restore the file, then try again", path, err)
	}
	if l.Seen == nil {
		l.Seen = map[string]noticed{}
	}
	return *l, nil
}

func (d *Hangar) saveLocal(l local) error {
	return writeJSON(filepath.Join(d.env.Dir, "local.json"), l)
}

const idAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func newMachineID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	out := make([]byte, len(raw))
	for index, value := range raw {
		out[index] = idAlphabet[int(value)%len(idAlphabet)]
	}
	return "m_" + string(out)
}

// shortHost is the hostname before its first dot, in lower case.
func shortHost(host string) string {
	name, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(host)), ".")
	if name == "" {
		return "machine"
	}
	return name
}

var errLockHeld = errors.New("another run holds the lock")

// WithSetupLock holds the same lock as sync without running checkout recovery.
// Tests use it to exercise the CLI and dashboard during a stalled sync.
func (d *Hangar) WithSetupLock(change func() error) error {
	release, err := waitForLock(context.Background(), d.env.lockPath(), d.CheckSetup)
	if err != nil {
		return err
	}
	defer release()
	return change()
}

func (d *Hangar) lock() (func(), error) {
	return d.lockContext(context.Background(), false)
}

func (d *Hangar) lockContext(ctx context.Context, keepOriginals bool) (func(), error) {
	release, err := waitForLock(ctx, d.env.lockPath(), d.CheckSetup)
	if err != nil {
		return nil, err
	}
	// Resume only after verifying that the checkout still belongs to us.
	if !keepOriginals {
		if err := d.settleDiscards(); err != nil {
			release()
			return nil, fmt.Errorf("couldn't check the previous discard: %w", err)
		}
	}
	if err := d.releaseDiscardLock(); err != nil {
		release()
		return nil, fmt.Errorf("couldn't release the previous discard's lock: %w", err)
	}
	if err := d.resumeMove(keepOriginals); err != nil {
		release()
		return nil, fmt.Errorf("couldn't finish the previous sync: %w", err)
	}
	return release, nil
}

// LockService serializes service and sharing commands independently of sync.
// Uninstall needs both locks, and takes the setup lock first.
func (d *Hangar) LockService() (func(), error) {
	return waitForLock(context.Background(), filepath.Join(d.env.Dir, "service.lock"), d.CheckSetup)
}

// CheckSetup lets the dashboard check its identity without waiting for a writer.
// Writers still need to check under the lock.
func (d *Hangar) CheckSetup() error {
	id, err := d.env.readIdentity()
	if err != nil {
		return err
	}
	if id.ID != d.id.ID {
		return errors.New("this machine was set up again. Restart Agent Hangar to use the new setup")
	}
	return nil
}

// Check the identity while waiting and again under the lock, since another run
// may have removed or replaced the setup.
func waitForLock(ctx context.Context, path string, check func() error) (func(), error) {
	deadline := time.Now().Add(45 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		release, err := TryLockFile(path)
		if err != nil {
			return nil, err
		}
		if check != nil {
			if err := check(); err != nil {
				if release != nil {
					release()
				}
				return nil, err
			}
		}
		if release != nil {
			return release, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("another Agent Hangar run on this machine is still working. Try again in a minute")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// TryLockFile returns a nil release function and no error when another run holds the lock.
// Keep the file in place so every run locks the same file, even after a crash.
func TryLockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		file.Close()
		if errors.Is(err, errLockHeld) {
			return nil, nil
		}
		return nil, fmt.Errorf("couldn't lock %s: %w", path, err)
	}
	return func() { file.Close() }, nil
}
