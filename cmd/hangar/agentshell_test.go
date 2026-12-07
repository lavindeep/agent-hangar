package main

import (
	"os"
	"strings"
	"testing"
)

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
	if tool := agentTool(); tool != "" {
		t.Fatalf("a shell with none of the agent tools' variables should be the owner's, got %s", tool)
	}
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
