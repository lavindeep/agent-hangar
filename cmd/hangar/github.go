package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// libraryName is the repository hangar init uses, on the account the GitHub CLI is signed in to.
const libraryName = "agent-hangar-library"

type githubRepo struct {
	IsPrivate     bool   `json:"isPrivate"`
	NameWithOwner string `json:"nameWithOwner"`
	URL           string `json:"url"`
	SSHURL        string `json:"sshUrl"`
}

// githubLibrary finds agent-hangar-library on the account the GitHub CLI is signed in to, and
// creates it when it isn't there, so every machine ends up on the same library. It returns the
// address in the protocol the GitHub CLI uses for git.
func githubLibrary() (string, error) {
	login, said, err := gh("api", "user", "--jq", ".login")
	var exit *exec.ExitError
	switch {
	// Signed out, gh exits with status 4. When GitHub refuses its token, gh api reports HTTP 401.
	case errors.As(err, &exit) && exit.ExitCode() == 4, err != nil && strings.Contains(said, "(HTTP 401)"):
		return "", fmt.Errorf("the GitHub CLI isn't signed in, or GitHub refused its sign-in. The GitHub CLI said: %s\n"+
			"Sign in with gh auth login, or replace the token in GH_TOKEN or GITHUB_TOKEN if you set one, and run hangar init again. %s", said, addressInstead)
	case err != nil || login == "":
		return "", fmt.Errorf("couldn't ask GitHub which account the GitHub CLI is signed in to. The GitHub CLI said: %s\n"+
			"Run hangar init again once GitHub answers. %s", said, addressInstead)
	}
	// The full name, so a repository of the same name in an organisation never matches.
	full := login + "/" + libraryName
	repo, found, err := viewGitHubRepo(full)
	if err != nil {
		return "", err
	}
	if !found {
		if _, said, err := gh("repo", "create", libraryName, "--private", "--description", "My agent setup, kept in step by Agent Hangar"); err != nil {
			if strings.Contains(said, "Name already exists on this account") {
				return "", errors.New("your GitHub account already has a repository named agent-hangar-library, so you may already have a library. " +
					"On a machine that has Agent Hangar, hangar status prints its address. If no machine has it yet, gh repo view agent-hangar-library --json url prints it. " +
					"Then run here: hangar init <address>. If another machine has just created it, run hangar init again")
			}
			return "", fmt.Errorf("couldn't create a private GitHub repository named agent-hangar-library. The GitHub CLI said: %s\n"+
				"Create an empty private repository yourself and run: hangar init <address>", said)
		}
		if repo, found, err = viewGitHubRepo(full); err != nil {
			return "", err
		} else if !found {
			return "", fmt.Errorf("created %s, but the GitHub CLI can't find it yet. Run hangar init again in a moment", full)
		}
		fmt.Printf("Created the private repository %s. On each other machine, run hangar init with the GitHub CLI signed in to %s.\n", full, login)
	}
	if !repo.IsPrivate {
		return "", fmt.Errorf("%s is public, and Agent Hangar would upload your files to it. Make it private, or give the address of another private repository: hangar init <address>", full)
	}
	address := repo.URL
	// Ask about the host the repository was found on, which may be GitHub Enterprise.
	host := "github.com"
	if parsed, err := url.Parse(repo.URL); err == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
	}
	if protocol, _, _ := gh("config", "get", "git_protocol", "-h", host); protocol == "ssh" {
		address = repo.SSHURL
	}
	fmt.Printf("Using %s for the library, on the GitHub account %s.\n", address, login)
	return address, nil
}

// addressInstead is the way past the GitHub CLI. It names the library first, so a machine that
// joins doesn't start a second library.
const addressInstead = "Or give an address: on a machine joining your library, run hangar init <address> " +
	"with the address hangar status prints on a machine that has Agent Hangar. " +
	"On your first machine, give the address of an empty private repository"

// viewGitHubRepo reads a repository by its full name. found is false when it doesn't exist.
func viewGitHubRepo(full string) (repo githubRepo, found bool, err error) {
	out, said, err := gh("repo", "view", full, "--json", "isPrivate,nameWithOwner,url,sshUrl")
	switch {
	case err != nil && strings.Contains(said, "Could not resolve to a Repository"):
		return repo, false, nil
	case err != nil:
		return repo, false, fmt.Errorf("couldn't look for %s on GitHub. The GitHub CLI said: %s\nRun hangar init again once GitHub answers. %s", full, said, addressInstead)
	}
	if err := json.Unmarshal([]byte(out), &repo); err != nil || repo.URL == "" || repo.SSHURL == "" {
		return repo, false, fmt.Errorf("couldn't read the GitHub CLI's answer about %s: %s", full, out)
	}
	// GitHub answers for a renamed or moved repository under its new name, which may be an organisation's.
	if !strings.EqualFold(repo.NameWithOwner, full) {
		return repo, false, fmt.Errorf("%s was renamed or moved to %s. To use it, give its address: hangar init <address>", full, repo.NameWithOwner)
	}
	return repo, true, nil
}

// gh runs the GitHub CLI and returns what it printed on stdout and stderr, trimmed.
func gh(args ...string) (out, said string, err error) {
	var stdout, stderr strings.Builder
	command := exec.Command("gh", args...)
	command.Stdout, command.Stderr = &stdout, &stderr
	err = command.Run()
	return strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()), err
}
