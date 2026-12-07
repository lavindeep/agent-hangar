package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

// standIn is a tailscale that answers from files in $TAILSCALE_STANDIN and lists each call in
// its calls file. Like the real one, serve replaces whatever "/" forwarded to before, and a
// serve that Tailscale declines still exits 0.
const standIn = `#!/bin/sh
dir=$TAILSCALE_STANDIN
echo "$*" >> "$dir/calls"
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
	dashboard := httptest.NewServer(server.New(d, nil, func() []string { return loadConfig(env).Hosts }).Handler())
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
	t.Setenv("TAILSCALE_STANDIN", tailscaleDir)
	write(t, filepath.Join(tailscaleDir, "status.json"), `{"BackendState": "Running", "Self": {"DNSName": "Box.tail1234.ts.net."}}`)
	write(t, filepath.Join(tailscaleDir, "serve.json"), `{}`)
	return env, d, tailscaleDir, port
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
	for _, args := range [][]string{{"share"}, {"share", "--off"}} {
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

func TestShareServesTheDashboardOnTheTailnetAndOffUndoesOnlyThat(t *testing.T) {
	env, d, tailscaleDir, port := sharingWorld(t)
	write(t, configPath(env), `{"port": 4747, "hosts": ["laptop.home"]}`)
	answers := func(host string) bool {
		r, _ := http.NewRequest("GET", "http://127.0.0.1:"+port+"/api/overview", nil)
		r.Host = host
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	}

	var out bytes.Buffer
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
	if !answers("box.tail1234.ts.net") {
		t.Error("after share, the dashboard should answer to the tailnet name")
	}

	// A second share finds everything in place and asks Tailscale for nothing new.
	if err := share(env, d, nil, &out); err != nil {
		t.Fatalf("sharing twice should work: %v", err)
	}
	if again := read(t, filepath.Join(tailscaleDir, "calls")); strings.Count(again, "serve --bg") != 1 {
		t.Errorf("a second share shouldn't serve again:\n%s", again)
	}
	if err := share(env, d, []string{"--https", "8443"}, &out); err == nil || !strings.Contains(err.Error(), "hangar share --off") {
		t.Errorf("sharing at a second address should say to stop the first: %v", err)
	}

	// Tailscale can't be asked. The name goes anyway, and a second share --off finishes the job.
	serving := read(t, filepath.Join(tailscaleDir, "serve.json"))
	os.Remove(filepath.Join(tailscaleDir, "serve.json"))
	if err := share(env, d, []string{"--off"}, &out); err == nil || !strings.Contains(err.Error(), "tailscale serve --https=443 --set-path=/ off") {
		t.Errorf("share --off should say how to stop Tailscale by hand when it can't: %v", err)
	}
	if answers("box.tail1234.ts.net") {
		t.Error("the dashboard should refuse the tailnet name even when Tailscale couldn't be asked")
	}
	write(t, filepath.Join(tailscaleDir, "serve.json"), serving)

	out.Reset()
	if err := share(env, d, []string{"--off"}, &out); err != nil {
		t.Fatal(err)
	}
	if calls := read(t, filepath.Join(tailscaleDir, "calls")); !strings.Contains(calls, "serve --https=443 --set-path=/ off\n") {
		t.Errorf("share --off should remove the one path it added:\n%s", calls)
	}
	if answers("box.tail1234.ts.net") {
		t.Error("after share --off, the dashboard should refuse the tailnet name")
	}
	if !answers("laptop.home") {
		t.Error("share --off should leave a name the owner allowed themselves")
	}
	if config := read(t, configPath(env)); strings.Contains(config, "share") {
		t.Errorf("share --off should forget what it set up:\n%s", config)
	}
	if err := share(env, d, []string{"--off"}, &out); err != nil || !strings.Contains(out.String(), "isn't shared") {
		t.Errorf("a second share --off should say there is nothing to stop: %v\n%s", err, out.String())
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
	write(t, configPath(env), `{"port": 4747, "hosts": ["laptop.home"]}`)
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
	write(t, configPath(env), `{"port": 4747, "hosts": ["laptop.home", "Box.tail1234.ts.net"]}`)
	before = loadConfig(env)
	refused("a name the owner allowed", "hangar disallow box.tail1234.ts.net")
	write(t, configPath(env), `{"port": 4747, "hosts": ["laptop.home"]}`)
	before = loadConfig(env)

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
