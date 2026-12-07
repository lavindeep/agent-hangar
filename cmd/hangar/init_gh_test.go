package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ghStandIn is a gh for repo create. It makes a local bare repository and prints its address,
// with an update notice on stderr as gh can. A taken file makes it refuse the way GitHub
// refuses a name the account already has, a broken file makes it fail on its own config, and a
// silent file makes it print nothing.
const ghStandIn = `#!/bin/sh
dir=$GH_STANDIN
echo "$*" >> "$dir/calls"
[ "$1 $2" = "repo create" ] || { echo "the stand-in doesn't know: $*" >&2; exit 1; }
echo "A new release of gh is available: 2.0.0 → 3.0.0" >&2
if [ -f "$dir/broken" ]; then
	echo "failed to read configuration: open $dir/config already exists" >&2
	exit 1
fi
if [ -f "$dir/taken" ]; then
	echo "GraphQL: Name already exists on this account (createRepository)" >&2
	exit 1
fi
[ -f "$dir/silent" ] && exit 0
git init --quiet --bare "$dir/$3.git" && echo "$dir/$3.git"
`

// ghMachine is a pretend machine with the stand-in gh on PATH. Its init runs hangar init with
// no address and returns what it printed.
func ghMachine(t *testing.T, root, name string) (gh string, init func() (string, error)) {
	t.Helper()
	home := filepath.Join(root, name)
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"HANGAR_DIR": filepath.Join(home, "hangar"), "GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	gh = filepath.Join(root, "gh")
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(gh, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(ghStandIn), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_STANDIN", gh)
	// A temporary folder that can't run programs would let the real gh create a repository.
	if found, err := exec.LookPath("gh"); err != nil || found != filepath.Join(bin, "gh") {
		t.Fatalf("the stand-in gh isn't the one that runs: %s %v", found, err)
	}
	return gh, func() (string, error) {
		t.Helper()
		out, err := os.CreateTemp(root, "out")
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		stdout := os.Stdout
		os.Stdout = out
		defer func() { os.Stdout = stdout }()
		runErr := run([]string{"init", "--no-service"})
		data, _ := os.ReadFile(out.Name())
		return string(data), runErr
	}
}

// The first machine's init names the command for the others. A second machine, whose account
// already has the repository, is sent to the library that exists, not to make another.
func TestInitWithoutAnAddressLeadsTheOtherMachinesToTheSameLibrary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in gh is a shell script")
	}
	root := t.TempDir()
	gh, first := ghMachine(t, root, "alpha")
	text, err := first()
	if err != nil {
		t.Fatal(err)
	}
	address := filepath.Join(gh, "agent-hangar-library.git")
	if !strings.Contains(text, "Created the private repository "+address+"\nOn each other machine, run: hangar init "+address+"\n") {
		t.Errorf("the first init should name the library and the command for the other machines:\n%s", text)
	}

	if err := os.WriteFile(filepath.Join(gh, "taken"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, second := ghMachine(t, root, "beta")
	_, err = second()
	if err == nil || !strings.Contains(err.Error(), "hangar status") || !strings.Contains(err.Error(), "gh repo view agent-hangar-library --json url") ||
		strings.Contains(err.Error(), "Create an empty private repository") {
		t.Errorf("a second machine, or a first one whose earlier init stopped, should be sent to the library that exists, got: %v", err)
	}
	// Any other failure keeps the advice to make a repository, with gh's own words.
	if err := os.WriteFile(filepath.Join(gh, "broken"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = second()
	if err == nil || !strings.Contains(err.Error(), "failed to read configuration") || !strings.Contains(err.Error(), "Create an empty private repository") {
		t.Errorf("another gh failure should keep the usual advice, got: %v", err)
	}
}

// When gh prints no address, init says so instead of crashing.
func TestInitWithoutAnAddressStopsWhenGhPrintsNoAddress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in gh is a shell script")
	}
	root := t.TempDir()
	gh, init := ghMachine(t, root, "alpha")
	if err := os.WriteFile(filepath.Join(gh, "silent"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := init(); err == nil || !strings.Contains(err.Error(), "hangar init <address>") {
		t.Errorf("init should say how to go on when gh prints no address, got: %v", err)
	}
}

// Without gh, init still offers the way to join a library that exists, not only a new one.
func TestInitWithoutAnAddressOrGhNamesBothWays(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the folder of programs is built with a symlink")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	ghMachine(t, root, "alpha")
	bin := filepath.Join(root, "git only")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if _, err := exec.LookPath("gh"); err == nil {
		t.Fatal("gh is still on PATH")
	}
	err = run([]string{"init", "--no-service"})
	if err == nil || !strings.Contains(err.Error(), "empty private git repository") || !strings.Contains(err.Error(), "hangar status") {
		t.Errorf("init without gh should name a new repository and a library that exists, got: %v", err)
	}
}
