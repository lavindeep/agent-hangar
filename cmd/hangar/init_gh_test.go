package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ghStandIn is a GitHub CLI signed in as sam, for the calls hangar init makes. Its repositories
// are local bare ones: url is the https one, and sshUrl reaches the same folder by another name.
// It prints an update notice on stderr, as gh can. Files in $GH_STANDIN change what it does:
// signedout, public, protocol (its git_protocol), hidden (view finds nothing, so create meets
// the existing repository), moved (view answers for a repository that moved to an organisation),
// offline (nothing reaches GitHub), refused (GitHub refuses the token), viewfails (only view
// can't reach it), and broken (create fails on gh's own config).
const ghStandIn = `#!/bin/sh
dir=$GH_STANDIN
echo "$*" >> "$dir/calls"
echo "A new release of gh is available: 2.0.0 → 3.0.0" >&2
repo="$dir/https/sam/agent-hangar-library.git"
case "$*" in
"api user --jq .login")
	if [ -f "$dir/offline" ]; then printf 'error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com\n' >&2; exit 1; fi
	if [ -f "$dir/refused" ]; then echo '{"message":"Bad credentials","status":"401"}'; echo "gh: Bad credentials (HTTP 401)" >&2; exit 1; fi
	if [ -f "$dir/signedout" ]; then echo "gh: To use GitHub CLI in automation, set the GH_TOKEN environment variable." >&2; exit 4; fi
	echo sam ;;
"config get git_protocol -h github.com") cat "$dir/protocol" 2>/dev/null || echo https ;;
"repo view sam/agent-hangar-library --json isPrivate,nameWithOwner,url,sshUrl")
	if [ -f "$dir/viewfails" ]; then echo "error connecting to api.github.com" >&2; exit 1; fi
	if [ ! -d "$repo" ] || [ -f "$dir/hidden" ]; then
		echo "GraphQL: Could not resolve to a Repository with the name 'sam/agent-hangar-library'. (repository)" >&2
		exit 1
	fi
	private=true
	if [ -f "$dir/public" ]; then private=false; fi
	name=sam/agent-hangar-library
	if [ -f "$dir/moved" ]; then name=acme/agent-hangar-library; fi
	printf '{"isPrivate":%s,"nameWithOwner":"%s","sshUrl":"%s","url":"%s"}\n' "$private" "$name" "$dir/ssh/sam/agent-hangar-library.git" "$repo" ;;
"repo create agent-hangar-library --private --description "*)
	if [ -f "$dir/broken" ]; then echo "failed to read configuration: open $dir/config already exists" >&2; exit 1; fi
	if [ -d "$repo" ]; then echo "GraphQL: Name already exists on this account (createRepository)" >&2; exit 1; fi
	mkdir -p "$dir/https/sam" && git init --quiet --bare "$repo" && echo "$repo" ;;
*) echo "the stand-in doesn't know: $*" >&2; exit 1 ;;
esac
`

// ghMachine is a pretend machine with the stand-in gh first on PATH. Its hangar runs one
// command and returns what it printed. The stand-in's folder is shared by every machine.
func ghMachine(t *testing.T, root, name string) (gh string, hangar func(args ...string) (string, error)) {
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
	for _, dir := range []string{filepath.Join(gh, "https"), bin} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("https", filepath.Join(gh, "ssh")); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(ghStandIn), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_STANDIN", gh)
	// A temporary folder that can't run programs would let the real gh look or create.
	if found, err := exec.LookPath("gh"); err != nil || found != filepath.Join(bin, "gh") {
		t.Fatalf("the stand-in gh isn't the one that runs: %s %v", found, err)
	}
	return gh, func(args ...string) (string, error) {
		t.Helper()
		out, err := os.CreateTemp(root, "out")
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		stdout := os.Stdout
		os.Stdout = out
		defer func() { os.Stdout = stdout }()
		runErr := run(args)
		data, _ := os.ReadFile(out.Name())
		return string(data), runErr
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// With the GitHub CLI signed in, the first machine creates the library and every other machine
// finds it, so no address is carried between them.
func TestInitWithoutAnAddressPutsEveryMachineOnTheSameLibrary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in gh is a shell script")
	}
	root := t.TempDir()
	gh, alpha := ghMachine(t, root, "alpha")
	https := filepath.Join(gh, "https", "sam", "agent-hangar-library.git")
	text, err := alpha("init", "--no-service", "--name", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Created the private repository sam/agent-hangar-library. On each other machine, run hangar init with the GitHub CLI signed in to sam.\n"+
		"Using "+https+" for the library, on the GitHub account sam.\n") {
		t.Errorf("the first init should create the library and name the account and address:\n%s", text)
	}

	_, beta := ghMachine(t, root, "beta")
	if text, err = beta("init", "--no-service", "--name", "beta"); err != nil || strings.Contains(text, "Created") {
		t.Fatalf("a second machine should join without creating anything: %v\n%s", err, text)
	}
	if text, _ = beta("status"); !strings.Contains(text, "alpha ") || !strings.Contains(text, "beta (this machine)") {
		t.Errorf("both machines should share one library:\n%s", text)
	}
	calls, _ := os.ReadFile(filepath.Join(gh, "calls"))
	if strings.Count(string(calls), "repo create") != 1 || !strings.Contains(string(calls), "repo view sam/agent-hangar-library ") {
		t.Errorf("init should look the library up by its full name and create it once:\n%s", calls)
	}
}

// A machine whose GitHub CLI uses ssh for git gets the ssh address, so a machine with only an
// SSH key can clone.
func TestInitWithoutAnAddressUsesTheGitHubCLIsProtocol(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in gh is a shell script")
	}
	root := t.TempDir()
	gh, alpha := ghMachine(t, root, "alpha")
	if err := os.WriteFile(filepath.Join(gh, "protocol"), []byte("ssh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ssh := filepath.Join(gh, "ssh", "sam", "agent-hangar-library.git")
	if text, err := alpha("init", "--no-service"); err != nil || !strings.Contains(text, "Using "+ssh+" for the library") {
		t.Fatalf("init should use the ssh address: %v\n%s", err, text)
	}
	if text, _ := alpha("status"); !strings.Contains(text, ssh) {
		t.Errorf("the machine should record the ssh address:\n%s", text)
	}
}

// Each way the GitHub CLI can't give a usable library stops init with what to do next.
func TestInitWithoutAnAddressStopsWhereTheGitHubCLICantHelp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in gh is a shell script")
	}
	root := t.TempDir()
	gh, alpha := ghMachine(t, root, "alpha")
	check := func(file, want, wrong string) {
		t.Helper()
		touch(t, filepath.Join(gh, file))
		defer os.Remove(filepath.Join(gh, file))
		if _, err := alpha("init", "--no-service"); err == nil || !strings.Contains(err.Error(), want) || (wrong != "" && strings.Contains(err.Error(), wrong)) {
			t.Errorf("with %s, init should say %q, got: %v", file, want, err)
		}
	}
	check("signedout", "Sign in with gh auth login", "")
	check("refused", "Sign in with gh auth login", "")
	check("offline", "Run hangar init again once GitHub answers", "gh auth login")
	// A joining machine is pointed at its library before an empty repository.
	check("offline", "joining your library, run hangar init <address> with the address hangar status prints", "")
	check("viewfails", "Run hangar init again", "gh auth login")
	check("broken", "Create an empty private repository yourself", "")
	if err := exec.Command("git", "init", "--quiet", "--bare", filepath.Join(gh, "https", "sam", "agent-hangar-library.git")).Run(); err != nil {
		t.Fatal(err)
	}
	check("public", "Make it private", "")
	check("moved", "moved to acme/agent-hangar-library", "")
	// The repository appears between the look and the create, as when two machines race.
	check("hidden", "gh repo view agent-hangar-library --json url", "Create an empty private repository")
	if _, err := os.Stat(filepath.Join(os.Getenv("HANGAR_DIR"), "library")); err == nil {
		t.Error("a refused init should leave no library behind")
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
	if err == nil || !strings.Contains(err.Error(), "empty private git repository") || !strings.Contains(err.Error(), "hangar status") || !strings.Contains(err.Error(), "agent-hangar-library") {
		t.Errorf("init without gh should name a new repository and a library that exists, got: %v", err)
	}
}
