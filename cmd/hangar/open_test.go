package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestServePublishesTheAssignedPort(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/9")
	for _, blocked := range []string{"", "serve.port", "config.guard"} {
		env, d := configSetup(t)
		if blocked != "" {
			testutil.NoError(t, os.Mkdir(filepath.Join(env.Dir, blocked), 0o700))
		}
		var out, warnings strings.Builder
		listener, err := listenDashboard(env, d, []string{"--port", "0"}, &out, &warnings)
		testutil.NoError(t, err)
		addr := listener.Addr().(*net.TCPAddr)
		listener.Close()
		url := "http://" + addr.String()
		if addr.Port == 0 || !addr.IP.IsLoopback() || !strings.Contains(out.String(), url) {
			t.Errorf("expected the bound address %s, got %q", url, out.String())
		}
		if blocked == "config.guard" {
			if _, err := os.Stat(servePortPath(env)); !os.IsNotExist(err) {
				t.Errorf("serve wrote its port without the guard: %v", err)
			}
		}
		if blocked != "" {
			if !strings.Contains(warnings.String(), "hangar open") || !strings.Contains(warnings.String(), url) || !strings.Contains(warnings.String(), "ssh -L 14747:"+addr.String()) {
				t.Errorf("missing warning and address: %q", warnings.String())
			}
		} else if data, err := os.ReadFile(servePortPath(env)); err != nil || string(data) != fmt.Sprint(addr.Port) || warnings.Len() != 0 {
			t.Errorf("saved port %q, error %v, warnings %q", data, err, warnings.String())
		}
	}
}

func TestServeRefusesAStaleSetupWithoutTheConfigGuard(t *testing.T) {
	env, d := configSetup(t)
	testutil.NoError(t, os.Mkdir(filepath.Join(env.Dir, "config.guard"), 0o700))
	write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"new"}`)
	var out, warnings strings.Builder
	listener, err := listenDashboard(env, d, []string{"--port", "0"}, &out, &warnings)
	if listener != nil {
		listener.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "set up again") || out.Len() != 0 || warnings.Len() != 0 {
		t.Fatalf("expected only a stale setup error, got %v, %q, %q", err, out.String(), warnings.String())
	}
}

func TestIdleDashboardReleasesItsPortWhenTheSetupChanges(t *testing.T) {
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	testutil.InitRemote(t, remote)
	env := hangar.Env{Home: filepath.Join(root, "home"), Dir: filepath.Join(root, "hangar"), Host: "alpha", OS: runtime.GOOS, Now: time.Now}
	d, err := hangar.Init(env, remote, "")
	testutil.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- serve(env, d, []string{"--port", "0"}) }()
	// Wait for the first sync, then replace only the identity. No watched files
	// change and no browser requests wake the dashboard.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(env.Dir, "state.json")); err == nil {
			break
		}
		testutil.Require(t, !time.Now().After(deadline), "the dashboard never finished its first scan")
	}
	port := read(t, servePortPath(env))
	testutil.NoError(t, d.WithSetupLock(func() error {
		write(t, filepath.Join(env.Dir, "machine.json"), `{"id":"replacement"}`)
		return nil
	}))
	select {
	case err := <-done:
		testutil.NoError(t, err)
	case <-time.After(6 * time.Second):
		t.Fatal("the old dashboard kept running")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	testutil.NoError(t, err)
	listener.Close()
}

func TestOpenFindsThisMachinesDashboardAndNothingElse(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	env, err := hangar.DefaultEnv(version)
	testutil.NoError(t, err)
	d, err := hangar.Open(env)
	testutil.NoError(t, err)
	for _, value := range []string{"-1", "65536", "abc"} {
		testutil.CheckError(t, run([]string{"serve", "--port", value}), "0 to 65535")
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "{}") }))
	defer other.Close()
	ours := httptest.NewServer(server.New(d, nil, nil, nil).Handler())
	defer ours.Close()
	// Break the connection while retaining the port so another process can't answer.
	missing := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer missing.Close()
	port := func(address string) string { return address[strings.LastIndex(address, ":")+1:] }
	// SSH can have a display, even when the browser belongs on another computer.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SSH_CONNECTION", "192.0.2.1 10000 192.0.2.2 22")
	t.Setenv("DISPLAY", ":1")

	write(t, configPath(env), `{"port": `+port(other.URL)+`}`)
	write(t, servePortPath(env), port(missing.URL))
	if err := run([]string{"open"}); err == nil || !strings.Contains(err.Error(), port(other.URL)) ||
		!strings.Contains(err.Error(), port(missing.URL)) || !strings.Contains(err.Error(), "hangar serve") {
		t.Errorf("open should name both failed ports and how to start the dashboard: %v", err)
	}
	write(t, configPath(env), `{"port": `+port(ours.URL)+`}`)
	if got, err := dashboardPort(env, d); err != nil || fmt.Sprint(got) != port(ours.URL) {
		t.Errorf("open should fall back to the configured port: %d %v", got, err)
	}
	write(t, configPath(env), `{"port": `+port(missing.URL)+`}`)
	write(t, servePortPath(env), port(ours.URL))

	checkTunnel := func() {
		t.Helper()
		text, err := capture(t, []string{"open"})
		if err != nil || !strings.Contains(text, "127.0.0.1:"+port(ours.URL)+", on this machine only") || !strings.Contains(text, "ssh -L 14747:127.0.0.1:"+port(ours.URL)) {
			t.Errorf("open should forward the running dashboard's port: %v\n%s", err, text)
		}
	}
	checkTunnel()
	if runtime.GOOS == "linux" {
		for _, key := range []string{"SSH_CONNECTION", "SSH_TTY", "SSH_CLIENT", "DISPLAY", "WAYLAND_DISPLAY"} {
			t.Setenv(key, "")
		}
		checkTunnel()
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	testutil.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
