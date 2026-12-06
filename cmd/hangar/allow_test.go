package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/server"
)

func TestOnlyTheOwnerAllowsANameAndAnyoneCanTakeOneAway(t *testing.T) {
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
	// A test has no terminal, as an agent's command doesn't.
	if err := run([]string{"allow", "evil.example"}); err == nil || !strings.Contains(err.Error(), "owner's decision") {
		t.Fatalf("allow without a person at a terminal should be refused, got %v", err)
	}
	config := filepath.Join(root, "hangar", "config.json")
	if err := os.WriteFile(config, []byte(`{"port": 4747, "hosts": ["box1.ts.net", "Box1.ts.net:4832", "https://box1.ts.net/", "laptop.ts.net"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"disallow", "box1.ts.net"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(config); strings.Contains(strings.ToLower(string(data)), "box1") || !strings.Contains(string(data), "laptop.ts.net") {
		t.Fatalf("disallow should remove every copy of the name and keep the others:\n%s", data)
	}
	if err := run([]string{"disallow", "box1.ts.net"}); err == nil {
		t.Fatal("disallowing a name that isn't allowed should say so")
	}
	for _, odd := range []string{"https://", "  ", "https://evil.example@box1.ts.net/"} {
		if err := run([]string{"allow", odd}); err == nil || !strings.Contains(err.Error(), "isn't a machine name") {
			t.Fatalf("allowing %q, which isn't a plain name, should say so, got %v", odd, err)
		}
	}
	if err := run([]string{"disallow", "[::1]:4747"}); err == nil || !strings.Contains(err.Error(), "always answers to ::1") {
		t.Fatalf("taking away a name of this machine should say the dashboard keeps answering to it, got %v", err)
	}

	// allow saves AllowedName of what the owner typed, so that has to read back as itself.
	for _, typed := range []string{"https://Box1.ts.net/", "[FD7A:0::1]:4747", "fd7a::1", "build_box.home"} {
		if saved := server.AllowedName(typed); saved == "" || server.AllowedName(saved) != saved {
			t.Errorf("allow %s would save %q, which reads back as %q", typed, saved, server.AllowedName(saved))
		}
	}
	if err := os.WriteFile(config, []byte(`{"port": 4747, "hosts": ["fd7a::1"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"disallow", "[FD7A::1]:4747"}); err != nil {
		t.Fatalf("disallow should remove the IPv6 address allow saved: %v", err)
	}
	if data, _ := os.ReadFile(config); strings.Contains(string(data), "fd7a") {
		t.Fatalf("disallow should remove fd7a::1 from the list:\n%s", data)
	}
}
