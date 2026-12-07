package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

// shared is what hangar share set up, so hangar share --off undoes that and nothing else.
type shared struct {
	Name  string `json:"name"`  // this machine's name on the tailnet
	HTTPS int    `json:"https"` // the port Tailscale serves the dashboard on
	Port  int    `json:"port"`  // the dashboard's own port, which Tailscale forwards to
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

// tailscale runs the tailscale command line. It gives up after 15 seconds, because tailscale
// serve waits for the owner when Serve is turned off for the tailnet.
func tailscale(args ...string) (stdout, stderr string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "tailscale", args...)
	command.WaitDelay = time.Second
	var out, problems strings.Builder
	command.Stdout, command.Stderr = &out, &problems
	err = command.Run()
	return out.String(), problems.String(), err
}

// tailnetName asks Tailscale for this machine's name on the tailnet.
func tailnetName() (string, error) {
	out, problems, err := tailscale("status", "--json")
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
		return "", errors.New("Tailscale isn't connected on this machine. Run tailscale up, then run hangar share again")
	}
	name := server.AllowedName(strings.TrimSuffix(status.Self.DNSName, "."))
	if name == "" {
		return "", errors.New("this machine has no name on your tailnet. Turn on MagicDNS in the Tailscale admin console, then run hangar share again")
	}
	return name, nil
}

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
		return stopSharing(env, out)
	}
	// Tailscale reads port 0 as 443.
	if *https < 1 || *https > 65535 {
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
	want := shared{Name: name, HTTPS: *https, Port: port}
	c := loadConfig(env)
	mine := c.Share != nil && *c.Share == want
	if c.Share != nil && !mine {
		return fmt.Errorf("the dashboard is already shared at %s. To share it somewhere else, first run: hangar share --off", c.Share.address())
	}
	config, err := served()
	if err != nil {
		return err
	}
	named := func(host string) bool { return server.AllowedName(host) == name }
	// share --off removes the forward and the name, so share takes over neither from the owner.
	if !mine && config.root(want) == want.target() {
		return fmt.Errorf("Tailscale already forwards %s to the dashboard, and hangar share didn't set that up. Nothing was changed. To let hangar share take over, first run: tailscale %s", want.address(), strings.Join(want.off(), " "))
	}
	if !mine && slices.ContainsFunc(c.Hosts, named) {
		return fmt.Errorf("the dashboard already answers to %s, because you allowed that name yourself. Nothing was changed. To let hangar share take over, first run: hangar disallow %[1]s", name)
	}
	if reason := config.taken(want); reason != "" {
		free := 8443
		for ; ; free++ {
			if _, used := config.TCP[strconv.Itoa(free)]; !used && free != *https {
				break
			}
		}
		return fmt.Errorf("%s. Nothing was changed. To share the dashboard on another port, run: hangar share --https %d", reason, free)
	}
	// The record is saved before Tailscale forwards anything, so share --off can always find
	// what share set up.
	next := c
	next.Hosts = append(slices.DeleteFunc(slices.Clone(c.Hosts), named), name)
	next.Share = &want
	if err := saveConfig(env, next); err != nil {
		return err
	}
	if config.root(want) != want.target() {
		printed, problems, err := tailscale("serve", "--bg", fmt.Sprintf("--https=%d", want.HTTPS), want.target())
		// Tailscale exits 0 when it only prints where to turn Serve on, so look at what it serves now.
		now, readErr := served()
		if readErr != nil {
			// Tailscale may forward now, so the record stays for share --off to find.
			return fmt.Errorf("%w, so the dashboard may or may not be shared now. Run hangar share --https %d again, or undo it with: hangar share --off", readErr, want.HTTPS)
		}
		if now.root(want) != want.target() {
			if err == nil {
				err = errors.New("it gave no reason")
			}
			reason := said(printed+problems, err)
			if err := saveConfig(env, c); err != nil {
				return fmt.Errorf("Tailscale didn't start serving the dashboard, and the dashboard's settings couldn't be put back: %v. Run: hangar share --off. Tailscale said: %s", err, reason)
			}
			return fmt.Errorf("Tailscale didn't start serving the dashboard, and nothing was changed. Tailscale said: %s", reason)
		}
	}
	fmt.Fprintf(out, "The dashboard is on your tailnet at %s\n", want.address())
	fmt.Fprintln(out, "Anyone who can open that address can accept changes, so share it only on a tailnet that is yours alone.")
	fmt.Fprintln(out, "Tailscale keeps serving it after a restart. To stop sharing: hangar share --off")
	return nil
}

// stopSharing undoes what share set up: the dashboard stops answering to the tailnet name, and
// Tailscale stops forwarding to it. Anything else Tailscale serves stays. The name goes first,
// so the address is closed even when Tailscale can't be reached. The record stays until
// Tailscale no longer forwards, so share --off can be run again.
func stopSharing(env hangar.Env, out io.Writer) error {
	c := loadConfig(env)
	if c.Share == nil {
		fmt.Fprintln(out, "The dashboard isn't shared from this machine.")
		return nil
	}
	s := *c.Share
	c.Hosts = slices.DeleteFunc(c.Hosts, func(host string) bool { return server.AllowedName(host) == s.Name })
	if err := saveConfig(env, c); err != nil {
		return err
	}
	fmt.Fprintf(out, "The dashboard no longer answers at %s.\n", s.address())
	byHand := "tailscale " + strings.Join(s.off(), " ")
	config, err := served()
	if err != nil {
		return fmt.Errorf("%w. If Tailscale still forwards %s to this machine, stop it with: %s", err, s.address(), byHand)
	}
	if config.root(s) == s.target() {
		if printed, problems, err := tailscale(s.off()...); err != nil {
			return fmt.Errorf("Tailscale still forwards %s to this machine: %s. Stop it with: %s", s.address(), said(printed+problems, err), byHand)
		}
		fmt.Fprintf(out, "Tailscale no longer forwards %s to this machine.\n", s.address())
	}
	c.Share = nil
	return saveConfig(env, c)
}
