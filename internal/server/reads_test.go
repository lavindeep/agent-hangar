package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

func TestTheDashboardAnswersWhileASyncWaitsOnTheRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in ssh is a shell script")
	}
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	env := hangar.Env{Home: filepath.Join(root, "home"), Dir: filepath.Join(root, "hangar"), Host: "alpha", OS: runtime.GOOS, Version: "test", Now: time.Now}
	d, err := hangar.Init(env, remote, "")
	if err != nil {
		t.Fatal(err)
	}
	// A stand-in ssh that hangs while hold exists, like a host that drops packets.
	hold, started := filepath.Join(root, "hold"), filepath.Join(root, "started")
	ssh := filepath.Join(root, "ssh")
	script := "#!/bin/sh\ntouch '" + started + "'\nwhile [ -e '" + hold + "' ]; do sleep 0.1; done\nshift\nexec sh -c \"$*\"\n"
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", filepath.Join(env.Dir, "library"), "remote", "set-url", "origin", "ssh://fakehost"+remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Setenv("GIT_SSH_COMMAND", ssh)
	t.Setenv("GIT_SSH_VARIANT", "simple")

	s := New(d, nil, func() []string { return nil })
	ctx, cancel := context.WithCancel(context.Background())
	looped := make(chan struct{})
	go func() {
		s.Loop(ctx)
		close(looped)
	}()
	defer func() {
		os.Remove(hold)
		cancel()
		<-looped
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sync never reached the repository")
		}
	}

	// skills/review isn't waiting, so its diff answers at once that there is nothing to show.
	for path, want := range map[string]int{"/api/overview": 200, "/api/changes/diff?id=" + d.MachineID() + ":skills/review": 400} {
		answered := make(chan int, 1)
		go func() {
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4747"+path, nil))
			answered <- w.Code
		}()
		select {
		case code := <-answered:
			if code != want {
				t.Errorf("%s should answer %d while a sync waits, got %d", path, want, code)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s waited for the sync, so the dashboard looks stuck", path)
		}
	}
}
