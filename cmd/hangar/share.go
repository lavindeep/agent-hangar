package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

// shared is what hangar share set up, so hangar share --off undoes that and nothing else, and
// the devices paired with the dashboard there.
type shared struct {
	Name  string `json:"name"`  // this machine's name on the tailnet
	HTTPS int    `json:"https"` // the port Tailscale serves the dashboard on
	Port  int    `json:"port"`  // the dashboard's own port, which Tailscale forwards to
	server.Pairing
}

func (s shared) address() string {
	if s.HTTPS == 443 {
		return "https://" + s.Name
	}
	return fmt.Sprintf("https://%s:%d", s.Name, s.HTTPS)
}

func (s shared) target() string { return fmt.Sprintf("http://127.0.0.1:%d", s.Port) }

// off is the Tailscale command that undoes share. Without --set-path, Tailscale would remove
// every path it serves on the port.
func (s shared) off() []string {
	return []string{"serve", fmt.Sprintf("--https=%d", s.HTTPS), "--set-path=/", "off"}
}

// tailscaleApp is the command line inside the Tailscale app for macOS. The app puts no
// tailscale on PATH until the owner installs its command line from the app.
var tailscaleApp = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"

// tailscaleCommand is tailscale from PATH, or the Mac app's own when PATH has none. Commands
// printed for the owner to run by hand use it too.
func tailscaleCommand() string {
	if _, err := exec.LookPath("tailscale"); err != nil {
		if _, err := os.Stat(tailscaleApp); err == nil {
			return tailscaleApp
		}
	}
	return "tailscale"
}

// tailscale runs the tailscale command line. It gives up after 15 seconds, because tailscale
// serve waits for the owner when Serve is turned off for the tailnet.
func tailscale(args ...string) (stdout, stderr string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	path := tailscaleCommand()
	command := exec.CommandContext(ctx, path, args...)
	if path == tailscaleApp {
		// Without a terminal, the app's executable may open the app instead of acting as tailscale.
		command.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1")
	}
	command.WaitDelay = time.Second
	var out, problems strings.Builder
	command.Stdout, command.Stderr = &out, &problems
	err = command.Run()
	return out.String(), problems.String(), err
}

// tailnetName asks Tailscale for this machine's name on the tailnet.
func tailnetName() (string, error) {
	out, problems, err := tailscale("status", "--json")
	if errors.Is(err, exec.ErrNotFound) && runtime.GOOS == "darwin" {
		return "", errors.New("hangar share can't find Tailscale's command line on this Mac. If the Tailscale app is installed, install its command line from the app: Install CLI in the Tailscale menu, or CLI integration in its settings. If not, install Tailscale from https://tailscale.com/download. Then run hangar share again")
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("Tailscale isn't installed on this machine, or its tailscale command isn't on your PATH. Install it from https://tailscale.com/download, then run hangar share again")
	}
	var status struct {
		BackendState string
		Self         struct{ DNSName string }
	}
	if err == nil {
		err = json.Unmarshal([]byte(out), &status)
	}
	if err != nil {
		return "", fmt.Errorf("Tailscale didn't say whether this machine is connected: %s. Start Tailscale, then run hangar share again", said(problems, err))
	}
	if status.BackendState != "Running" {
		return "", fmt.Errorf("Tailscale isn't connected on this machine. Run %s up, then run hangar share again", tailscaleCommand())
	}
	name := strings.ToLower(strings.TrimSuffix(status.Self.DNSName, "."))
	if name == "" {
		return "", errors.New("this machine has no name on your tailnet. Turn on MagicDNS in the Tailscale admin console, then run hangar share again")
	}
	return name, nil
}

// notOperator is what to do when Tailscale lets only its operator change what it serves, as on
// Linux after a fresh install. Tailscale's own advice starts with sudo tailscale serve, which
// would make a forward that hangar share didn't set up and won't take over.
const notOperator = "Tailscale lets only root or its operator change what it serves on this machine. Run sudo tailscale set --operator=$USER once"

// deniedOperator says whether Tailscale refused a change because this user isn't its operator.
func deniedOperator(output string) bool { return strings.Contains(output, "set --operator=") }

// said is what Tailscale printed, without the usage text it adds to an error, or err when it
// printed nothing.
func said(output string, err error) string {
	output, _, _ = strings.Cut(output, "\nUSAGE")
	if output = strings.TrimSpace(output); output != "" {
		return output
	}
	return err.Error()
}

// serving is the part of Tailscale's serve config that share reads.
type serving struct {
	TCP map[string]struct{ HTTPS bool }
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
	AllowFunnel map[string]bool
}

func served() (serving, error) {
	var config serving
	out, problems, err := tailscale("serve", "status", "--json")
	if err == nil {
		err = json.Unmarshal([]byte(out), &config)
	}
	if err != nil {
		return config, fmt.Errorf("Tailscale didn't say what it serves: %s", said(problems, err))
	}
	return config, nil
}

// root is where Tailscale forwards the address's "/" to, or "".
func (c serving) root(s shared) string {
	return c.Web[net.JoinHostPort(s.Name, strconv.Itoa(s.HTTPS))].Handlers["/"].Proxy
}

// taken says what stops share from using the address, or "" when Tailscale serves nothing
// there or forwards it to the dashboard already. Tailscale replaces what an address forwards to without asking,
// so share asks first.
func (c serving) taken(s shared) string {
	hostPort := net.JoinHostPort(s.Name, strconv.Itoa(s.HTTPS))
	_, listening := c.TCP[strconv.Itoa(s.HTTPS)]
	handlers := c.Web[hostPort].Handlers
	switch {
	case c.AllowFunnel[hostPort]:
		return fmt.Sprintf("Tailscale Funnel puts %s on the internet, so the dashboard can't be shared there", s.address())
	case c.root(s) == s.target(), !listening && len(handlers) == 0:
		return ""
	}
	what := c.root(s)
	if what == "" {
		what = "something else"
	}
	return fmt.Sprintf("Tailscale on this machine already serves %s at %s", what, s.address())
}

func share(env hangar.Env, d *hangar.Hangar, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("share", flag.ContinueOnError)
	https := flags.Int("https", 443, "the port Tailscale serves the dashboard on")
	off := flags.Bool("off", false, "stop sharing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return errors.New("use: hangar share, hangar share --https <port>, or hangar share --off")
	}
	if *off {
		// Shut off browser access before waiting for a sync. Removing the
		// forward still has to be serialized with sharing and replacement.
		if err := changePairing(env, d, func(pairing *server.Pairing) error {
			*pairing = server.Pairing{}
			return nil
		}); errors.Is(err, errNotShared) {
			fmt.Fprintln(out, "The dashboard isn't shared from this machine.")
			return nil
		} else if err != nil {
			return err
		}
		return d.WithSetupLock(func() error { return stopSharing(env, out) })
	}
	return d.WithSetupLock(func() error { return startSharing(env, d, *https, out) })
}

func startSharing(env hangar.Env, d *hangar.Hangar, https int, out io.Writer) error {
	// Tailscale reads port 0 as 443.
	if https < 1 || https > 65535 {
		return errors.New("--https takes a port from 1 to 65535")
	}
	port, err := dashboardPort(env, d)
	if err != nil {
		return err
	}
	name, err := tailnetName()
	if err != nil {
		return err
	}
	want := shared{Name: name, HTTPS: https, Port: port}
	c := loadConfig(env)
	mine := c.Share != nil && c.Share.address() == want.address() && c.Share.Port == want.Port
	if c.Share != nil && !mine {
		return fmt.Errorf("the dashboard is already shared at %s. To share it somewhere else, first run: hangar share --off", c.Share.address())
	}
	routes, err := served()
	if err != nil {
		return err
	}
	// share --off removes the forward, so share doesn't take over one the owner made.
	if !mine && routes.root(want) == want.target() {
		return fmt.Errorf("Tailscale already forwards %s to the dashboard, and hangar share didn't set that up. Nothing was changed. To let hangar share take over, first run: %s %s", want.address(), tailscaleCommand(), strings.Join(want.off(), " "))
	}
	if reason := routes.taken(want); reason != "" {
		free := 8443
		for ; ; free++ {
			if _, used := routes.TCP[strconv.Itoa(free)]; !used && free != https {
				break
			}
		}
		return fmt.Errorf("%s. Nothing was changed. To share the dashboard on another port, run: hangar share --https %d", reason, free)
	}
	code, waiting := server.NewCode()
	want.Code = waiting
	// The record is saved before Tailscale forwards anything, so share --off can always find
	// what share set up. A second share keeps the devices paired by then.
	err = updateConfig(env, func(c *config) error {
		if mine && c.Share != nil {
			want.Devices = c.Share.Devices
		}
		c.Share = &want
		return nil
	})
	if err != nil {
		return err
	}
	if routes.root(want) != want.target() {
		printed, problems, err := tailscale("serve", "--bg", fmt.Sprintf("--https=%d", want.HTTPS), want.target())
		denied := deniedOperator(printed + problems)
		serving := false
		// A denied change changed nothing. Otherwise, Tailscale exits 0 when it only prints where
		// to turn Serve on, so look at what it serves now.
		if !denied {
			now, readErr := served()
			if readErr != nil {
				// Tailscale may forward now, so the record stays for share --off to find.
				return fmt.Errorf("%w, so the dashboard may or may not be shared now. Run hangar share --https %d again, or undo it with: hangar share --off", readErr, want.HTTPS)
			}
			serving = now.root(want) == want.target()
		}
		if !serving {
			if err == nil {
				err = errors.New("it gave no reason")
			}
			reason := "Tailscale said: " + said(printed+problems, err)
			if denied {
				retry := "hangar share"
				if want.HTTPS != 443 {
					retry += fmt.Sprintf(" --https %d", want.HTTPS)
				}
				reason = notOperator + ", then run " + retry
			}
			// A first share takes its record back. A second one leaves it, with only a new code.
			err := updateConfig(env, func(c *config) error {
				if !mine {
					c.Share = nil
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("Tailscale didn't start serving the dashboard, and the dashboard's settings couldn't be put back: %v. Run: hangar share --off. %s", err, reason)
			}
			return fmt.Errorf("Tailscale didn't start serving the dashboard. %s", reason)
		}
	}
	fmt.Fprintf(out, "The dashboard is on your tailnet at %s\n", want.address())
	printCode(out, want, code)
	fmt.Fprintln(out, "Tailscale keeps serving the address after a restart. To stop sharing and unpair every device: hangar share --off")
	return nil
}

func printCode(out io.Writer, s shared, code string) {
	fmt.Fprintf(out, "Open %s on another device and type this code to pair it: %s\n", s.address(), code)
	fmt.Fprintln(out, "The code works once, for 10 minutes. For one more device, run: hangar pair")
}

// stillForwarded is a stopSharing error that names the tailscale command to run by hand.
type stillForwarded struct{ error }

// stopSharing undoes what share set up: every device is unpaired, and Tailscale stops
// forwarding to the dashboard. Anything else Tailscale serves stays. The devices go first, so
// nothing gets in even when Tailscale can't be reached. The record stays until Tailscale no
// longer forwards, so share --off can be run again.
func stopSharing(env hangar.Env, out io.Writer) error {
	var s shared
	// With no record, nothing is saved, so a config.json the owner broke by hand stays as it was.
	err := updateConfig(env, func(c *config) error {
		if c.Share == nil {
			return errNotShared
		}
		c.Share.Pairing = server.Pairing{}
		s = *c.Share
		return nil
	})
	if errors.Is(err, errNotShared) {
		fmt.Fprintln(out, "The dashboard isn't shared from this machine.")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "No device can use the dashboard at %s anymore.\n", s.address())
	byHand := tailscaleCommand() + " " + strings.Join(s.off(), " ")
	routes, err := served()
	if err != nil {
		return stillForwarded{fmt.Errorf("%w. If Tailscale still forwards %s to this machine, stop it with: %s", err, s.address(), byHand)}
	}
	if routes.root(s) == s.target() {
		if printed, problems, err := tailscale(s.off()...); deniedOperator(printed + problems) {
			return stillForwarded{fmt.Errorf("Tailscale still forwards %s to this machine. %s, then stop it with: %s", s.address(), notOperator, byHand)}
		} else if err != nil {
			return stillForwarded{fmt.Errorf("Tailscale still forwards %s to this machine: %s. Stop it with: %s", s.address(), said(printed+problems, err), byHand)}
		}
		fmt.Fprintf(out, "Tailscale no longer forwards %s to this machine.\n", s.address())
	}
	return updateConfig(env, func(c *config) error {
		c.Share = nil
		return nil
	})
}

// pair prints a code that pairs one more device. It replaces a code that still waits.
func pair(env hangar.Env, d *hangar.Hangar, out io.Writer) error {
	c := loadConfig(env)
	if c.Share == nil {
		return errNotShared
	}
	code, waiting := server.NewCode()
	if err := changePairing(env, d, func(pairing *server.Pairing) error { pairing.Code = waiting; return nil }); err != nil {
		return err
	}
	printCode(out, *c.Share, code)
	return nil
}

func devices(env hangar.Env, out io.Writer) error {
	c := loadConfig(env)
	if c.Share == nil || len(c.Share.Devices) == 0 {
		fmt.Fprintln(out, "No device is paired with this machine's dashboard.")
		return nil
	}
	for index, device := range c.Share.Devices {
		fmt.Fprintf(out, "%2d  %-12s paired %s\n", index+1, device.Name, device.Paired.Local().Format("2006-01-02 15:04"))
	}
	fmt.Fprintln(out, "\nUse the number or the name with unpair. For example: hangar unpair 1")
	return nil
}

// unpair takes one device's access away. The device is the number or the name hangar devices
// printed.
func unpair(env hangar.Env, d *hangar.Hangar, given string, out io.Writer) error {
	c := loadConfig(env)
	if c.Share == nil {
		return errNotShared
	}
	var gone *server.Device
	number, err := strconv.Atoi(given)
	for index, device := range c.Share.Devices {
		if err == nil && number == index+1 || strings.EqualFold(device.Name, given) {
			gone = &device
			break
		}
	}
	if gone == nil {
		return fmt.Errorf("no paired device matches %q. Run hangar devices to list them", given)
	}
	err = changePairing(env, d, func(pairing *server.Pairing) error {
		pairing.Devices = slices.DeleteFunc(pairing.Devices, func(device server.Device) bool { return device.Hash == gone.Hash })
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is unpaired. It needs a new code to use the dashboard again.\n", gone.Name)
	return nil
}
