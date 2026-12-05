// Package hook is what the agent tools run: a line at session start that says what needs
// the owner, and a guard that keeps agents from making the owner's decisions.
package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

// SessionStart syncs, so a session never starts on old instructions, then returns one
// line per thing that needs the owner. It returns nothing when all is well.
func SessionStart(d *hangar.Hangar) []string {
	report, err := d.Sync()
	if err != nil {
		return []string{fmt.Sprintf("Agent Hangar couldn't sync this machine: %v.", err)}
	}
	var lines []string
	for _, problem := range report.Problems {
		lines = append(lines, "Agent Hangar: "+problem)
	}
	if report.Waiting > 0 {
		noun := "changes on this machine are"
		if report.Waiting == 1 {
			noun = "change on this machine is"
		}
		lines = append(lines, fmt.Sprintf(
			"Agent Hangar: %d %s waiting for the owner's review, and won't reach other machines until accepted. "+
				"Only the owner accepts changes, in the Agent Hangar dashboard. Tell them it is waiting. Do not accept it yourself.",
			report.Waiting, noun))
	}
	return lines
}

// WriteSessionStart prints the lines the way the tool expects them.
func WriteSessionStart(out io.Writer, tool string, lines []string) {
	if tool == "antigravity" {
		payload := map[string]any{}
		if len(lines) > 0 {
			payload["injectSteps"] = []any{map[string]any{"systemMessage": map[string]any{"systemMessage": strings.Join(lines, "\n")}}}
		}
		_ = json.NewEncoder(out).Encode(payload)
		return
	}
	for _, line := range lines {
		fmt.Fprintln(out, line)
	}
}

// Accepting, rolling back and switching modes are the owner's decisions. The command line
// also refuses them without a terminal, so this guard is the second of two checks, and
// its message is the instruction an agent needs.
//
// The command pattern matches hangar only where a command starts: at the beginning, after
// a separator, after a wrapper like sudo, or as the script given to a shell's -c. Text
// inside a quoted argument, like a commit message, is data and is left alone.
var (
	ownerCommand = regexp.MustCompile(`(?i)(?:^|[;&|(\n]|-c\s+["'])\s*(?:(?:sudo|env|command|exec|nohup|time)\s+)*["']?(?:[^\s"';&|]*[/\\])?hangar(?:\.exe)?["']?\s+(?:accept|rollback|mode\s+(?:auto|review))\b`)
	ownerRequest = regexp.MustCompile(`/api/(?:changes/accept|history/rollback|mode|assign/|import/)`)
)

const refusal = "Agent Hangar guard: accepting a change, rolling one back and switching modes are the owner's decisions, and an agent must not make them. " +
	"Tell the owner what is waiting and that they can review it in the Agent Hangar dashboard. Do not look for another way to do it."

// Blocked returns why an agent may not run command, or "" when it may.
func Blocked(command string) string {
	if ownerCommand.MatchString(command) || ownerRequest.MatchString(command) {
		return refusal
	}
	return ""
}

// Guard reads a tool's pre-command hook input and decides. It returns the text to print,
// whether that text goes to stderr, and the exit code. A guard that breaks allows the
// command, because a broken guard must not block every command.
func Guard(input []byte, tool string) (text string, toStderr bool, code int) {
	var event map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(input), "\xef\xbb\xbf")), &event); err != nil {
		return "", false, 0
	}
	command := ""
	if tool == "antigravity" {
		call, _ := event["toolCall"].(map[string]any)
		args, _ := call["args"].(map[string]any)
		command, _ = args["CommandLine"].(string)
	} else {
		toolInput, _ := event["tool_input"].(map[string]any)
		command, _ = toolInput["command"].(string)
	}
	reason := Blocked(command)
	if reason == "" {
		return "", false, 0
	}
	if tool == "antigravity" {
		// Antigravity reads a decision from stdout. It prints nothing to allow.
		payload, _ := json.Marshal(map[string]string{"decision": "deny", "reason": reason})
		return string(payload), false, 0
	}
	return reason, true, 2
}
