// Package service starts `hangar serve` when the user logs in and keeps it running:
// a systemd user unit on Linux, a launch agent on macOS, a Run entry on Windows.
package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const label = "dev.hangar.serve"

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		text = err.Error()
	}
	return errors.New(text)
}

// searchPath is the PATH the service runs with: where git lives here, then the usual places.
func searchPath() string {
	dirs := []string{}
	if git, err := exec.LookPath("git"); err == nil {
		dirs = append(dirs, filepath.Dir(git))
	}
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"} {
		seen := false
		for _, existing := range dirs {
			seen = seen || existing == dir
		}
		if !seen {
			dirs = append(dirs, dir)
		}
	}
	return strings.Join(dirs, ":")
}

func unitPath(home string) string {
	return filepath.Join(home, ".config", "systemd", "user", "hangar.service")
}

func plistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

// Install sets the background program up to run exe and starts it. It returns a sentence
// saying what it did, and whether it started the program now.
func Install(home, exe string) (message string, started bool, err error) {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("systemctl"); err != nil {
			return "", false, errors.New("this machine has no systemd, so Agent Hangar can't start itself. Run hangar serve from whatever starts your programs at login")
		}
		unit := "[Unit]\nDescription=Agent Hangar keeps agent setups in step across machines\n\n" +
			"[Service]\nExecStart=\"" + exe + "\" serve\nRestart=on-failure\nRestartSec=10\n" +
			"Environment=PATH=" + searchPath() + "\n\n[Install]\nWantedBy=default.target\n"
		path := unitPath(home)
		_, before := os.Lstat(path)
		if err := writeFile(path, unit); err != nil {
			return "", false, err
		}
		// Uninstall treats a unit file as a service it must stop. An older unit
		// may still be running, but a new one hasn't started yet.
		removeNewUnit := func() {
			if errors.Is(before, os.ErrNotExist) {
				os.Remove(path)
			}
		}
		if err := run("systemctl", "--user", "daemon-reload"); err != nil {
			removeNewUnit()
			return "", false, fmt.Errorf("couldn't reach this user's systemd from this shell: %w. Start hangar serve from whatever starts your programs, or run hangar service install from a login session as this user. On a server nobody logs in to, run loginctl enable-linger before that", err)
		}
		if err := run("systemctl", "--user", "enable", "hangar.service"); err != nil {
			removeNewUnit()
			return "", false, fmt.Errorf("couldn't enable the Agent Hangar service: %w", err)
		}
		if err := run("systemctl", "--user", "restart", "hangar.service"); err != nil {
			return "", false, fmt.Errorf("couldn't start the Agent Hangar service: %w", err)
		}
		return "Agent Hangar now runs in the background and starts when you log in. On a server you never log in to, also run: loginctl enable-linger", true, nil
	case "darwin":
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + label + `</string>
<key>ProgramArguments</key><array><string>` + xmlEscape(exe) + `</string><string>serve</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
<key>EnvironmentVariables</key><dict><key>PATH</key><string>` + searchPath() + `</string></dict>
<key>StandardErrorPath</key><string>` + xmlEscape(filepath.Join(home, "Library", "Logs", "hangar.log")) + `</string>
</dict></plist>
`
		if err := writeFile(plistPath(home), plist); err != nil {
			return "", false, err
		}
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = run("launchctl", "bootout", domain+"/"+label)
		if err := run("launchctl", "bootstrap", domain, plistPath(home)); err != nil {
			return "", false, fmt.Errorf("couldn't start Agent Hangar now: %w. It starts the next time you log in at this Mac's desktop. To start it now, run hangar service install in a terminal on the desktop", err)
		}
		return "Agent Hangar now runs in the background and starts when you log in.", true, nil
	case "windows":
		// At login, conhost --headless runs the console program with no window. A Run entry
		// needs no administrator rights, unlike a logon task.
		command := `conhost.exe --headless "` + exe + `" serve`
		if err := run("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Agent Hangar", "/t", "REG_SZ", "/d", command, "/f"); err != nil {
			return "", false, fmt.Errorf("couldn't add Agent Hangar to the programs that start at login: %w", err)
		}
		// A copy started here would stop when this shell closes, so a copy that runs already is
		// left running rather than replaced by one that won't last.
		kept, err := outlives(exe)
		if err != nil {
			return "", false, fmt.Errorf("Agent Hangar is set to start when you log in, but Windows couldn't start it now: %w", err)
		}
		if !kept {
			return "Agent Hangar starts when you log in. The program that ran this command may stop what it starts when it closes, so nothing was started or stopped now. To start Agent Hangar now, run hangar service install in a terminal of your own.", false, nil
		}
		// As systemd and launchd restart it, a program already running gives way, so the new
		// one gets the port, and no older copy keeps syncing.
		stopOthers()
		if err := startNow(exe); err != nil {
			return "", false, fmt.Errorf("Agent Hangar will start at your next login, but couldn't be started now: %w", err)
		}
		return "Agent Hangar now runs in the background and starts when you log in.", true, nil
	}
	return "", false, fmt.Errorf("Agent Hangar can't start itself on %s. Run hangar serve yourself", runtime.GOOS)
}

// Installed reports whether Install set the background program up for this home folder.
func Installed(home string) bool {
	switch runtime.GOOS {
	case "linux":
		_, err := os.Stat(unitPath(home))
		return err == nil
	case "darwin":
		_, err := os.Stat(plistPath(home))
		return err == nil
	case "windows":
		return run("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Agent Hangar") == nil
	}
	return false
}

// Uninstall stops the background program and removes what Install wrote. When it can't
// stop the program, it removes nothing, because a running program would put back links.
func Uninstall(home string) error {
	switch runtime.GOOS {
	case "linux":
		if _, err := os.Stat(unitPath(home)); err == nil {
			// A shell without the user's systemd, such as su or cron, can't stop it, though it
			// may still run in the owner's login session.
			if err := run("systemctl", "--user", "disable", "--now", "hangar.service"); err != nil {
				return fmt.Errorf("couldn't stop the Agent Hangar service: %w. In a login session as this user, run systemctl --user disable --now hangar.service, then run this command again", err)
			}
		}
		if err := os.Remove(unitPath(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		_ = run("systemctl", "--user", "daemon-reload")
	case "darwin":
		// bootout fails for a launch agent that isn't loaded, which is already stopped.
		agent := fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
		if err := run("launchctl", "bootout", agent); err != nil {
			if printErr := run("launchctl", "print", agent); printErr == nil || !strings.Contains(printErr.Error(), "Could not find service") {
				return fmt.Errorf("couldn't stop the Agent Hangar launch agent: %w", err)
			}
		}
		if err := os.Remove(plistPath(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	case "windows":
		_ = run("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "Agent Hangar", "/f")
		stopOthers()
	}
	return nil
}

// stopOthers stops every hangar.exe on Windows but this one, which is the command running.
func stopOthers() {
	_ = run("taskkill", "/F", "/IM", "hangar.exe", "/FI", fmt.Sprintf("PID ne %d", os.Getpid()))
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func xmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
