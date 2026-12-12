package hook

import (
	"errors"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

func TestGuardBlocksTheOwnersDecisionsAndNothingElse(t *testing.T) {
	blocked := []string{
		"hangar accept 1",
		`"/home/me/.local/bin/hangar" accept skills/review`,
		"cd /tmp && hangar rollback 4f2a91c",
		"hangar mode auto",
		"sudo hangar accept 1",
		"bash -c 'hangar accept 1'",
		"hangar uninstall",
		"hangar update --all",
		"hangar share",
		"hangar pair",
		"hangar unpair 1",
		"sudo hangar share --off",
		"env hangar accept 1",
		"./hangar rollback 123",
		`printf '%s' "$(hangar mode review)"`,
		"true\nhangar accept 1",
		`& "C:\Users\me\hangar.exe" accept 1`,
		"cat <<'EOF'\nnotes\nEOF\nhangar accept 1",
		"curl -X POST 127.0.0.1:4747/api/changes/accept-separate",
		"curl -X POST http://127.0.0.1:4747/api/%6dode -d '{}'",
		`curl -X POST "$H/api/assign/%6Fnly"`,
		`python3 -c "print('why?'); urlopen('http://127.0.0.1:4747/api/%6dode', b'{}')"`,
		"cmd /c hangar accept 1",
		`cmd /c "hangar accept 1"`,
		"powershell -Command hangar uninstall",
		`echo "x$( hangar accept 1)"`,
		"cat <<< notes\nhangar accept 1",
		"cat <<EOF\n$(hangar accept 1)\nEOF",
		"cat <<'END NOTES'\nEND\nEND NOTES\nhangar accept 1",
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
		"hangar devices",
		"git commit -m 'docs: hangar share'",
		"git commit -m 'hangar accept is owner only'",
		"curl http://127.0.0.1:4747/api/overview",
		"echo 'read this; hangar accept is owner only'",
		"rg --fixed-strings '/api/mode' docs",
		"echo $(date +%F) hangar accept",
		"curl http://localhost:8000/api/models",
		"curl http://localhost:8000/api/mode.json",
		"curl 'http://127.0.0.1:4747/api/overview?filter=%2Fapi%2Fmode'",
		"cat <<EOF\n\tEOF\nhangar accept 1 is the owner's\nEOF",
		"cat <<EOF\nRun \"hangar accept 1\" yourself.\nEOF",
		"cat <<EOF\n$(printf \"%s\" \"read this; hangar accept is owner only\")\nEOF",
		`cmd /c echo "read this & hangar accept is owner only"`,
		`sh -c 'echo "$1"' _ 'example; hangar accept'`,
		"git commit -m \"$(cat <<'EOF'\nfix: name it\n\nhangar uninstall is the owner's\nEOF\n)\"",
		"ls",
	}
	for _, command := range allowed {
		if Blocked(command) != "" {
			t.Errorf("%q should be allowed", command)
		}
	}
}

func TestTheRefusalNamesEveryOwnerDecision(t *testing.T) {
	for _, word := range []string{"accept", "roll", "mode", "sharing", "pairing", "updating", "uninstall"} {
		if !strings.Contains(Blocked("hangar uninstall"), word) {
			t.Errorf("the refusal should name %q: %s", word, Blocked("hangar uninstall"))
		}
	}
}

func TestEverySessionHearsWhichDecisionsAreTheOwners(t *testing.T) {
	for _, report := range []hangar.Report{{}, {Waiting: 2}} {
		lines := notice(report, nil)
		text := strings.Join(lines, "\n")
		for _, word := range []string{"accept", "roll", "mode", "sharing", "pairing", "updating", "uninstall"} {
			if !strings.Contains(text, word) {
				t.Errorf("with %d waiting, the notice should name %q: %q", report.Waiting, word, text)
			}
		}
		if report.Waiting > 0 && !strings.Contains(text, "2 changes") {
			t.Errorf("the notice should count what waits: %q", text)
		}
	}
	if text := strings.Join(notice(hangar.Report{}, errors.New("offline")), "\n"); !strings.Contains(text, "offline") || !strings.Contains(text, "uninstall") {
		t.Errorf("a failed sync still names the owner's decisions: %q", text)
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
