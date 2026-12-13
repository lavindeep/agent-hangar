package update

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Use a copy of this test binary as a native release on every CI platform.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "version":
			fmt.Println("hangar 1.10.0")
			return
		case "hold":
			_, _ = io.Copy(io.Discard, os.Stdin)
			return
		}
	}
	os.Exit(m.Run())
}

type response []byte

func (body response) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func TestVerifiedReplacement(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		root = filepath.Join(root, strings.Repeat("a", 110), strings.Repeat("b", 110))
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(root, "hangar.exe")
	const running = "1.9.0"
	payload, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, payload, 0o700); err != nil {
		t.Fatal(err)
	}
	// Keep the old image loaded during the swap, including on Windows.
	child := exec.CommandContext(t.Context(), longPath(exe), "hold")
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		if err := child.Wait(); err != nil {
			t.Error(err)
		}
	}()
	original, err := Identity(exe)
	if err != nil {
		t.Fatal(err)
	}
	asset := assetName(runtime.GOOS, runtime.GOARCH)
	client := &http.Client{Transport: response(fmt.Sprintf(`{"tag_name":"v1.10.0","assets":[{"name":%q,"digest":"sha256:%x"}]}`, asset, sha256.Sum256(payload)))}
	r, err := Latest(t.Context(), client)
	if err != nil || !Newer(r.Version, "1.9.9") {
		t.Fatalf("release %v, %v", r, err)
	}
	client.Transport = response("wrong")
	if _, err := r.Stage(t.Context(), client, exe); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("corrupt download: %v", err)
	}
	client.Transport = response(payload)
	wrong := r
	wrong.Version = "2.0.0"
	if _, err := wrong.Stage(t.Context(), client, exe); err == nil || !strings.Contains(err.Error(), "didn't run") {
		t.Errorf("wrong binary: %v", err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 || Replaced(exe, running, original) {
		t.Fatalf("failed download changed the installation: %v", entries)
	}
	staged, err := r.Stage(t.Context(), client, exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.Install(exe, staged, original, t.Context().Err); err != nil || !Replaced(exe, running, original) {
		t.Fatalf("replacement didn't signal the running process: %v", err)
	}
	if !Replaced(exe, running, nil) || Replaced(exe, r.Version, nil) {
		t.Fatal("the startup check didn't match the installed release to the running build")
	}
	if out, err := exec.CommandContext(t.Context(), longPath(exe), "version").Output(); err != nil || strings.TrimSpace(string(out)) != "hangar "+r.Version {
		t.Fatalf("couldn't start the replacement: %q %v", out, err)
	}
	if err := r.Install(exe, staged, original, t.Context().Err); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("stale install: %v", err)
	}
	current, err := Identity(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("second"), 0o700); err != nil {
		t.Fatal(err)
	}
	second := Release{Version: "2.0.0", digest: "sha256:" + checksum(staged)}
	if err := second.Install(exe, staged, current, func() error { return io.ErrClosedPipe }); err != io.ErrClosedPipe || !Replaced(exe, running, nil) {
		t.Errorf("a canceled install hid the previous release: %v", err)
	}
}

func TestOnlyNewerStableReleasesQualify(t *testing.T) {
	for _, version := range []string{"0.1.0", "1.0.0", "2.0.0-dev", "01.1.1", "2.-1.2", "2.0", "v2.0.0", "2.0.0/file"} {
		if Newer(version, "1.0.0") || Newer("2.0.0", version) != Stable(version) {
			t.Errorf("bad version comparison for %q", version)
		}
	}
	for _, body := range []string{`{"tag_name":"v1.1.0","prerelease":true}`, `{"tag_name":"v1.1.0","assets":[]}`, `{"tag_name":"nightly"}`} {
		if _, err := Latest(t.Context(), &http.Client{Transport: response(body)}); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
