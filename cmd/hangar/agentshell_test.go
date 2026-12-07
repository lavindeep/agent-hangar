package main

import (
	"os"
	"testing"
)

// Codex and Antigravity can give an agent's shell a terminal, so the variable each tool
// sets in that shell has to refuse the owner's commands on its own.
func TestAShellAnAgentToolStartedIsNeverTheOwners(t *testing.T) {
	names := []string{"CLAUDECODE", "CODEX_THREAD_ID", "ANTIGRAVITY_AGENT"}
	unsetAll := func() {
		for _, name := range names {
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
	unsetAll()
	if agentShell() {
		t.Fatal("a shell with none of the agent tools' variables should be the owner's")
	}
	for _, name := range names {
		unsetAll()
		t.Setenv(name, "")
		if !agentShell() {
			t.Errorf("a shell with %s set, even empty, should count as an agent's", name)
		}
	}
}
