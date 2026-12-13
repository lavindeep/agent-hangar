package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestUninstallRefusalNamesOnlyTheTerminal(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	for _, args := range [][]string{{"update"}, {"update", "--all"}} {
		checkCommandError(t, "person at a terminal", args...)
	}
	err := ownerOnly("uninstall")
	if err == nil || strings.Contains(err.Error(), "dashboard") || !strings.Contains(err.Error(), "at a terminal") {
		t.Fatalf("the dashboard has no uninstall, so the refusal shouldn't send the owner there: %v", err)
	}
	if !strings.Contains(usage, "keeps its files.\n                              Needs a person at a terminal.") {
		t.Fatal("hangar help doesn't say uninstall needs a person")
	}
}

// Codex and Antigravity can give an agent's shell a terminal, so the variable each tool
// sets in that shell has to refuse the owner's commands on its own, and say how to get out.
func TestAShellAnAgentToolStartedIsNeverTheOwners(t *testing.T) {
	tools := map[string]string{"CLAUDECODE": "Claude Code", "CODEX_THREAD_ID": "Codex", "ANTIGRAVITY_AGENT": "Antigravity"}
	unsetAll := func() {
		for variable := range tools {
			t.Setenv(variable, "")
			os.Unsetenv(variable)
		}
	}
	unsetAll()
	testutil.Equal(t, agentTool(), "")
	for variable, name := range tools {
		unsetAll()
		t.Setenv(variable, "")
		if tool := agentTool(); tool != name {
			t.Errorf("a shell with %s set, even empty, should be %s's, got %q", variable, name, tool)
		}
		err := ownerOnly("share")
		if err == nil || !strings.Contains(err.Error(), "started by "+name) || !strings.Contains(err.Error(), "Run it in a terminal outside "+name+".") {
			t.Errorf("the refusal in %s's shell should say why and where to run it: %v", name, err)
		}
		if err == nil || !strings.Contains(err.Error(), "If you are an agent") {
			t.Errorf("the refusal in %s's shell should still speak to the agent: %v", name, err)
		}
	}
}

func TestAskAcceptsOnlyYesEndedWithEnter(t *testing.T) {
	for _, c := range []struct{ typed, refusal string }{
		{"yes\n", ""},
		{"YES\r\n", ""},
		{"yes", `uninstall canceled. Expected "yes", received "yes" with no Enter`},
		{"\x1b[?997;1nyes\n", `uninstall canceled. Expected "yes", received "\x1b[?997;1nyes"`},
		{strings.Repeat("n", 50) + "\n", `uninstall canceled. Expected "yes", received "` + strings.Repeat("n", 40) + `..."`},
	} {
		err := ask(strings.NewReader(c.typed), io.Discard, "uninstall", "Go?")
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.refusal {
			t.Errorf("typing %q: got %q, want %q", c.typed, got, c.refusal)
		}
	}
}
