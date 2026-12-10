package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
	"github.com/lavindeep/agent-hangar/internal/server"
)

func TestOpenFindsThisMachinesDashboardAndNothingElse(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME decides the home folder only outside Windows")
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
	d, err := hangar.Open(env)
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "{}") }))
	defer other.Close()
	ours := httptest.NewServer(server.New(d, nil, nil, nil).Handler())
	defer ours.Close()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closed.Close()
	port := func(address string) string { return address[strings.LastIndex(address, ":")+1:] }
	// No browser opener on PATH, so a successful open prints the address instead.
	t.Setenv("PATH", t.TempDir())

	write(t, configPath(env), `{"port": `+port(other.URL)+`}`)
	if err := run([]string{"open"}); err == nil {
		t.Error("another web server on the configured port isn't Agent Hangar")
	}
	write(t, configPath(env), `{"port": `+port(closed.Addr().String())+`}`)
	write(t, servePortPath(env), port(ours.URL))
	if err := run([]string{"open"}); err != nil {
		t.Errorf("open should find hangar serve --port %s: %v", port(ours.URL), err)
	}

	// With no display, such as over ssh, open names the address and how to reach it.
	if runtime.GOOS != "linux" {
		return
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	out, err := os.CreateTemp(root, "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout := os.Stdout
	os.Stdout = out
	err = run([]string{"open"})
	os.Stdout = stdout
	text, _ := os.ReadFile(out.Name())
	if err != nil || !strings.Contains(string(text), "127.0.0.1:"+port(ours.URL)+", on this machine only") || !strings.Contains(string(text), "ssh -L") {
		t.Errorf("open with no display should give the address and how to reach it: %v\n%s", err, text)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
