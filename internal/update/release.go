// Package update installs only the latest stable Agent Hangar release from GitHub.
// A library can name a version, but never supplies a URL, checksum, file or command.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var Client = &http.Client{
	Timeout: 2 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("unexpected redirect while downloading Agent Hangar")
		}
		return nil
	},
}

const repo = "lavindeep/agent-hangar"

type Release struct {
	Version      string
	file, digest string
}

// Stable versions have three decimal components. Never downgrade or replace a
// development build in response to a request from another machine.
func number(v string) []int {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil
	}
	var n [3]int
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || strconv.Itoa(x) != p {
			return nil
		}
		n[i] = x
	}
	return n[:]
}

func Stable(version string) bool { return number(version) != nil }

func Newer(next, installed string) bool {
	a, b := number(next), number(installed)
	return a != nil && b != nil && slices.Compare(a, b) > 0
}

func assetName(system, arch string) string {
	if system == "windows" {
		return "hangar-windows-" + arch + ".exe"
	}
	if system == "darwin" {
		system = "macos"
	}
	return "hangar-" + system + "-" + arch
}

func get(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("couldn't download the Agent Hangar release from GitHub (%s)", response.Status)
	}
	return response.Body, nil
}

func Latest(ctx context.Context, client *http.Client) (Release, error) {
	body, err := get(ctx, client, "https://api.github.com/repos/"+repo+"/releases/latest")
	if err != nil {
		return Release{}, err
	}
	defer body.Close()
	var info struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct{ Name, Digest string }
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&info); err != nil {
		return Release{}, err
	}
	version, tag := strings.CutPrefix(info.Tag, "v")
	if !tag || info.Draft || info.Prerelease || number(version) == nil {
		return Release{}, errors.New("GitHub didn't return a stable Agent Hangar release")
	}
	file := assetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range info.Assets {
		if a.Name == file && strings.HasPrefix(a.Digest, "sha256:") && len(a.Digest) == 71 {
			return Release{version, file, a.Digest}, nil
		}
	}
	return Release{Version: version}, fmt.Errorf("release %s has no download with a SHA-256 checksum for %s/%s", version, runtime.GOOS, runtime.GOARCH)
}

// Prepare the replacement beside the running program, so publication stays on
// one volume. Callers take the setup lock only for the final replacement.
func (r Release) Stage(ctx context.Context, client *http.Client, exe string) (string, error) {
	old, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	source, err := get(ctx, client, "https://github.com/"+repo+"/releases/download/v"+r.Version+"/"+r.file)
	if err != nil {
		return "", err
	}
	defer source.Close()
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".hangar-*-"+r.file)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(tmp.Name())
		}
	}()
	sum := sha256.New()
	const maxSize = 64 << 20
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(source, maxSize+1))
	if err == nil && (n == 0 || n > maxSize || fmt.Sprintf("sha256:%x", sum.Sum(nil)) != r.digest) {
		err = errors.New("the download doesn't match GitHub's checksum. The installed copy hasn't changed")
	}
	if err == nil {
		err = tmp.Chmod(old.Mode().Perm() & 0o755)
	}
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return "", err
	}
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []byte
	for {
		out, err = exec.CommandContext(check, longPath(tmp.Name()), "version").Output()
		if !errors.Is(err, syscall.ETXTBSY) {
			break
		}
		// A concurrent fork may briefly hold the writer until it execs.
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		return "", fmt.Errorf("couldn't run the downloaded release: %w", err)
	}
	if strings.TrimSpace(string(out)) != "hangar "+r.Version {
		return "", fmt.Errorf("the download didn't run as Agent Hangar %s. The installed copy hasn't changed", r.Version)
	}
	keep = true
	return tmp.Name(), nil
}
