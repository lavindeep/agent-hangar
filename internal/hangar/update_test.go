package hangar

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func serviceMachine(t *testing.T, w *world) *machine { return runningMachine(t, w, "beta") }

func runningMachine(t *testing.T, w *world, name string) *machine {
	t.Helper()
	b := w.machine(name, nil)
	b.env.Exe, b.env.Version = b.path("bin/hangar"), "0.9.0"
	write(t, b.env.Exe, "old")
	b.must(os.Chmod(b.env.Exe, 0o755))
	b.ListenForUpdates()
	b.live.client = &http.Client{Transport: releaseServer(t, nil)}
	b.sync()
	return b
}

func TestUpdatesReachOnlyConfirmedDashboards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pretend release is a shell script")
	}
	w := newWorld(t)
	a, b := w.machine("alpha", nil), serviceMachine(t, w)
	offline := runningMachine(t, w, "gamma")
	restarted := runningMachine(t, w, "delta")
	a.env.Version = "0.9.0"
	// A CLI from a newer directory must not claim the dashboard is current.
	hook, err := Open(b.env)
	b.must(err)
	hook.env.Version = "0.10.0"
	_, err = hook.Sync()
	b.must(err)
	a.env.Now = func() time.Time { return b.env.Now().Add(-45 * time.Second) }
	old := updateRef(b.MachineID()) + rand.Text() + "/0.10.0"
	run(t, w.remote, "git", "update-ref", old, "refs/heads/main")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var output strings.Builder
		done := make(chan error, 1)
		asked := make(chan string, 1)
		proceed := make(chan struct{})
		go func() {
			done <- a.updateAll(ctx, "0.10.0", &output, func(peers string) error {
				asked <- peers
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-proceed:
					return nil
				}
			}, func() error { return fmt.Errorf("local read-only install") })
		}()
		synctest.Wait()
		time.Sleep(60 * time.Second)
		b.RemoteChanged(ctx)
		restarted.RemoteChanged(ctx)
		time.Sleep(5 * time.Second)
		// Delta's report changes but the crashed dashboard's reply stays in Git.
		dead := restarted.live
		restarted.ListenForUpdates()
		restarted.sync()
		time.Sleep(2 * time.Second)
		// An unrelated report needs refreshing while alpha's sync holds the lock.
		unlock, err := a.lock()
		a.must(err)
		restarted.ListenForUpdates()
		restarted.sync()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		unlock()
		if len(asked) == 0 || <-asked != "beta" {
			t.Fatal("only beta should be on the list")
		}

		// Simulate a crash during the prompt. The old replies stay in Git.
		crashed := b.live
		b.ListenForUpdates()
		b.live.client = &http.Client{Transport: releaseServer(t, nil)}
		b.sync()
		b.RemoteChanged(ctx)
		offline.RemoteChanged(ctx)
		if !offline.WaitingForUpdate() {
			t.Fatal("gamma should have answered after discovery")
		}
		close(proceed)
		synctest.Wait()
		b.RemoteChanged(ctx)
		offline.RemoteChanged(ctx)
		if !b.Updated() || offline.Updated() {
			t.Fatal("the update must reach only beta's current dashboard")
		}
		b.StopUpdates()
		offline.StopUpdates()
		b.env.Version = "0.10.0"
		b.ListenForUpdates()
		b.sync()
		if err := <-done; err == nil || !strings.Contains(err.Error(), "local read-only") || !strings.Contains(output.String(), "Updated beta") || !strings.Contains(output.String(), "Skipped gamma") {
			t.Errorf("unexpected result: %v, %s", err, output.String())
		}
		for _, session := range []*liveUpdate{crashed, dead} {
			for _, reply := range session.waiting {
				run(t, w.remote, "git", "update-ref", "-d", reply.ready)
			}
		}
	})
	run(t, w.remote, "git", "update-ref", "-d", old)
	if refs := run(t, w.remote, "git", "for-each-ref", "refs/hangar-live", "refs/hangar/requests"); refs != "" {
		t.Errorf("left requests: %s", refs)
	}
	offline.sync()
}

func TestLiveInvitationsCantInstallOrReplay(t *testing.T) {
	w := newWorld(t)
	b := serviceMachine(t, w)
	ref := updateRef(b.MachineID()) + rand.Text() + "/0.10.0"
	run(t, w.remote, "git", "update-ref", ref, "refs/heads/main")
	// Git can reject one reply while publishing the other.
	rejected := rand.Text()
	run(t, w.remote, "git", "config", "receive.hideRefs", readyRef(rejected))
	run(t, w.remote, "git", "update-ref", updateRef(b.MachineID())+rejected+"/0.10.0", "refs/heads/main")
	b.RemoteChanged(t.Context())
	if len(b.live.waiting) != 1 || b.live.waiting[ref].grant == "" {
		t.Fatal("must keep exactly the reply Git published")
	}
	grant := b.live.waiting[ref].grant
	b.StopUpdates()
	run(t, w.remote, "git", "update-ref", grant, "refs/heads/main")
	// Coming back online must not retry a failed request.
	if b.checkUpdate(t.Context(), "hash\t"+ref) != "" || b.WaitingForUpdate() || b.Updated() {
		t.Fatal("an invitation appeared as a file change or replayed")
	}
	// A restarted session can answer discovery, but an earlier grant cannot authorize it.
	b.ListenForUpdates()
	b.live.client = &http.Client{Transport: releaseServer(t, nil)}
	b.RemoteChanged(t.Context())
	if next := b.live.waiting[ref].grant; next == grant || next == "" {
		t.Fatal("a restarted dashboard should need a new reply")
	}
	b.RemoteChanged(t.Context())
	b.StopUpdates()
	if b.read("bin/hangar") != "old" {
		t.Fatal("a new session used an old request")
	}
}

func TestAnUpdateStopsIfTheRequestGoesAway(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pretend release is a shell script")
	}
	w := newWorld(t)
	b := serviceMachine(t, w)
	ref := grantRef(rand.Text(), rand.Text())
	run(t, w.remote, "git", "update-ref", ref, "refs/heads/main")
	b.live.client = &http.Client{Transport: releaseServer(t, func() {
		run(t, w.remote, "git", "update-ref", "-d", ref)
	})}
	if err := b.receiveUpdate(t.Context(), "0.10.0", ref); err == nil || !strings.Contains(err.Error(), "no longer active") || b.read("bin/hangar") != "old" {
		t.Fatalf("published after the sender stopped: %v", err)
	}
}

type fakeGitHub func(*http.Request) (*http.Response, error)

func (f fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func releaseServer(t *testing.T, download func()) fakeGitHub {
	asset := "hangar-" + strings.ReplaceAll(runtime.GOOS, "darwin", "macos") + "-" + runtime.GOARCH
	const content = "#!/bin/sh\necho hangar 0.10.0\n"
	return func(r *http.Request) (*http.Response, error) {
		body := content
		switch r.URL.String() {
		case "https://api.github.com/repos/lavindeep/agent-hangar/releases/latest":
			body = fmt.Sprintf(`{"tag_name":"v0.10.0","assets":[{"name":%q,"digest":"sha256:%x"}]}`, asset, sha256.Sum256([]byte(content)))
		case "https://github.com/lavindeep/agent-hangar/releases/download/v0.10.0/" + asset:
			if download != nil {
				download()
			}
		default:
			t.Errorf("unexpected download %s", r.URL)
			return nil, context.Canceled
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}
