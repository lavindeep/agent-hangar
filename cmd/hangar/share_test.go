package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

// standIn is a tailscale that answers from files in $TAILSCALE_STANDIN and lists each call in
// its calls file. Like the real one, serve replaces whatever "/" forwarded to before, and a
// serve that Tailscale declines still exits 0. With a denied file, it refuses every change to
// what it serves the way Tailscale 1.104.7 refuses a Linux user who isn't its operator.
const standIn = `#!/bin/sh
dir=$TAILSCALE_STANDIN
echo "$*" >> "$dir/calls"
if [ -f "$dir/denied" ] && [ "$1" = serve ] && [ "$*" != "serve status --json" ]; then
	printf "Access denied: serve config denied\n\nUse 'sudo tailscale %s'.\nTo not require root, use 'sudo tailscale set --operator=\$USER' once.\n" "$*" >&2
	exit 1
fi
case "$*" in
"status --json") cat "$dir/status.json" ;;
"serve status --json") cat "$dir/serve.json" ;;
"serve --bg --https="*)
	if [ -f "$dir/declines" ]; then cat "$dir/declines"; exit 0; fi
	port=${3#--https=}
	printf '{"TCP":{"%s":{"HTTPS":true}},"Web":{"box.tail1234.ts.net:%s":{"Handlers":{"/":{"Proxy":"%s"}}}}}' "$port" "$port" "$4" > "$dir/serve.json" ;;
"serve --https="*" --set-path=/ off") echo '{}' > "$dir/serve.json" ;;
*) echo "the stand-in doesn't know: $*" >&2; exit 1 ;;
esac
`

// sharingWorld is a pretend machine whose dashboard runs, with the stand-in tailscale on PATH.
// It returns the folder the stand-in reads, and the dashboard's port.
func sharingWorld(t *testing.T) (env hangar.Env, d *hangar.Hangar, tailscaleDir, port string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in tailscale is a shell script")
	}
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("HANGAR_DIR", filepath.Join(root, "hangar"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := run([]string{"init", remote, "--no-service"}); err != nil {
		t.Fatal(err)
	}
	env, err := hangar.DefaultEnv(version)
	if err != nil {
		t.Fatal(err)
	}
	if d, err = hangar.Open(env); err != nil {
		t.Fatal(err)
	}
	dashboard := httptest.NewServer(newServer(env, d, nil).Handler())
	t.Cleanup(dashboard.Close)
	port = dashboard.URL[strings.LastIndex(dashboard.URL, ":")+1:]
	write(t, servePortPath(env), port)

	bin := filepath.Join(root, "bin")
	tailscaleDir = filepath.Join(root, "tailscale")
	for _, dir := range []string{bin, tailscaleDir} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "tailscale"), []byte(standIn), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	useApp(t, filepath.Join(root, "no Tailscale app"))
	// A temporary folder that can't run programs would let the real tailscale answer instead.
	if found, err := exec.LookPath("tailscale"); err != nil || found != filepath.Join(bin, "tailscale") {
		t.Fatalf("the stand-in tailscale isn't the one that runs: %s %v", found, err)
	}
	t.Setenv("TAILSCALE_STANDIN", tailscaleDir)
	write(t, filepath.Join(tailscaleDir, "status.json"), `{"BackendState": "Running", "Self": {"DNSName": "Box.tail1234.ts.net."}}`)
	write(t, filepath.Join(tailscaleDir, "serve.json"), `{}`)
	return env, d, tailscaleDir, port
}

// useApp stands path in for the Tailscale app for macOS, so a test never runs the real one.
func useApp(t *testing.T, path string) {
	before := tailscaleApp
	tailscaleApp = path
	t.Cleanup(func() { tailscaleApp = before })
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func TestShareNeedsAPersonAtATerminal(t *testing.T) {
	env, _, tailscaleDir, _ := sharingWorld(t)
	// A test has no terminal, as an agent's command doesn't.
	for _, args := range [][]string{{"share"}, {"share", "--off"}, {"pair"}, {"unpair", "1"}} {
		err := run(args)
		if err == nil || !strings.Contains(err.Error(), "owner's decision") || strings.Contains(err.Error(), "dashboard") {
			t.Errorf("hangar %s without a person at a terminal should be refused, and the dashboard can't do it either: %v", strings.Join(args, " "), err)
		}
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); calls != "" {
		t.Errorf("a refused share shouldn't reach Tailscale:\n%s", calls)
	}
	if config := read(t, configPath(env)); strings.Contains(config, "ts.net") {
		t.Errorf("a refused share shouldn't change the config:\n%s", config)
	}
}

var printedCode = regexp.MustCompile(`[A-Z2-9]{4}-[A-Z2-9]{4}`)

func TestShareServesTheDashboardToPairedDevicesAndOffUndoesOnlyThat(t *testing.T) {
	env, d, tailscaleDir, port := sharingWorld(t)
	// device sends a request the way Tailscale Serve passes one on, and returns the status and
	// the cookie the dashboard set.
	device := func(method, path, body string, cookie *http.Cookie) (int, *http.Cookie) {
		t.Helper()
		r, _ := http.NewRequest(method, "http://127.0.0.1:"+port+path, strings.NewReader(body))
		r.Host = "box.tail1234.ts.net"
		r.Header.Set("X-Forwarded-Host", r.Host)
		r.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X)")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if set := response.Cookies(); len(set) == 1 {
			return response.StatusCode, set[0]
		}
		return response.StatusCode, nil
	}
	sees := func(cookie *http.Cookie) bool {
		status, _ := device("GET", "/api/overview", "", cookie)
		return status == http.StatusOK
	}
	var out bytes.Buffer
	pairs := func(why string) *http.Cookie {
		t.Helper()
		status, cookie := device("POST", "/pair", `{"code": "`+printedCode.FindString(out.String())+`"}`, nil)
		if status != http.StatusOK || cookie == nil || !sees(cookie) {
			t.Fatalf("%s: the printed code should pair a device, got %d:\n%s", why, status, out.String())
		}
		out.Reset()
		return cookie
	}

	if err := share(env, d, nil, &out); err != nil {
		t.Fatal(err)
	}
	calls := read(t, filepath.Join(tailscaleDir, "calls"))
	if !strings.Contains(calls, "serve --bg --https=443 http://127.0.0.1:"+port+"\n") {
		t.Errorf("share should have Tailscale forward to the running dashboard's port:\n%s", calls)
	}
	if !strings.Contains(out.String(), "https://box.tail1234.ts.net\n") || !strings.Contains(out.String(), "hangar share --off") {
		t.Errorf("share should print the address and how to undo it:\n%s", out.String())
	}
	if sees(nil) {
		t.Error("a device that isn't paired shouldn't see the dashboard's data")
	}
	phone := pairs("hangar share")

	// A second share finds everything in place, asks Tailscale for nothing new, and prints another code.
	if err := share(env, d, nil, &out); err != nil {
		t.Fatalf("sharing twice should work: %v", err)
	}
	if again := read(t, filepath.Join(tailscaleDir, "calls")); strings.Count(again, "serve --bg") != 1 {
		t.Errorf("a second share shouldn't serve again:\n%s", again)
	}
	if !sees(phone) {
		t.Error("a second share should keep the devices that are paired")
	}
	if err := share(env, d, []string{"--https", "8443"}, &out); err == nil || !strings.Contains(err.Error(), "hangar share --off") {
		t.Errorf("sharing at a second address should say to stop the first: %v", err)
	}
	out.Reset()
	if err := pair(env, d, &out); err != nil {
		t.Fatal(err)
	}
	laptop := pairs("hangar pair")

	if err := devices(env, &out); err != nil || !strings.Contains(out.String(), " 1  iPhone") || !strings.Contains(out.String(), " 2  iPhone-2") {
		t.Errorf("devices should list both devices: %v\n%s", err, out.String())
	}
	if config := read(t, configPath(env)); strings.Contains(config, phone.Value) || strings.Contains(config, laptop.Value) {
		t.Error("config.json should keep a hash of each cookie, not the cookie")
	}
	if err := unpair(env, d, "iphone", &out); err != nil || sees(phone) || !sees(laptop) {
		t.Errorf("unpair should take away the one device it names: %v", err)
	}
	if err := unpair(env, d, "2", &out); err == nil || !strings.Contains(err.Error(), "hangar devices") {
		t.Errorf("unpairing a device that isn't listed should say so: %v", err)
	}

	// Tailscale can't be asked. Every device goes anyway, and a second share --off finishes the job.
	serving := read(t, filepath.Join(tailscaleDir, "serve.json"))
	os.Remove(filepath.Join(tailscaleDir, "serve.json"))
	if err := share(env, d, []string{"--off"}, &out); err == nil || !strings.Contains(err.Error(), "tailscale serve --https=443 --set-path=/ off") {
		t.Errorf("share --off should say how to stop Tailscale by hand when it can't: %v", err)
	}
	if sees(laptop) {
		t.Error("share --off should unpair every device even when Tailscale couldn't be asked")
	}
	write(t, filepath.Join(tailscaleDir, "serve.json"), serving)

	out.Reset()
	if err := share(env, d, []string{"--off"}, &out); err != nil {
		t.Fatal(err)
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); !strings.Contains(calls, "serve --https=443 --set-path=/ off\n") {
		t.Errorf("share --off should remove the one path it added:\n%s", calls)
	}
	if config := read(t, configPath(env)); strings.Contains(config, "share") {
		t.Errorf("share --off should forget what it set up:\n%s", config)
	}
	if err := share(env, d, []string{"--off"}, &out); err != nil || !strings.Contains(out.String(), "isn't shared") {
		t.Errorf("a second share --off should say there is nothing to stop: %v\n%s", err, out.String())
	}
	if err := pair(env, d, &out); err == nil || !strings.Contains(err.Error(), "hangar share") {
		t.Errorf("pair on a dashboard that isn't shared should say to share it first: %v", err)
	}
}

func TestShareLeavesWhatTailscaleAlreadyServes(t *testing.T) {
	env, d, tailscaleDir, _ := sharingWorld(t)
	taken := `{"TCP": {"443": {"HTTPS": true}, "8443": {"HTTPS": true}, "10000": {"HTTPS": true}},
		"Web": {"box.tail1234.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:3773"}}},
			"box.tail1234.ts.net:8443": {"Handlers": {"/notes": {"Path": "/srv/notes"}}},
			"box.tail1234.ts.net:10000": {"Handlers": {"/s": {"Proxy": "http://127.0.0.1:8888"}}}},
		"AllowFunnel": {"box.tail1234.ts.net:10000": true}}`
	write(t, filepath.Join(tailscaleDir, "serve.json"), taken)
	before := read(t, configPath(env))
	var out bytes.Buffer
	for args, want := range map[string]string{
		"":              "http://127.0.0.1:3773",
		"--https 8443":  "hangar share --https 8444",
		"--https 10000": "on the internet",
	} {
		err := share(env, d, strings.Fields(args), &out)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "hangar share --https 8444") {
			t.Errorf("hangar share %s should name what is there (%s) and a free port, got %v", args, want, err)
		}
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); strings.Contains(calls, "--bg") || strings.Contains(calls, " off") {
		t.Errorf("share should change nothing in Tailscale when the address is taken:\n%s", calls)
	}
	if read(t, filepath.Join(tailscaleDir, "serve.json")) != taken || read(t, configPath(env)) != before {
		t.Error("a refused share changed Tailscale's config or Agent Hangar's")
	}

	if err := share(env, d, []string{"--https", "8444"}, &out); err != nil {
		t.Fatalf("a free port should work: %v", err)
	}
	if !strings.Contains(out.String(), "https://box.tail1234.ts.net:8444\n") {
		t.Errorf("share should print the address with its port:\n%s", out.String())
	}
	// The owner points the address somewhere else. share --off must not take that down.
	write(t, filepath.Join(tailscaleDir, "serve.json"), `{"TCP": {"8444": {"HTTPS": true}}, "Web": {"box.tail1234.ts.net:8444": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:9999"}}}}}`)
	if err := share(env, d, []string{"--off"}, &out); err != nil {
		t.Fatal(err)
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); strings.Contains(calls, " off") {
		t.Errorf("share --off should leave an address that no longer forwards to the dashboard:\n%s", calls)
	}
}

func TestShareChangesNothingWhenTailscaleCannotServe(t *testing.T) {
	env, d, tailscaleDir, port := sharingWorld(t)
	before := loadConfig(env)
	var out bytes.Buffer
	refused := func(why, want string, args ...string) {
		t.Helper()
		err := share(env, d, args, &out)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: share should say %q, got %v", why, want, err)
		}
		if !reflect.DeepEqual(loadConfig(env), before) {
			t.Errorf("%s: a share that failed changed the config:\n%s", why, read(t, configPath(env)))
		}
		if calls := read(t, filepath.Join(tailscaleDir, "calls")); strings.Contains(calls, " off") || strings.Count(calls, "--bg") > 1 {
			t.Errorf("%s: share asked Tailscale for a change it shouldn't have:\n%s", why, calls)
		}
	}

	// Tailscale reads port 0 as 443, where it would replace what is there.
	refused("port 0", "1 to 65535", "--https", "0")
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); calls != "" {
		t.Errorf("a port Tailscale can't serve shouldn't reach Tailscale:\n%s", calls)
	}

	// What the owner set up by hand isn't share's to take over, because share --off would remove it.
	byHand := `{"TCP": {"443": {"HTTPS": true}}, "Web": {"box.tail1234.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:` + port + `"}}}}}`
	write(t, filepath.Join(tailscaleDir, "serve.json"), byHand)
	refused("a forward the owner made", "tailscale serve --https=443 --set-path=/ off")
	write(t, filepath.Join(tailscaleDir, "serve.json"), `{}`)

	// Tailscale prints where to turn Serve on and exits 0 without serving.
	write(t, filepath.Join(tailscaleDir, "declines"), "\nServe is not enabled on your tailnet.\nTo enable, visit:\n\n         https://login.tailscale.com/f/serve?node=abc\n\n")
	refused("Serve is off for the tailnet", "https://login.tailscale.com/f/serve?node=abc")

	write(t, filepath.Join(tailscaleDir, "status.json"), `{"BackendState": "NeedsLogin", "Self": {"DNSName": ""}}`)
	refused("logged out", "tailscale up")

	t.Setenv("PATH", t.TempDir())
	refused("not installed", "https://tailscale.com/download")

	write(t, servePortPath(env), "1")
	refused("the dashboard isn't running", "hangar service install")
}

func TestPausedConfigWriterKeepsItsLock(t *testing.T) {
	env := hangar.Env{Dir: t.TempDir()}
	synctest.Test(t, func(t *testing.T) {
		err := updateConfig(env, func(c *config) error {
			old := time.Now().Add(-time.Minute)
			if err := os.Chtimes(lockPath(env), old, old); err != nil {
				return err
			}
			start := time.Now()
			unlock, err := lockConfig(env)
			if err == nil {
				unlock()
				t.Fatal("a second writer took the paused writer's lock")
			}
			if elapsed := time.Since(start); elapsed != 5*time.Second {
				t.Fatalf("the second writer waited %v, want 5s", elapsed)
			}
			c.Port = 8080
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	if got := loadConfig(env).Port; got != 8080 {
		t.Fatalf("the paused writer saved port %d, want 8080", got)
	}
}

// A device pairs while hangar unpair runs. The change that waits for config.lock must start from
// what the other saved, or the unpaired device comes back.
func TestAChangeToPairingsWaitsForTheOtherAndKeepsIt(t *testing.T) {
	env, d := configSetup(t)
	write(t, configPath(env), `{"port": 4747, "share": {"name": "box.tail1234.ts.net", "https": 443, "port": 1, "devices": [{"name": "iPhone", "hash": "a"}]}}`)
	unlock, err := lockConfig(env)
	if err != nil {
		t.Fatal(err)
	}
	paired := make(chan error)
	go func() {
		paired <- changePairing(env, d, func(pairing *server.Pairing) error {
			pairing.Devices = append(pairing.Devices, server.Device{Name: "Mac", Hash: "b"})
			return nil
		})
	}()
	// While the lock is held, hangar unpair saves its change.
	time.Sleep(50 * time.Millisecond)
	write(t, configPath(env), `{"port": 4747, "share": {"name": "box.tail1234.ts.net", "https": 443, "port": 1}}`)
	unlock()
	if err := <-paired; err != nil {
		t.Fatal(err)
	}
	devices := loadConfig(env).Share.Devices
	if len(devices) != 1 || devices[0].Name != "Mac" {
		t.Errorf("the pairing should keep the unpair it waited for and add only itself: %+v", devices)
	}
}

// The owner left a typo in config.json. No change may replace it, or the record of what
// Tailscale forwards is lost before the owner can fix the typo and try again.
func TestNoChangeReplacesAConfigItCannotRead(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	useApp(t, filepath.Join(t.TempDir(), "no Tailscale app"))
	for _, broken := range []string{
		`{"port": 4747, "share": {"name": "box.tail1234.ts.net", "https": 443, "port": 4747},}`,
		`{"port": 4747, "share": {"name": "box.tail1234.ts.net", "https": "8443", "port": 4747}}`,
	} {
		env, d := configSetup(t)
		if err := os.WriteFile(configPath(env), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := stopSharing(env, io.Discard); err == nil {
			t.Error("share --off went ahead with a config.json it couldn't read")
		}
		if err := changePairing(env, d, func(*server.Pairing) error { return nil }); err == nil {
			t.Error("a pairing change went ahead with a config.json it couldn't read")
		}
		if got := read(t, configPath(env)); got != broken {
			t.Errorf("config.json is now %s", got)
		}
	}
}

// The Tailscale app for macOS puts no tailscale on PATH until the owner installs its command line.
func TestShareUsesTheMacAppWhenPATHHasNoTailscale(t *testing.T) {
	env, d, tailscaleDir, _ := sharingWorld(t)
	app := filepath.Join(t.TempDir(), "Tailscale")
	// Like the app, it acts as tailscale only when told to.
	cli := strings.Replace(standIn, "#!/bin/sh\n", "#!/bin/sh\n[ \"$TAILSCALE_BE_CLI\" = 1 ] || { echo opened the app >&2; exit 1; }\n", 1)
	if err := os.WriteFile(app, []byte(cli), 0o700); err != nil {
		t.Fatal(err)
	}
	useApp(t, app)
	cat, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(cat, filepath.Join(bin, "cat")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	if err := share(env, d, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); !strings.Contains(calls, "serve --bg --https=443") {
		t.Errorf("share didn't reach Tailscale through the app:\n%s", calls)
	}
	write(t, filepath.Join(tailscaleDir, "serve.json"), "not json")
	want := app + " serve --https=443 --set-path=/ off"
	if err := stopSharing(env, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("share --off should name the app's command to run by hand, %q, got %v", want, err)
	}
}

// On Linux after a fresh install, only Tailscale's operator may change what it serves. Its own
// advice, sudo tailscale serve, would make a forward that hangar share then won't take over.
func TestShareNamesOnlyTheOperatorStepWhenTailscaleDeniesAChange(t *testing.T) {
	env, d, tailscaleDir, _ := sharingWorld(t)
	denied := filepath.Join(tailscaleDir, "denied")
	write(t, denied, "")
	before := loadConfig(env)
	err := share(env, d, []string{"--https", "8443"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "Run sudo tailscale set --operator=$USER once, then run hangar share --https 8443") || strings.Contains(err.Error(), "sudo tailscale serve") {
		t.Errorf("share should name only the operator step and the same port, got %v", err)
	}
	if !reflect.DeepEqual(loadConfig(env), before) {
		t.Errorf("a denied share changed the config:\n%s", read(t, configPath(env)))
	}
	// What Tailscale serves after a denial says nothing, so share mustn't read it then.
	calls := strings.Split(strings.TrimSpace(read(t, filepath.Join(tailscaleDir, "calls"))), "\n")
	if last := calls[len(calls)-1]; !strings.HasPrefix(last, "serve --bg") {
		t.Errorf("share asked Tailscale %q after the denial", last)
	}

	if err := os.Remove(denied); err != nil {
		t.Fatal(err)
	}
	if err := share(env, d, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	write(t, denied, "")
	err = stopSharing(env, io.Discard)
	want := "Run sudo tailscale set --operator=$USER once, then stop it with: tailscale serve --https=443 --set-path=/ off"
	if !errors.As(err, new(stillForwarded)) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "sudo tailscale serve") {
		t.Errorf("share --off should name the operator step and the command to run by hand, %q, got %v", want, err)
	}
}

func configSetup(t *testing.T) (hangar.Env, *hangar.Hangar) {
	t.Helper()
	env := hangar.Env{Dir: t.TempDir()}
	write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"old"}`)
	d, err := hangar.Open(env)
	if err != nil {
		t.Fatal(err)
	}
	return env, d
}

func TestOldDashboardCannotWriteTheNewSetupsConfig(t *testing.T) {
	env, old := configSetup(t)
	handler := newServer(env, old, nil).Handler()
	write(t, configPath(env), `{"share":{"code":{"expires":"2099-01-01T00:00:00Z"}}}`)
	attempt := func() {
		request := httptest.NewRequest(http.MethodPost, "https://example.test/pair", strings.NewReader(`{"code":"wrong"}`))
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}
	synctest.Test(t, func(t *testing.T) {
		if err := old.WithSetupLock(func() error {
			attempt()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if loadConfig(env).Share.Code.Wrong != 1 {
			t.Fatal("the current dashboard should count one wrong code during a sync")
		}
		before := read(t, configPath(env))
		// Replace the setup after the request starts but before it gets config.lock.
		unlock, err := lockConfig(env)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			attempt()
			close(done)
		}()
		synctest.Wait()
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
		unlock()
		<-done
		if read(t, configPath(env)) != before {
			t.Fatal("the old dashboard spent a pairing attempt on the new setup")
		}
	})
}

func TestSharingCommandsDoNotWaitForSync(t *testing.T) {
	env, d, _, _ := sharingWorld(t)
	write(t, configPath(env), `{"share":{"name":"example.test","https":443,"devices":[{"name":"phone"}]}}`)
	if err := d.WithSetupLock(func() error {
		if err := pair(env, d, io.Discard); err != nil {
			return err
		}
		return share(env, d, []string{"--off"}, io.Discard)
	}); err != nil {
		t.Fatal(err)
	}
	if loadConfig(env).Share != nil {
		t.Fatal("browser access waited for the network sync")
	}
}

func TestReplacementStopsPendingSharingCommands(t *testing.T) {
	env, d := configSetup(t)
	write(t, configPath(env), `{"share":{"devices":[{"name":"phone"}]}}`)
	synctest.Test(t, func(t *testing.T) {
		unlock, err := d.LockService()
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- pair(env, d, io.Discard) }()
		synctest.Wait()
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
		unlock()
		if err := <-done; err == nil || !strings.Contains(err.Error(), "set up again") {
			t.Fatalf("wanted the replacement check, got %v", err)
		}
	})
}
