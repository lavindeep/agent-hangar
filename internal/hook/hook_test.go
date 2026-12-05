package hook

import (
	"strings"
	"testing"
)

func TestGuardBlocksTheOwnersDecisionsAndNothingElse(t *testing.T) {
	blocked := []string{
		"hangar accept 1",
		`"/home/me/.local/bin/hangar" accept skills/review`,
		"cd /tmp && hangar rollback 4f2a91c",
		"hangar mode auto",
		"sudo hangar accept 1",
		"bash -c 'hangar accept 1'",
		`curl -X POST http://127.0.0.1:4747/api/changes/accept -d '{"ids":["x"]}'`,
	}
	for _, command := range blocked {
		if Blocked(command) == "" {
			t.Errorf("%q should be blocked", command)
		}
	}
	allowed := []string{
		"hangar changes",
		"hangar diff 1",
		"hangar discard 1",
		"hangar mode",
		"git commit -m 'hangar accept is owner only'",
		"curl http://127.0.0.1:4747/api/overview",
		"ls",
	}
	for _, command := range allowed {
		if Blocked(command) != "" {
			t.Errorf("%q should be allowed", command)
		}
	}
}

func TestGuardSpeaksEachToolsContract(t *testing.T) {
	text, toStderr, code := Guard([]byte(`{"tool_input": {"command": "hangar accept 1"}}`), "claude")
	if code != 2 || !toStderr || !strings.Contains(text, "owner") {
		t.Errorf("Claude Code and Codex block on exit code 2 with the reason on stderr, got %d %v %q", code, toStderr, text)
	}
	text, toStderr, code = Guard([]byte(`{"toolCall": {"args": {"CommandLine": "hangar accept 1"}}}`), "antigravity")
	if code != 0 || toStderr || !strings.Contains(text, `"decision":"deny"`) {
		t.Errorf("Antigravity reads a deny decision from stdout, got %d %v %q", code, toStderr, text)
	}
	if text, _, code := Guard([]byte(`{"toolCall": {"args": {"CommandLine": "ls"}}}`), "antigravity"); text != "" || code != 0 {
		t.Errorf("an allowed command prints nothing, got %q", text)
	}
	if _, _, code := Guard([]byte("not json"), "claude"); code != 0 {
		t.Error("a guard that can't read its input must allow the command")
	}
}
