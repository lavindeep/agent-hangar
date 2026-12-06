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

// SessionStart syncs, so a session never starts on old instructions, then returns the lines
// the agent reads: one per thing that needs the owner, and the decisions it must leave to
// them. Codex and Antigravity sessions carry no marker the command line can see, so this
// notice is how their agents learn the rule.
func SessionStart(d *hangar.Hangar) []string {
	return notice(d.Sync())
}

const ownerRule = "Agent Hangar: accepting or rolling back a change, switching the mode, and uninstalling Agent Hangar are the owner's decisions. " +
	"Do not make them yourself or look for another way to do them. Tell the owner when something waits for them."

func notice(report hangar.Report, err error) []string {
	if err != nil {
		return []string{fmt.Sprintf("Agent Hangar couldn't sync this machine: %v.", err), ownerRule}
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
			"Agent Hangar: %d %s waiting for the owner's review in the Agent Hangar dashboard, and won't reach other machines until accepted.",
			report.Waiting, noun))
	}
	return append(lines, ownerRule)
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

// Accepting, rolling back, switching modes and uninstalling are the owner's decisions. The
// command line also refuses them without a terminal, so this guard is the second of two
// checks, and its message is the instruction an agent needs.
const refusal = "Agent Hangar guard: accepting or rolling back a change, switching the mode, and uninstalling Agent Hangar are the owner's decisions, and an agent must not make them. " +
	"Tell the owner what is waiting and that they can review it in the Agent Hangar dashboard. Do not look for another way to do it."

// ownerPath is a dashboard route that makes an owner's decision.
const ownerPath = `/api/(?:changes/accept|changes/accept-separate|history/rollback|mode|assign/instructions|assign/only|import/files|import/link)(?:$|[^\w/.-])`

var (
	ownerRoute = regexp.MustCompile(ownerPath)
	// ownerURL is an owner route with a host or scheme before it, so a script that builds a
	// request, like python -c "urlopen('http://localhost:4747/api/mode')", is caught too.
	ownerURL    = regexp.MustCompile(`(?i)(?:://|localhost|127\.0\.0\.1|::1)[^\s'"]*` + ownerPath)
	shellScript = regexp.MustCompile(`^(?:-[a-zA-Z]*c|/[cC]|-[cC]ommand)$`)
	wrappers    = set("sudo", "env", "command", "exec", "nohup", "time")
	// keywords open a command without being its program, like the do in a for loop.
	keywords  = set("if", "then", "else", "elif", "while", "until", "do", "{", "!")
	xargsLong = set("--arg-file", "--delimiter", "--max-args", "--max-chars", "--max-procs", "--process-slot-var")
	shells    = set("sh", "bash", "zsh", "dash", "ksh", "fish", "pwsh", "powershell", "cmd")
	// Windows shells read the rest of the line as the script. POSIX shells read one argument.
	restIsScript = set("pwsh", "powershell", "cmd")
	requestTools = set("curl", "wget", "http", "https", "xh", "invoke-webrequest", "iwr", "invoke-restmethod", "irm")
)

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, name := range names {
		m[name] = true
	}
	return m
}

// Blocked returns why an agent may not run command, or "" when it may. It reads the command
// the way a shell does, so hangar counts only where a command starts, and text inside a
// quoted argument, like a commit message, is data.
func Blocked(command string) string {
	for _, words := range commands(command, 0) {
		if ownerDecision(words) {
			return refusal
		}
	}
	return ""
}

func ownerDecision(words []string) bool {
	for _, word := range words {
		if ownerURL.MatchString(word) {
			return true
		}
	}
	for len(words) > 0 && (wrappers[program(words[0])] || keywords[words[0]] || strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	name, args := program(words[0]), words[1:]
	switch {
	case name == "hangar" && len(args) > 0:
		switch strings.ToLower(args[0]) {
		case "accept", "rollback", "uninstall":
			return true
		case "mode":
			return len(args) > 1 && (strings.EqualFold(args[1], "auto") || strings.EqualFold(args[1], "review"))
		}
	case shells[name]:
		for i, arg := range args {
			if shellScript.MatchString(arg) && i+1 < len(args) {
				if rest := args[i+1:]; restIsScript[name] && len(rest) > 1 {
					return ownerDecision(rest)
				}
				return Blocked(args[i+1]) != ""
			}
		}
	case name == "eval":
		return Blocked(strings.Join(args, " ")) != ""
	case name == "xargs":
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			if xargsValue(args[0]) && len(args) > 1 {
				args = args[1:]
			}
			args = args[1:]
		}
		return ownerDecision(args)
	case requestTools[name]:
		for _, arg := range args {
			if ownerRoute.MatchString(arg) {
				return true
			}
		}
	}
	return false
}

// xargsValue reports whether an xargs option, GNU or BSD, takes the next word as its value.
// In a run of short options, the first that takes a value takes the rest of the word, so
// -rn takes the next word and -Iid doesn't.
func xargsValue(option string) bool {
	if strings.HasPrefix(option, "--") {
		return xargsLong[option]
	}
	for i, letter := range option[1:] {
		switch {
		case strings.ContainsRune("eil", letter):
			return false
		case strings.ContainsRune("adEIJLnPRSs", letter):
			return i == len(option)-2
		}
	}
	return false
}

// program is the name a command runs, without its folder or .exe.
func program(word string) string {
	word = strings.ToLower(word[strings.LastIndexAny(word, `/\`)+1:])
	return strings.TrimSuffix(word, ".exe")
}

// hereBody is the quote state of a here-document body under an unquoted delimiter. It
// expands like text in double quotes, but a double quote in it is just a character.
const hereBody rune = -1

// commands splits a shell command line into its simple commands, each a list of words with
// the quotes removed. Command substitutions, $(...) and backticks, count as commands of their
// own, even inside double quotes. A redirection and its file are left out, as the shell
// leaves them out of the command it runs. A here-document's body is data, apart from the
// substitutions in a body whose delimiter isn't quoted, which the shell runs. A backslash
// escapes only a quote, a backslash, a dollar sign, a backtick or a space, so a Windows path
// keeps its backslashes.
func commands(line string, quote rune) [][]string {
	type frame struct {
		quote, close rune
		words        []string
		word         string
		target       bool
	}
	type heredoc struct {
		name           string
		quoted, indent bool
	}
	var (
		all       [][]string
		words     []string
		word      strings.Builder
		in        bool // a word has started, even an empty quoted one
		outer     []frame
		delimiter []heredoc // here-documents whose bodies start at the next line
		target    bool      // the next word is a redirection's file
		literal   = true    // the word has only plain characters, so digits in it can name a descriptor
	)
	endWord := func() {
		if in && !target {
			words = append(words, word.String())
		}
		target = target && !in
		word.Reset()
		in, literal = false, true
	}
	endCommand := func() {
		endWord()
		target = false
		if len(words) > 0 {
			all = append(all, words)
		}
		words = nil
	}
	runes := []rune(line)
	at := func(i int) rune {
		if i < len(runes) {
			return runes[i]
		}
		return 0
	}
	for i := 0; i < len(runes); i++ {
		c, next := runes[i], at(i+1)
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '\\' && strings.ContainsRune(`"'\$`+"` ", next) && (quote == 0 || next != '\'' && next != ' '):
			word.WriteRune(next)
			in, literal = true, false
			i++
		case c == '$' && next == '(' || c == '`' && (len(outer) == 0 || outer[len(outer)-1].close != '`' || quote != 0):
			close := ')'
			if c == '`' {
				close = '`'
			} else {
				i++
			}
			outer = append(outer, frame{quote, close, words, word.String(), target})
			words, quote, in, target, literal = nil, 0, false, false, true
			word.Reset()
		case quote == 0 && len(outer) > 0 && c == outer[len(outer)-1].close:
			endCommand()
			f := outer[len(outer)-1]
			outer = outer[:len(outer)-1]
			quote, words, in, target, literal = f.quote, f.words, true, f.target, false
			word.WriteString(f.word)
		case quote == '"' || quote == hereBody:
			if c == quote {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote = c
			in, literal = true, false
		case c == '<' && next == '<' && at(i+2) == '<':
			endWord()
			i += 2
		case c == '<' && next == '<':
			endWord()
			i += 2
			doc := heredoc{indent: at(i) == '-'}
			for at(i) == '-' || at(i) == ' ' || at(i) == '\t' {
				i++
			}
			var name strings.Builder
			var q rune
			for ; i < len(runes) && (q != 0 || !strings.ContainsRune(" \t\r\n;&|()<>", runes[i])); i++ {
				switch r := runes[i]; {
				case q == 0 && (r == '\'' || r == '"'):
					q, doc.quoted = r, true
				case r == q:
					q = 0
				case q == 0 && r == '\\':
					doc.quoted = true
				default:
					name.WriteRune(r)
				}
			}
			doc.name = name.String()
			delimiter = append(delimiter, doc)
			i--
		case c == '<' || c == '>' || c == '&' && next == '>':
			if literal && word.Len() > 0 && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				in = false
			}
			endWord()
			for strings.ContainsRune("<>&|", at(i+1)) {
				i++
			}
			target = true
		case c == '\n' && len(delimiter) > 0:
			endCommand()
			for _, doc := range delimiter {
				var body strings.Builder
				for i < len(runes) {
					end := i + 1
					for end < len(runes) && runes[end] != '\n' {
						end++
					}
					text := strings.TrimRight(string(runes[i+1:end]), "\r")
					i = end
					if doc.indent {
						text = strings.TrimLeft(text, "\t")
					}
					if text == doc.name {
						break
					}
					body.WriteString(text + "\n")
				}
				if !doc.quoted {
					all = append(all, commands(body.String(), hereBody)...)
				}
			}
			delimiter = nil
		case strings.ContainsRune(";&|()\n", c):
			endCommand()
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		default:
			word.WriteRune(c)
			in = true
		}
	}
	endCommand()
	return all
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
