package hangar

import "testing"

// An address keeps what git needs to connect and loses what could be a secret.
func TestCleanURLKeepsAnSSHUserAndDropsTokens(t *testing.T) {
	for raw, want := range map[string]string{
		"ssh://git@github.com/you/library.git":         "ssh://git@github.com/you/library.git",
		"ssh://git:secret@example.org/you/library.git": "ssh://git@example.org/you/library.git",
		"https://ghp_token@github.com/you/library":     "https://github.com/you/library",
		"https://you:secret@github.com/you/library":    "https://github.com/you/library",
		"ftps://token@example.org/you/library.git":     "ftps://example.org/you/library.git",
		"git+ssh://git:secret@example.org/library.git": "git+ssh://git@example.org/library.git",
		"git@github.com:you/library.git":               "git@github.com:you/library.git",
		"https://git.example/team/repo?token=secret":   "https://git.example/team/repo",
		"ssh://git@git.example/team/library#secret":    "ssh://git@git.example/team/library",
		"https://github.com/you/library":               "https://github.com/you/library",
	} {
		if got := cleanURL(raw); got != want {
			t.Errorf("cleanURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
