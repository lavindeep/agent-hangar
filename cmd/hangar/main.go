// Command hangar keeps one person's agent setup the same on every machine they own.
package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/hook"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/server"
	"github.com/lavindeep/agent-hangar/internal/service"
	"github.com/lavindeep/agent-hangar/internal/tools"
	"github.com/lavindeep/agent-hangar/internal/update"
	"github.com/lavindeep/agent-hangar/internal/web"
)

var version = "0.1.0-dev"

const usage = `Agent Hangar keeps your agent setup the same on every machine you own.

Set up
  hangar init [address]       Start a library in an empty private repository, or
                              join one. With no address, uses
                              agent-hangar-library on the account gh is signed
                              in to, and creates it if it isn't there.
                              --name <name> names this machine.
                              --no-service skips the background program.
                              Run hangar serve to start it in this terminal.
  hangar target add <tool> <folder> [name]
                              Add another install of Claude Code, Codex or
                              Antigravity. Use claude, codex or antigravity.
  hangar service install      Run Agent Hangar in the background and at login.
                              hangar init does this unless you use --no-service.

Every day
  hangar open                 Open the running dashboard. Over SSH, show how
                              to reach it from your computer.
                              Start it with hangar serve if needed.
  hangar status               Show each machine's last report.
  hangar changes              List changes from the last sync. Use a number
                              or a unique path, as in hangar diff 1.
  hangar diff <change>        Show what accepting a change would do.
  hangar accept <change>...   Put changes into the library.
                              Needs a person at a terminal.
  hangar discard <change>...  Undo changes.
                              The content is saved to a backup first.
  hangar keep <change>...     Keep a machine's own file only in the tools
                              that already have that copy.
  hangar history              List accepted changes.
  hangar rollback <commit>    Undo one accepted change.
                              Needs a person at a terminal.
  hangar import <link>        Copy a skill from a git repository.
                              It waits for your review.
  hangar mode [review|auto]   Show or switch the mode.
                              Switching needs a person at a terminal.

Other
  hangar sync                 Sync this machine now.
  hangar serve [--port <port>]
                              Run the background program in this terminal.
                              Leave it open and run hangar open in another.
                              Use --port 0 to let the system pick a free port.
  hangar share                Put the dashboard on your tailnet with Tailscale,
                              and print its address and a code that pairs one
                              device. --https <port> uses another port when
                              Tailscale serves something already. --off stops
                              sharing and unpairs every device.
                              Needs a person at a terminal.
  hangar pair                 Print a code that pairs one more device.
                              Needs a person at a terminal.
  hangar devices              List the paired devices.
  hangar unpair <device>      Take a device's access away.
                              Needs a person at a terminal.
  hangar service uninstall    Stop running in the background.
                              hangar service install starts it again.
  hangar uninstall            Take Agent Hangar off this machine. Each tool
                              keeps its files.
                              Needs a person at a terminal.
  hangar update [--all]       Install the latest release on this machine.
                              --all asks you to confirm the other online machines.
                              Run it again to include machines that were offline.
                              Needs a person at a terminal.
  hangar version              Print the version.
  hangar help [command]       Show all commands or help for one.
`

func commandHelp(command string) string {
	switch command {
	case "join":
		command = "init"
	case "--version":
		command = "version"
	case "--help", "-h":
		command = "help"
	case "hook":
		return "  hangar hook session-start|guard --tool <tool>\n"
	}
	var help strings.Builder
	include := false
	for line := range strings.Lines(usage) {
		if !strings.HasPrefix(line, "    ") {
			fields := strings.Fields(line)
			include = len(fields) > 1 && fields[0] == "hangar" && fields[1] == command
		}
		if include {
			help.WriteString(line)
		}
	}
	return help.String()
}

type config struct {
	Port  int     `json:"port"`
	Share *shared `json:"share,omitempty"`
}

func configPath(env hangar.Env) string { return filepath.Join(env.Dir, "config.json") }

func loadConfig(env hangar.Env) config {
	c, _ := readConfig(env)
	return c
}

// readConfig is loadConfig that also says when config.json is there but can't be read whole.
func readConfig(env hangar.Env) (config, error) {
	c := config{}
	data, err := os.ReadFile(configPath(env))
	if err == nil {
		err = json.Unmarshal(data, &c)
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if c.Port == 0 {
		c.Port = 4747
	}
	if err != nil {
		return c, fmt.Errorf("Agent Hangar couldn't read %s: %w. Fix the file, then try again", configPath(env), err)
	}
	return c, nil
}

// updateConfig changes config.json while it holds config.lock, so a change one program makes,
// such as hangar unpair, isn't lost to another, such as a device pairing at the same moment.
// When config.json can't be read or change fails, nothing is saved.
func updateConfig(env hangar.Env, change func(*config) error) error {
	unlock, err := lockConfig(env)
	if err != nil {
		return err
	}
	defer unlock()
	c, err := readConfig(env)
	if err != nil {
		return err
	}
	if err := change(&c); err != nil {
		return err
	}
	return saveConfig(env, c)
}

func lockPath(env hangar.Env) string { return filepath.Join(env.Dir, "config.lock") }

// Keep the OS lock on a separate file. Older versions remove config.lock after
// ten seconds, even if the writer is still running.
func lockConfig(env hangar.Env) (func(), error) {
	guard := filepath.Join(env.Dir, "config.guard")
	path := lockPath(env)
	deadline := time.Now().Add(5 * time.Second)
	for ; time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		release, err := hangar.TryLockFile(guard)
		if err != nil {
			return nil, err
		}
		if release == nil {
			continue
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			file.Close()
			return func() {
				os.Remove(path)
				release()
			}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			release()
			return nil, err
		}
		// Only an older version or a crashed writer can have left this marker.
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > 10*time.Second {
			os.Remove(path)
		}
		release()
	}
	return nil, errors.New("another Agent Hangar run on this machine is changing its settings. Try again in a moment")
}

// The list and dashboard port can be written during sync. Uninstall holds
// the config lock until it has removed the setup's identity.
func writeSetupFile(env hangar.Env, d *hangar.Hangar, path string, data []byte) error {
	unlock, err := lockConfig(env)
	if err != nil {
		return err
	}
	defer unlock()
	if err := d.CheckSetup(); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// saveConfig replaces config.json whole, because the background program reads it on every
// request from another device.
func saveConfig(env hangar.Env, c config) error {
	data, _ := json.MarshalIndent(c, "", "  ")
	temporary := configPath(env) + ".tmp"
	if err := os.WriteFile(temporary, append(data, '\n'), 0o600); err != nil {
		return err
	}
	// Windows refuses to replace a file a reader has open. The reader lets go within milliseconds.
	for try := 0; ; try++ {
		err := os.Rename(temporary, configPath(env))
		if err == nil || runtime.GOOS != "windows" || try == 20 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// newServer is the background program, reading and saving pairings in config.json.
func newServer(env hangar.Env, d *hangar.Hangar, assets fs.FS) *server.Server {
	return server.New(d, assets, func() *server.Pairing {
		if share := loadConfig(env).Share; share != nil {
			return &share.Pairing
		}
		return nil
	}, func(change func(*server.Pairing) error) error {
		return changePairing(env, d, change)
	})
}

// Cleanup takes config.lock too, so revocation needn't wait for a network sync.
func changePairing(env hangar.Env, d *hangar.Hangar, change func(*server.Pairing) error) error {
	return updateConfig(env, func(c *config) error {
		if err := d.CheckSetup(); err != nil {
			return err
		}
		if c.Share == nil {
			return errNotShared
		}
		return change(&c.Share.Pairing)
	})
}

var errNotShared = errors.New("the dashboard isn't shared from this machine. To share it, run: hangar share")

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hangar: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string) error {
	help := len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h")
	if help {
		args = args[1:]
		if len(args) > 1 {
			return errors.New("use: hangar help [command]")
		}
	}
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	command, rest := args[0], args[1:]
	topic := commandHelp(command)
	if topic == "" {
		return fmt.Errorf("%q isn't a hangar command. Run hangar help", command)
	}
	options := rest
	if end := slices.Index(rest, "--"); end >= 0 {
		options = rest[:end]
	}
	if help || slices.Contains(options, "--help") || slices.Contains(options, "-h") {
		fmt.Print(topic)
		return nil
	}
	switch command {
	case "version", "--version", "open", "status", "changes", "history", "devices", "sync":
		if len(rest) != 0 {
			return fmt.Errorf("hangar %s takes no arguments. Run hangar help %s", command, command)
		}
	}
	env, err := hangar.DefaultEnv(version)
	if err != nil {
		return err
	}
	switch command {
	case "version", "--version":
		fmt.Println("hangar " + version)
		return nil
	case "update":
		if len(rest) > 1 || len(rest) == 1 && rest[0] != "--all" {
			return errors.New("use: hangar update [--all]")
		}
		if err := ownerOnly("updating Agent Hangar"); err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return hangar.Update(ctx, env, len(rest) == 1, os.Stdout, func(question string) error {
			return confirm("update", question)
		})
	case "init", "join":
		return initMachine(env, rest)
	case "hook":
		return runHook(env, rest)
	}
	d, err := hangar.Open(env)
	if err != nil {
		return err
	}
	switch command {
	case "sync", "status", "changes", "diff", "accept", "discard", "keep", "history", "rollback", "mode", "import", "target", "serve":
		if err := gitx.CheckVersion(); err != nil {
			return err
		}
	}
	var reportView api.Overview
	switch command {
	case "status", "changes":
		reportView, err = d.ReadOverview()
		// A failed first upload can leave only the numbered list as evidence of a local report.
		if err == nil && !hasLocalReport(reportView) {
			for _, row := range listedRows(env) {
				if strings.HasPrefix(row.ID, hangar.ChangeID(reportView.Self, "")) {
					return errors.New(syncWarning(reportView))
				}
			}
		}
	case "history":
		reportView.History, err = d.ReadHistory()
	}
	if err != nil {
		return fmt.Errorf("couldn't read the library in %s: %w", d.Folder(), err)
	}
	switch command {
	case "sync":
		report, err := d.Sync()
		if err != nil {
			return err
		}
		printReport(report)
		if report.UploadFailed {
			return errors.New("this machine saved its report locally. Other machines may still see an older report. Check your write access to the repository, then run hangar sync again")
		}
		if !report.Online {
			return errors.New("check the connection and your access to the repository, then run hangar sync again")
		}
		if len(report.Problems) > 0 {
			return errors.New("fix the problems above, then run hangar sync again")
		}
		return nil
	case "status":
		return status(reportView, d.Folder())
	case "changes":
		return changes(env, d, reportView)
	case "diff":
		if len(rest) != 1 {
			return errors.New("give one change. Run hangar changes to list them")
		}
		ids, listedVersions, err := resolveAll(env, d.Overview(), rest)
		if err != nil {
			return err
		}
		diff, version, err := d.Offered(ids[0])
		if err != nil {
			return err
		}
		if err := sameAsListed(rest[0], listedVersions[ids[0]], version); err != nil {
			return err
		}
		printSides(os.Stdout, d, ids[0])
		printDiff(os.Stdout, diff)
		return nil
	case "accept":
		overview := d.Overview()
		ids, listedVersions, err := resolveAll(env, overview, rest)
		if err != nil {
			return err
		}
		if err := ownerOnly("accept"); err != nil {
			return err
		}
		delivery := make(map[string]string, len(ids))
		for _, change := range overview.Changes {
			if !slices.Contains(ids, change.ID) {
				continue
			}
			if change.Request != nil {
				return fmt.Errorf("%s already has a pending decision. Wait for its machine to sync", change.Item)
			}
			delivery[change.ID] = deliveryNote(overview, change)
		}
		// The accept lands on what these diffs show, or is refused.
		versions := map[string]string{}
		for index, id := range ids {
			diff, version, err := d.Offered(id)
			if err != nil {
				return err
			}
			if err := sameAsListed(rest[index], listedVersions[id], version); err != nil {
				return err
			}
			versions[id] = listedVersions[id]
			fmt.Fprintf(os.Stderr, "\n%s\n", id)
			printSides(os.Stderr, d, id)
			printDiff(os.Stderr, diff)
			fmt.Fprintln(os.Stderr, "  "+delivery[id])
		}
		if len(overview.History) == 0 {
			return errors.New("couldn't read the current library. Run hangar sync and review the changes again")
		}
		if err := confirm("accept", fmt.Sprintf("Accept %s into the library?", plural(len(ids), "this change", "these %d changes"))); err != nil {
			return err
		}
		if err := d.AcceptAt(overview.History[0].Commit, ids, versions, false); err != nil {
			return decisionError(err, rest)
		}
		printDecided(overview, ids, "Accepted %s from %s.")
		return nil
	case "discard", "keep":
		overview := d.Overview()
		ids, versions, err := resolveAll(env, overview, rest)
		if err != nil {
			return err
		}
		if command == "discard" {
			err = d.Discard(ids, versions)
		} else {
			err = d.KeepLocal(ids, versions)
		}
		if err != nil {
			return decisionError(err, rest)
		}
		if command == "discard" {
			printDecided(overview, ids, "Discarded %s on %s.")
			here := func(id string) bool { return strings.HasPrefix(id, d.MachineID()+":") }
			if slices.ContainsFunc(ids, here) {
				fmt.Printf("If this machine discarded files or staged edits, it saved them in %s first.\n", filepath.Join(env.Dir, "backup.zip"))
			}
			if slices.ContainsFunc(ids, func(id string) bool { return !here(id) }) {
				fmt.Println("Other machines undo changes at their next sync. Each saves any discarded files or staged edits in its own backup.zip first.")
			}
		} else {
			names := machineNames(overview)
			for _, change := range overview.Changes {
				if !slices.Contains(ids, change.ID) {
					continue
				}
				name := names[change.Machine]
				if change.Machine == overview.Self {
					fmt.Printf("Kept %s on %s only.\n", change.Item, name)
				} else {
					fmt.Printf("Asked %s to keep %s locally at its next sync.\n", name, change.Item)
				}
			}
			fmt.Println("To offer it again, use the Machines page of the dashboard.")
		}
		return nil
	case "history":
		for _, entry := range reportView.History {
			subject := entry.Subject
			if entry.RolledBack {
				subject += " (rolled back)"
			}
			fmt.Printf("%s  %s  %s\n", entry.Commit[:7], entry.At.Local().Format("2006-01-02 15:04"), subject)
		}
		return nil
	case "rollback":
		if len(rest) != 1 {
			return errors.New("give one commit. Run hangar history to list them")
		}
		if err := ownerOnly("rollback"); err != nil {
			return err
		}
		if err := d.CanRollBack(rest[0]); err != nil {
			return err
		}
		diff, err := d.HistoryDiff(rest[0])
		if err != nil {
			return err
		}
		printDiff(os.Stderr, diff)
		overview := d.Overview()
		for _, entry := range overview.History {
			if strings.HasPrefix(entry.Commit, strings.ToLower(rest[0])) {
				if note := leavingNote(entry, diff, machineNames(overview)); note != "" {
					fmt.Fprintln(os.Stderr, note)
				}
			}
		}
		if err := confirm("rollback", "Roll back this change on every machine?"); err != nil {
			return err
		}
		if err := d.Rollback(rest[0]); err != nil {
			return err
		}
		fmt.Println("Rolled back.")
		return nil
	case "mode":
		if len(rest) == 0 {
			overview := d.Overview()
			fmt.Println(overview.Mode)
			return nil
		}
		if err := ownerOnly("switching the mode"); err != nil {
			return err
		}
		if rest[0] == "auto" {
			if err := confirm("mode switch", "In auto mode, an edit that passes the checks is accepted with no person looking at it. Switch to auto?"); err != nil {
				return err
			}
		}
		if err := d.SetMode(rest[0]); err != nil {
			return err
		}
		fmt.Printf("Switched to %s mode.\n", rest[0])
		return nil
	case "import":
		if len(rest) != 1 {
			return errors.New("give one link to a skill in a git repository")
		}
		name, err := d.ImportLink(rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("Copied the skill %s. It waits for you to accept it, and no tool reads it until then: hangar changes\n", name)
		return nil
	case "target":
		return targetCommand(d, rest)
	case "serve":
		return serve(env, d, rest)
	case "open":
		return open(env, d)
	case "share":
		// Sharing opens the dashboard to other devices, and stopping it cuts the owner off from theirs.
		if err := ownerOnly("share"); err != nil {
			return err
		}
		return share(env, d, rest, os.Stdout)
	case "pair":
		if err := ownerOnly("pair"); err != nil {
			return err
		}
		return pair(env, d, os.Stdout)
	case "devices":
		return devices(env, os.Stdout)
	case "unpair":
		if len(rest) != 1 {
			return errors.New("give one device. Run hangar devices to list them")
		}
		if err := ownerOnly("unpair"); err != nil {
			return err
		}
		return unpair(env, d, rest[0], os.Stdout)
	case "uninstall":
		return uninstall(env, d)
	case "service":
		if len(rest) == 1 && rest[0] == "install" {
			// The program can't run without Git, so a shell that lacks it leaves a running one alone.
			if err := gitx.CheckVersion(); err != nil {
				return err
			}
			message, started, err := installService(env, d)
			if err != nil {
				return err
			}
			if started {
				if err := awaitDashboard(env, d); err != nil {
					return fmt.Errorf("Agent Hangar starts when you log in, but isn't running now: %w", err)
				}
			}
			fmt.Println(message)
			return nil
		}
		if len(rest) == 1 && rest[0] == "uninstall" {
			unlock, err := d.LockService()
			if err != nil {
				return err
			}
			defer unlock()
			if err := service.Uninstall(env.Home); err != nil {
				return err
			}
			fmt.Println("Agent Hangar no longer runs in the background. Your files and links are as they were.")
			return nil
		}
		return errors.New("use: hangar service install, or hangar service uninstall")
	}
	return fmt.Errorf("%q isn't a hangar command. Run hangar help", command)
}

func initMachine(env hangar.Env, args []string) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	noService := flags.Bool("no-service", false, "don't start the background program")
	name := flags.String("name", "", "what to call this machine, instead of its hostname")
	var positional []string
	if end := slices.Index(args, "--"); end >= 0 {
		positional = args[end+1:]
		args = args[:end]
	}
	// The flag package would take the next flag as the name, even --no-service.
	for i, arg := range args {
		key, value, assigned := strings.Cut(arg, "=")
		if key != "--name" && key != "-name" {
			continue
		}
		if !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			value = args[i+1]
		}
		if strings.TrimSpace(value) == "" {
			return errors.New("give this machine a name after --name")
		}
	}
	// Flags are accepted before or after the address.
	for len(args) > 0 {
		if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
			fmt.Print(usage)
			return nil
		} else if err != nil {
			return fmt.Errorf("%w. Run hangar help to see what init takes", err)
		}
		if flags.NArg() == 0 {
			break
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(positional) > 1 {
		return errors.New("give one repository address")
	}
	address := ""
	if len(positional) == 1 {
		address = positional[0]
	}
	if err := gitx.CheckVersion(); err != nil {
		return err
	}
	if err := hangar.CheckInit(env); err != nil {
		return err
	}
	if address == "" {
		if _, err := exec.LookPath("gh"); err != nil {
			return errors.New("give the address of an empty private git repository: hangar init <address>. " +
				"To add this machine to a library you already have, give that library's address. On a machine that has Agent Hangar, hangar status prints it. " +
				"With the GitHub CLI signed in, hangar init uses the repository agent-hangar-library on your account, and creates it if it isn't there")
		}
		found, err := githubLibrary()
		if err != nil {
			return err
		}
		address = found
	}
	d, err := hangar.Init(env, address, *name)
	if err != nil {
		return err
	}
	report, err := d.Sync()
	if err != nil {
		start := "hangar service install"
		if *noService {
			start = "hangar serve"
		}
		return fmt.Errorf("Agent Hangar is set up on this machine. The first sync failed: %w\nFix the problem, run hangar sync, then run %s", err, start)
	}
	fmt.Printf("This machine is %s (%s).\n", d.Name(), d.MachineID())
	printReport(report)
	if !report.Online || report.UploadFailed {
		fmt.Println("Agent Hangar is set up on this machine. Other machines may not list it yet. Check your connection and write access to the repository, then run hangar sync.")
	} else if len(report.Problems) > 0 {
		fmt.Println("After each fix, run hangar sync again.")
	}
	if report.Waiting > 0 {
		fmt.Println("Identical copies become links. You can add each remaining file to the library or keep it only in the tools that have that copy.")
	}
	warnIfNotOnPath(env.Exe)
	if *noService {
		fmt.Println("Skipped the background program. " + startSteps(runtime.GOOS))
		return nil
	}
	message, started, err := installService(env, d)
	if err == nil && started {
		err = awaitDashboard(env, d)
	}
	if err != nil {
		fmt.Println("Agent Hangar is set up, but isn't running in the background: " + err.Error())
		return nil
	}
	fmt.Println(message)
	if started {
		fmt.Println("Open the dashboard with: hangar open")
	} else {
		fmt.Println("After you sign in again, run hangar open.")
	}
	return nil
}

// warnIfNotOnPath warns when the tools' hooks run a copy of hangar that typing hangar doesn't
// reach, such as the one in a build folder.
func warnIfNotOnPath(exe string) {
	found, err := exec.LookPath("hangar")
	if err != nil {
		fmt.Printf("Typing hangar doesn't reach %s, because its folder isn't on your PATH. "+
			"Add the folder to your PATH, and keep the file where it is: the tools' hooks run it from there.\n", exe)
		return
	}
	onPath, errPath := os.Stat(found)
	running, errRunning := os.Stat(exe)
	if errPath == nil && errRunning == nil && os.SameFile(onPath, running) {
		return
	}
	fmt.Printf("The tools' hooks run %s, which isn't the hangar on your PATH. "+
		"Keep it where it is. To switch to another copy later, run that copy's hangar sync, and its hangar service install if Agent Hangar runs in the background.\n", exe)
}

func installService(env hangar.Env, d *hangar.Hangar) (string, bool, error) {
	unlock, err := d.LockService()
	if err != nil {
		return "", false, err
	}
	defer unlock()
	return service.Install(env.Home, env.Exe)
}

func stopForUninstall(env hangar.Env) error {
	// Tailscale would keep forwarding the tailnet address to a dashboard that is gone. Uninstall
	// goes on only when the error names the command that stops the forward by hand. Otherwise it
	// stops here and keeps the record, so running it again can finish.
	if loadConfig(env).Share != nil {
		if err := stopSharing(env, os.Stdout); errors.As(err, new(stillForwarded)) {
			fmt.Println("Needs you: " + err.Error())
		} else if err != nil {
			return err
		}
	}
	// A pretend machine, like the demo's, has no service of its own. The service manager
	// would stop the real one.
	if service.Installed(env.Home) {
		if err := service.Uninstall(env.Home); err != nil {
			return err
		}
	}
	return nil
}

func uninstall(env hangar.Env, d *hangar.Hangar) error {
	if err := ownerOnly("uninstall"); err != nil {
		return err
	}
	if err := confirm("uninstall", "Take Agent Hangar off this machine? Each tool keeps a real copy of every file it reads now, and the other machines stop listing this one."); err != nil {
		return err
	}
	before := func() error { return stopForUninstall(env) }
	cleanup := func() (func(), error) { return removeOwnFiles(env) }
	problems, err := d.UninstallWith(false, before, cleanup)
	unreachable := errors.Is(err, hangar.ErrUnreachable)
	if unreachable {
		fmt.Println("Needs you: " + err.Error())
		if err := confirm("uninstall", "The repository may be gone, or this machine may have lost access to it. Finish taking Agent Hangar off this machine anyway? The other machines will keep listing this one, and your copy of the library is kept."); err != nil {
			return fmt.Errorf("%w. Agent Hangar is only partly off this machine. To finish on this machine only, run hangar uninstall again and answer yes to both questions. To also stop the other machines listing this one, run it again once the repository can be reached", err)
		}
		problems, err = d.UninstallWith(true, before, cleanup)
	}
	if err != nil {
		return err
	}
	for _, problem := range problems {
		fmt.Println("Needs you: " + problem)
	}
	if len(problems) > 0 {
		return errors.New("Agent Hangar is only partly off this machine. Fix what needs you, then run hangar uninstall again")
	}
	fmt.Println("Agent Hangar is off this machine. Your tools keep their files and settings, and the library is unchanged.")
	if unreachable {
		fmt.Println("The other machines still list this one, because the repository couldn't be reached.")
	}
	if _, err := os.Stat(d.KeptFolder()); err == nil {
		fmt.Printf("Your copy of the library, with its history, is in %s. Delete it when you no longer need it.\n", d.KeptFolder())
	}
	if _, err := os.Stat(filepath.Join(env.Dir, "backup.zip")); err == nil {
		fmt.Printf("Copies Agent Hangar saved before it changed, replaced or removed your files are in %s. Delete it when you no longer need them.\n", filepath.Join(env.Dir, "backup.zip"))
	}
	// HANGAR_DIR points at a pretend machine, like the demo's, which shares the real binary.
	if os.Getenv("HANGAR_DIR") == "" {
		fmt.Println("To finish, delete " + env.Exe)
	}
	return nil
}

func printReport(report hangar.Report) {
	for _, problem := range report.Problems {
		fmt.Println("Needs you: " + problem)
	}
	for _, link := range report.LeftAlone {
		fmt.Printf("Left alone: %s, outside Agent Hangar.\n", link)
	}
	if len(report.LeftAlone) > 0 {
		fmt.Println("Agent Hangar leaves these links in place. A real file in a link's place is treated like any other file on this machine.")
	}
	switch {
	case report.Waiting > 0:
		them := "them"
		if report.Waiting == 1 {
			them = "it"
		}
		fmt.Printf("%s on this machine. See %s with: hangar changes\n", plural(report.Waiting, "1 change waits", "%d changes wait"), them)
	case len(report.Problems) > 0:
		return
	case report.Targets == 0:
		fmt.Println("No agent tools found. Open Claude Code, Codex, or Antigravity once, then run hangar sync.")
	default:
		fmt.Println("This machine matches the library.")
	}
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return fmt.Sprintf(many, count)
}

func ago(at time.Time) string {
	since := time.Since(at)
	switch {
	case at.IsZero():
		return "never"
	case since < 2*time.Minute:
		return "just now"
	case since < 2*time.Hour:
		return fmt.Sprintf("%d minutes ago", int(since.Minutes()))
	case since < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(since.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(since.Hours()/24))
}

func hasLocalReport(overview api.Overview) bool {
	return slices.ContainsFunc(overview.Machines, func(m api.Machine) bool { return m.Self })
}

// The dashboard warns after ten minutes without a library check.
func syncWarning(overview api.Overview) string {
	if !hasLocalReport(overview) {
		return "This machine has no sync report. Run hangar sync."
	}
	if overview.CheckedAt == nil || overview.CheckedAt.IsZero() {
		return "This machine hasn't checked the library yet. Run hangar sync."
	}
	if time.Since(*overview.CheckedAt) > 10*time.Minute {
		return "This machine last checked the library " + ago(*overview.CheckedAt) + ". Run hangar sync to refresh it."
	}
	return ""
}

func status(overview api.Overview, folder string) error {
	waiting := map[string]int{}
	// A change with a decision on its way no longer waits, as on the dashboard.
	for _, change := range overview.Changes {
		if change.Request == nil {
			waiting[change.Machine]++
		}
	}
	fmt.Printf("Library %s, %s mode, %s\n\n", overview.Head, overview.Mode, overview.Repo)
	warning := syncWarning(overview)
	if warning != "" {
		fmt.Println(warning)
	}
	osNames := map[string]string{"linux": "Linux", "darwin": "macOS", "windows": "Windows"}
	for _, machine := range overview.Machines {
		var state []string
		switch {
		case len(machine.Problems) > 0:
			state = append(state, plural(len(machine.Problems), "1 problem", "%d problems"))
		case machine.Behind:
			state = append(state, "behind")
		case len(machine.Targets) == 0:
			state = append(state, "no tools found")
		}
		if n := waiting[machine.ID]; n > 0 {
			state = append(state, plural(n, "1 change waits", "%d changes wait"))
		}
		if len(state) == 0 && warning == "" && time.Since(machine.SeenAt) <= 15*time.Minute {
			state = append(state, "matched the library at last report")
		}
		name := machine.Name
		if machine.Self {
			name += " (this machine)"
		}
		platform := cmp.Or(osNames[machine.OS], machine.OS)
		fmt.Printf("%-28s %-8s %-24s %s\n", name, platform, "reported "+ago(machine.SeenAt), strings.Join(state, ", "))
		for _, target := range machine.Targets {
			own := ownItems(overview.Changes, target)
			var waits, kept, other []string
			for _, item := range own {
				switch {
				case slices.ContainsFunc(overview.Changes, func(change api.Change) bool {
					return change.Request == nil && change.Item == item &&
						(change.Origin == "found" && slices.Contains(change.LiveOn, target.ID) || slices.Contains(change.Next, target.ID))
				}):
					waits = append(waits, item)
				case slices.Contains(target.Kept, item):
					kept = append(kept, item)
				default:
					other = append(other, item)
				}
			}
			count := func(root string, placed int) int {
				for _, item := range own {
					if strings.HasPrefix(item, root+"/") {
						placed++
					}
				}
				return placed
			}
			reads := "no instructions"
			if target.Instructions != nil {
				reads = *target.Instructions
			} else if count("instructions", 0) > 0 {
				reads = "its own instructions"
			}
			reads += ", " + plural(count("skills", len(target.Skills)), "1 skill", "%d skills")
			if agents := count("agents", len(target.Agents)); agents > 0 {
				reads += ", " + plural(agents, "1 subagent", "%d subagents")
			}
			fmt.Printf("    %-14s %-12s %s\n", target.Name, target.Dir, reads)
			keptOn := "Its own, kept on " + machine.Name
			if machine.Self {
				keptOn = "Its own, kept on this machine"
			}
			for _, group := range []struct {
				label string
				items []string
			}{{"Its own, waiting for you", waits}, {keptOn, kept}, {"Its own", other}} {
				if len(group.items) > 0 {
					fmt.Printf("        %s: %s\n", group.label, strings.Join(ownNames(target, group.items), ", "))
				}
			}
		}
		for _, problem := range machine.Problems {
			fmt.Printf("    Needs you: %s\n", problem)
		}
		if len(machine.Problems) > 0 {
			fmt.Printf("    After each fix, run hangar sync on %s.\n", machine.Name)
		}
		for _, link := range machine.LeftAlone {
			fmt.Printf("    Left alone: %s\n", link)
		}
	}
	fmt.Printf("\nThis machine's copy of the library: %s\n", folder)
	return nil
}

// ownItems lists the items a target reads its own copy of. A report from an older version
// doesn't list them, so its found changes stand in.
func ownItems(changes []api.Change, target api.Target) []string {
	if target.Own != nil {
		return target.Own
	}
	var items []string
	for _, change := range changes {
		if change.Origin == "found" && slices.Contains(change.LiveOn, target.ID) {
			items = append(items, change.Item)
		}
	}
	return items
}

// listedRow is a row that hangar changes printed. A number the owner types names that row.
type listedRow struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func listedPath(env hangar.Env) string { return filepath.Join(env.Dir, "listed.json") }

func listedRows(env hangar.Env) []listedRow {
	var rows []listedRow
	if data, err := os.ReadFile(listedPath(env)); err == nil {
		_ = json.Unmarshal(data, &rows)
	}
	return rows
}

func machineNames(overview api.Overview) map[string]string {
	names := map[string]string{}
	for _, machine := range overview.Machines {
		names[machine.ID] = machine.Name
	}
	return names
}

// targetNames joins the names of targets, such as "Codex and Antigravity".
func targetNames(overview api.Overview, ids []string) string {
	names := slices.Clone(ids)
	for _, machine := range overview.Machines {
		for _, target := range machine.Targets {
			if index := slices.Index(ids, target.ID); index >= 0 {
				names[index] = target.Name
			}
		}
	}
	return joinNames(names)
}

func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func deliveryNote(overview api.Overview, change api.Change) string {
	deleting := strings.HasPrefix(change.Version, "deleted:")
	if deleting && change.Kind == "settings" {
		return "Each tool keeps the keys in its settings file."
	}
	var machines, partial []string
	for _, machine := range overview.Machines {
		if machine.ID == change.Machine || !slices.Contains(change.Reaches, machine.ID) {
			continue
		}
		var names []string
		for _, target := range machine.Targets {
			if slices.Contains(change.ReceivingTargets, target.ID) {
				names = append(names, target.Name)
			}
		}
		if len(names) > 0 && len(names) < len(machine.Targets) {
			partial = append(partial, joinNames(names)+" on "+machine.Name)
		} else {
			machines = append(machines, machine.Name)
		}
	}
	if len(change.LocalTargets) > 0 {
		partial = append(partial, targetNames(overview, change.LocalTargets)+" on "+machineNames(overview)[change.Machine])
	}
	who := joinNames(machines)
	if len(partial) > 0 {
		if who != "" {
			who += ", plus "
		}
		who += joinNames(partial)
	}
	if change.RemovesSkill {
		note := "Deleting SKILL.md removes the skill but keeps the other files in the library."
		if who != "" {
			note += " This also removes the skill from " + who + "."
		}
		return note
	}
	if deleting {
		if who == "" {
			return "This removes the file from the library only."
		}
		return "This also removes it from " + who + "."
	}
	if who == "" {
		return "No other tool gets this change."
	}
	return "This also goes to " + who + "."
}

// printDecided names the machine and item of each decision, so a wrong one is noticed.
func printDecided(overview api.Overview, ids []string, format string) {
	names := machineNames(overview)
	for _, id := range ids {
		machine, item, _ := strings.Cut(id, ":")
		fmt.Printf(format+"\n", item, names[machine])
	}
}

// printSides says which side of a diff is which, before the diff.
func printSides(out io.Writer, d *hangar.Hangar, id string) {
	machine, _, _ := strings.Cut(id, ":")
	fmt.Fprintf(out, "  Lines with - are the library's version. Lines with + are %s's.\n", machineNames(d.Overview())[machine])
}

// leavingNote says what a rollback of entry takes off every machine when the entry only
// added items, as the dashboard does, or returns "". Shared settings don't count, because
// their keys stay set.
func leavingNote(entry api.HistoryEntry, diff api.Diff, names map[string]string) string {
	added := map[string]bool{}
	manifestChanged := false
	for _, file := range diff.Files {
		switch {
		case file.Path == manifest.File:
			manifestChanged = true
		case file.Status == "added":
			added[file.Path] = true
		default:
			return ""
		}
	}
	var items []string
	reassigns := false
	for _, item := range entry.Items {
		if item == manifest.File {
			continue
		}
		path := item
		if strings.HasPrefix(item, "skills/") {
			path = item + "/SKILL.md" // a skill is added with its SKILL.md, as the engine counts it
		}
		if strings.HasPrefix(item, "settings/") || !added[path] {
			return ""
		}
		items = append(items, item)
		reassigns = reassigns || manifestChanged && strings.HasPrefix(item, "instructions/")
	}
	if len(items) == 0 {
		return ""
	}
	too := ""
	if entry.Machine != nil && names[*entry.Machine] != "" {
		too = ", " + names[*entry.Machine] + " too"
	}
	note := items[0] + " leaves every machine" + too + ". Where a tool has it, the machine saves a copy to backup.zip first."
	if n := len(items); n > 1 {
		note = "These leave every machine" + too + ": " + strings.Join(items[:n-1], ", ") + " and " + items[n-1] +
			". Where a tool has one, the machine saves a copy to backup.zip first."
	}
	if reassigns {
		note += " The tools set to read it go back to what the library gave them before, which may be no instructions file."
	}
	return note
}

func changeSummary(overview api.Overview) string {
	var troubled []string
	behind := 0
	for _, machine := range overview.Machines {
		switch {
		case len(machine.Problems) > 0:
			troubled = append(troubled, machine.Name)
		case machine.Behind:
			behind++
		}
	}
	var notes []string
	if warning := syncWarning(overview); warning != "" {
		notes = append(notes, warning)
	}
	if len(troubled) > 0 {
		note := troubled[0] + " needs you"
		if n := len(troubled); n > 1 {
			note = strings.Join(troubled[:n-1], ", ") + " and " + troubled[n-1] + " need you"
		}
		notes = append(notes, note+".")
	}
	if behind > 0 {
		notes = append(notes, plural(behind, "1 machine hasn't", "%d machines haven't")+" caught up with the library yet.")
	}
	if len(troubled) > 0 {
		notes = append(notes, "Run hangar status for details. After fixing a problem, run hangar sync on that machine.")
	} else if behind > 0 {
		notes = append(notes, "Run hangar status for details.")
	}
	if len(overview.Changes) == 0 && len(overview.Machines) > 0 {
		notes = append(notes, "The saved reports show no changes.")
	}
	return strings.Join(notes, "\n")
}

// ownNames names a tool's own instructions file as the tool does, such as CLAUDE.md, with
// the library path the changes list uses for it.
func ownNames(target api.Target, items []string) []string {
	layout, known := tools.For(tools.Tool(target.Tool))
	names := make([]string, 0, len(items))
	for _, item := range items {
		if known && strings.HasPrefix(item, "instructions/") {
			item = fmt.Sprintf("%s (%s)", filepath.Base(layout.InstructionsPath("")), item)
		}
		names = append(names, item)
	}
	return names
}

func changes(env hangar.Env, d *hangar.Hangar, overview api.Overview) error {
	rows := make([]listedRow, 0, len(overview.Changes))
	for _, change := range overview.Changes {
		rows = append(rows, listedRow{ID: change.ID, Version: change.Version})
	}
	data, _ := json.Marshal(rows)
	if err := writeSetupFile(env, d, listedPath(env), data); err != nil {
		return err
	}
	if summary := changeSummary(overview); summary != "" {
		fmt.Println(summary)
	}
	if len(overview.Changes) == 0 {
		return nil
	}
	names := machineNames(overview)
	for index, change := range overview.Changes {
		what := "edited on " + names[change.Machine]
		switch {
		case strings.HasPrefix(change.Version, "deleted:"):
			what = "deleted on " + names[change.Machine]
		case !change.InLibrary:
			what = "new on " + names[change.Machine]
		}
		if change.Origin == "found" {
			what = "found on " + names[change.Machine] + ", not from the library"
			if change.InLibrary {
				what = names[change.Machine] + " has its own version"
			}
		}
		fmt.Printf("%2d  %-34s %s\n", index+1, change.Item, what)
		if change.Origin == "found" && change.Request == nil {
			if len(change.LiveOn) > 0 {
				fmt.Printf("      The last report showed this copy in %s.\n", targetNames(overview, change.LiveOn))
			}
			fmt.Printf("      To keep this copy on %s only, run hangar keep %d.\n", names[change.Machine], index+1)
		}
		if change.Origin == "found" && change.InLibrary && change.Kind == "instructions" {
			fmt.Printf("      Accepting puts this text in %s for every tool that reads it. To add it as a separate file, use the dashboard.\n", change.Item)
		}
		if len(change.Next) > 0 {
			waits := "has a different version. It shows up"
			if len(change.Next) > 1 {
				waits = "have different versions. They show up"
			}
			which := ""
			if change.Origin != "found" && len(change.LiveOn) > 0 {
				which = "This is the copy in " + targetNames(overview, change.LiveOn) + ". "
			}
			fmt.Printf("      %s%s %s here once you decide on this one.\n", which, targetNames(overview, change.Next), waits)
		}
		for _, check := range change.Checks {
			if !check.OK {
				fmt.Printf("      %s\n", check.Detail)
			}
		}
		if change.Request != nil {
			decision := *change.Request
			if decision == "keep-local" {
				decision = "keep"
			}
			fmt.Printf("      Your decision (%s) is on its way to %s.\n", decision, names[change.Machine])
		}
	}
	fmt.Println("\nUse a number or a unique path with diff, accept, discard or keep. To see the first change, run hangar diff 1.")
	return nil
}

// resolve turns what the owner typed into a change id: a number from the last list hangar
// changes printed, a full id, or an item path when only one machine has a change to it. It
// also gives the version a decision may land on: the listed one for a number, else the one
// the last sync showed.
func resolve(env hangar.Env, overview api.Overview, given string) (id, version string, err error) {
	var number int
	if _, err := fmt.Sscanf(given, "%d", &number); err == nil && fmt.Sprint(number) == given {
		rows := listedRows(env)
		if number < 1 || number > len(rows) {
			return "", "", fmt.Errorf("there is no change %d in the last list. Run hangar changes", number)
		}
		row := rows[number-1]
		for _, change := range overview.Changes {
			if change.ID == row.ID && change.Version == row.Version {
				return row.ID, row.Version, nil
			}
		}
		return "", "", fmt.Errorf("change %d changed or stopped waiting after hangar changes listed it. Run hangar changes again", number)
	}
	var matches []api.Change
	for _, change := range overview.Changes {
		if change.ID == given {
			return change.ID, change.Version, nil
		}
		if change.Item == given {
			matches = append(matches, change)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, matches[0].Version, nil
	case 0:
		return "", "", fmt.Errorf("no change matches %q. Run hangar changes", given)
	}
	return "", "", fmt.Errorf("more than one machine has a change to %s. Use its number from hangar changes", given)
}

// sameAsListed refuses a change whose content moved on after it was listed, even before
// the next sync reports the move.
func sameAsListed(given, listed, current string) error {
	if listed != "" && listed != current && !strings.HasPrefix(listed, current+":") {
		return fmt.Errorf("%s changed after it was listed. Run hangar changes again", given)
	}
	return nil
}

// resolveAll resolves each change the owner typed, and the versions the numbers name.
func resolveAll(env hangar.Env, overview api.Overview, given []string) ([]string, map[string]string, error) {
	if len(given) == 0 {
		return nil, nil, errors.New("give at least one change. Run hangar changes to list them")
	}
	ids := make([]string, 0, len(given))
	versions := map[string]string{}
	for _, one := range given {
		id, version, err := resolve(env, overview, one)
		if err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		if version != "" {
			versions[id] = version
		}
	}
	return ids, versions, nil
}

func decisionError(err error, given []string) error {
	if _, stale := errors.AsType[*hangar.StaleChangeError](err); !stale {
		return err
	}
	for _, arg := range given {
		if _, parseErr := strconv.Atoi(arg); parseErr == nil {
			return fmt.Errorf("%w\nRun hangar sync, then run hangar changes again before using a number", err)
		}
	}
	return err
}

func printDiff(out io.Writer, diff api.Diff) {
	if len(diff.Files) == 0 {
		fmt.Fprintln(out, "  (no content to show)")
	}
	for _, file := range diff.Files {
		fmt.Fprintf(out, "  %s (%s)\n", file.Path, file.Status)
		switch file.Mode {
		case "+x":
			fmt.Fprintln(out, "    becomes executable")
		case "-x":
			fmt.Fprintln(out, "    stops being executable")
		}
		if file.Binary {
			fmt.Fprintln(out, "    binary file")
			continue
		}
		if file.Mode != "" && file.Patch == "" {
			continue
		}
		for _, line := range strings.Split(strings.TrimRight(file.Patch, "\n"), "\n") {
			fmt.Fprintln(out, "    "+line)
		}
	}
}

func interactive() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	// The null device is a character device too, and no one types into it.
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// agentTool names the agent tool that started this command, or returns "" when none did.
// Claude Code, Codex and Antigravity each set one of these in the shells their agents run
// commands in, and Codex and Antigravity can give such a shell a terminal.
func agentTool() string {
	for _, tool := range []struct{ variable, name string }{
		{"CLAUDECODE", "Claude Code"}, {"CODEX_THREAD_ID", "Codex"}, {"ANTIGRAVITY_AGENT", "Antigravity"},
	} {
		if _, set := os.LookupEnv(tool.variable); set {
			return tool.name
		}
	}
	return ""
}

// ownerOnly refuses a decision that belongs to the owner unless a person is at a terminal
// that no agent tool started. This stops an agent that didn't mean harm.
func ownerOnly(action string) error {
	const forAgents = "If you are an agent: tell the owner what you tried to do, and do not look for another way to do this"
	dashboard := ""
	switch action {
	case "accept", "rollback", "switching the mode": // the dashboard has only these
		dashboard = " or in the dashboard"
	}
	if tool := agentTool(); tool != "" {
		return fmt.Errorf("%s is the owner's decision, and this shell was started by %s, so it doesn't count as a person at a terminal. "+
			"Run it in a terminal outside %s%s. %s", action, tool, tool, dashboard, forAgents)
	}
	if !interactive() {
		return fmt.Errorf("%s is the owner's decision, so it needs a person at a terminal%s. %s", action, dashboard, forAgents)
	}
	return nil
}

// confirm asks the owner on stderr, so the question shows when stdout is redirected, and
// reads one line they end with Enter. Input that arrived before the question, such as a
// terminal's reply to a query from the shell, is discarded first.
func confirm(action, question string) error {
	flushInput()
	return ask(os.Stdin, os.Stderr, action, question)
}

func ask(in io.Reader, out io.Writer, action, question string) error {
	fmt.Fprint(out, question+" Type yes: ")
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err == nil && strings.EqualFold(strings.TrimSpace(answer), "yes") {
		return nil
	}
	ending := ""
	if err != nil {
		fmt.Fprintln(out)
		ending = " with no Enter"
	}
	// What was read, with control characters escaped and cut to a readable length.
	received := strings.TrimRight(answer, "\r\n")
	if runes := []rune(received); len(runes) > 40 {
		received = string(runes[:40]) + "..."
	}
	return fmt.Errorf("%s canceled. Expected \"yes\", received %s%s", action, strconv.Quote(received), ending)
}

func targetCommand(d *hangar.Hangar, args []string) error {
	if len(args) >= 3 && args[0] == "add" {
		id, err := d.AddTarget(args[1], args[2], strings.Join(args[3:], " "))
		if err != nil {
			return err
		}
		if _, err := d.Sync(); err != nil {
			return err
		}
		for _, machine := range d.Overview().Machines {
			for _, target := range machine.Targets {
				if target.ID == id {
					fmt.Printf("Added %s (%s). Give it its own instructions or skills in the dashboard.\n", target.Name, target.Dir)
					return nil
				}
			}
		}
		fmt.Printf("Added %s. Give it its own instructions or skills in the dashboard.\n", args[2])
		return nil
	}
	return errors.New("use: hangar target add <claude|codex|antigravity> <folder> [name]")
}

func listenDashboard(env hangar.Env, d *hangar.Hangar, args []string, out, warnings io.Writer) (net.Listener, error) {
	c := loadConfig(env)
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	value := flags.String("port", strconv.Itoa(c.Port), "port for the dashboard on 127.0.0.1")
	if err := flags.Parse(args); err != nil {
		return nil, fmt.Errorf("%w. Run hangar help serve", err)
	}
	if flags.NArg() > 0 {
		return nil, errors.New("use: hangar serve, or hangar serve --port <port>")
	}
	port, err := strconv.Atoi(*value)
	if err != nil || port < 0 || port > 65535 {
		return nil, errors.New("--port takes a port from 0 to 65535")
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, fmt.Errorf("couldn't open 127.0.0.1:%d: %w. Is Agent Hangar already running? If it is, run hangar open. Otherwise pick another port with --port <port>", port, err)
	}
	// hangar open reads the port from here, since --port may differ from config.json. The file
	// stays after serve stops, because a newer serve may have written it, and open checks the
	// port before it trusts it.
	addr := listener.Addr().(*net.TCPAddr)
	if err := recordServePort(env, d, addr.Port, warnings); err != nil {
		listener.Close()
		return nil, err
	}
	fmt.Fprintf(out, "Agent Hangar is running. Dashboard: http://%s\n", addr)
	return listener, nil
}

func serve(env hangar.Env, d *hangar.Hangar, args []string) error {
	d.ListenForUpdates()
	listener, err := listenDashboard(env, d, args, os.Stdout, os.Stderr)
	if err != nil {
		return err
	}
	return serveOn(context.Background(), env, d, listener)
}

func serveOn(parent context.Context, env hangar.Env, d *hangar.Hangar, listener net.Listener) error {
	s := newServer(env, d, web.Assets())
	// systemd and launchd stop the program with SIGTERM. The loop also stops on its
	// own when this setup goes away. In either case, give up the dashboard port.
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	looped := make(chan bool, 1)
	go func() {
		s.Loop(ctx)
		looped <- ctx.Err() == nil && d.Updated()
		stop()
	}()
	var writes sync.RWMutex
	handler := s.Handler()
	httpServer := &http.Server{ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute}
	httpServer.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.RLock()
			defer writes.RUnlock()
			if ctx.Err() != nil {
				http.Error(w, "Agent Hangar is restarting. Reload the dashboard.", http.StatusServiceUnavailable)
				return
			}
		}
		handler.ServeHTTP(w, r)
	})
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		// Give responses a few seconds, then release stalled connections.
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if httpServer.Shutdown(deadline) != nil {
			_ = httpServer.Close()
		}
	}()
	if err := httpServer.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if <-looped {
		<-drained
		// A disconnected client can still have a write in progress.
		writes.Lock()
		defer writes.Unlock()
		if d.CheckSetup() == nil && d.Updated() {
			return update.Restart(env.Exe, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
		}
	}
	return nil
}

func servePortPath(env hangar.Env) string { return filepath.Join(env.Dir, "serve.port") }

func recordServePort(env hangar.Env, d *hangar.Hangar, port int, warnings io.Writer) error {
	if err := writeSetupFile(env, d, servePortPath(env), []byte(strconv.Itoa(port))); err != nil {
		// Even if the config lock was unavailable, only the current setup can serve.
		if setupErr := d.CheckSetup(); setupErr != nil {
			return setupErr
		}
		fmt.Fprintf(warnings, "Couldn't save the dashboard port: %v. If hangar open fails, use http://127.0.0.1:%d on this machine.\n", err, port)
		if needsTunnel() {
			showTunnel(warnings, port)
		}
	}
	return nil
}

func removeOwnFiles(env hangar.Env) (func(), error) {
	unlock, err := lockConfig(env)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{servePortPath(env), listedPath(env), configPath(env) + ".tmp", configPath(env)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
}

// dashboardPort is the port of this machine's running hangar serve, after it checks that the
// program on the port is Agent Hangar for this machine and not another web server.
func dashboardPort(env hangar.Env, d *hangar.Hangar) (int, error) {
	port := loadConfig(env).Port
	tried := fmt.Sprintf("127.0.0.1:%d", port)
	if data, err := os.ReadFile(servePortPath(env)); err == nil {
		served, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err == nil && served > 0 && served <= 65535 && served != port {
			if answers(served, d.MachineID()) {
				return served, nil
			}
			tried = fmt.Sprintf("127.0.0.1:%d or %s", served, tried)
		}
	}
	if answers(port, d.MachineID()) {
		return port, nil
	}
	return 0, fmt.Errorf("this machine's dashboard didn't answer at %s. %s", tried, startSteps(runtime.GOOS))
}

func startSteps(platform string) string {
	steps := "Run hangar serve and leave that terminal open.\n" +
		"Run hangar open in another terminal on this machine. Over SSH, it prints the tunnel command.\n" +
		"For background sync instead, run hangar service install"
	switch platform {
	case "darwin":
		return steps + " in Terminal on the Mac's desktop."
	case "windows":
		return steps + " in your own Windows terminal. If it doesn't start now, sign out and back in."
	default:
		return steps + "."
	}
}

// answers reports whether Agent Hangar for the machine with this ID answers on the port.
func answers(port int, id string) bool {
	client := http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/self", port))
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var self api.Self
	return response.StatusCode == http.StatusOK && json.NewDecoder(response.Body).Decode(&self) == nil && self.Self == id
}

// awaitDashboard waits up to 20 seconds for the background program to answer, so setup says
// it runs only when it does. It serves on the configured port, so a hangar serve --port
// running elsewhere in a terminal doesn't count.
func awaitDashboard(env hangar.Env, d *hangar.Hangar) error {
	port := loadConfig(env).Port
	for deadline := time.Now().Add(20 * time.Second); !answers(port, d.MachineID()); time.Sleep(250 * time.Millisecond) {
		if time.Now().After(deadline) {
			return fmt.Errorf("nothing answers at 127.0.0.1:%d. To see why, run hangar serve in a terminal", port)
		}
	}
	return nil
}

func needsTunnel() bool {
	return os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_CLIENT") != "" || os.Getenv("SSH_TTY") != "" ||
		runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
}

func showTunnel(out io.Writer, port int) {
	fmt.Fprintf(out, "On your computer, replace HOST with this machine's SSH address and run:\n  ssh -L 14747:127.0.0.1:%d -N HOST\n", port)
	fmt.Fprintln(out, "Keep that terminal open and visit http://127.0.0.1:14747 on your computer.")
}

func open(env hangar.Env, d *hangar.Hangar) error {
	port, err := dashboardPort(env, d)
	if err != nil {
		return err
	}
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	if needsTunnel() {
		fmt.Printf("The dashboard is at %s, on this machine only.\n", address)
		showTunnel(os.Stdout, port)
		return nil
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", address)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		command = exec.Command("xdg-open", address)
	}
	if err := command.Start(); err != nil {
		fmt.Println("Open this address in a browser: " + address)
		return nil
	}
	fmt.Println("If the browser doesn't open, visit " + address + " on this machine.")
	return nil
}

func runHook(env hangar.Env, args []string) error {
	if len(args) == 0 {
		return errors.New("use: hangar hook session-start|guard --tool <tool>")
	}
	flags := flag.NewFlagSet("hook", flag.ContinueOnError)
	tool := flags.String("tool", "claude", "the agent tool running the hook")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "session-start":
		d, err := hangar.Open(env)
		if err != nil {
			return nil // not set up here: say nothing in the agent's session
		}
		hook.WriteSessionStart(os.Stdout, *tool, hook.SessionStart(d))
		return nil
	case "guard":
		input, _ := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
		text, toStderr, code := hook.Guard(input, *tool)
		if text != "" {
			if toStderr {
				fmt.Fprintln(os.Stderr, text)
			} else {
				fmt.Println(text)
			}
		}
		os.Exit(code)
	}
	return fmt.Errorf("%q isn't a hook", args[0])
}
