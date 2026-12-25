// Package checks holds the tests every change passes before it can be accepted
// without a person, and before its content leaves the machine.
package checks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// File is one file of a change as it is on the machine.
type File struct {
	Path    string
	Content []byte
}

// secretPattern pairs an expression with mayMatch, a cheap test that is true for every text
// the expression matches. The expressions are slow, so they run only where mayMatch is true.
type secretPattern struct {
	what     string
	mayMatch func(text string) bool
	re       *regexp.Regexp
}

// Formats that are keys by construction. A generic "looks random" rule would flag hashes
// and ids in ordinary skills, and a check that cries wolf gets switched off.
var secretPatterns = []secretPattern{
	{"an Anthropic API key", anyOf("sk-ant-"), regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{"an OpenAI API key", anyOf("sk-"), regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{32,}`)},
	{"a GitLab token", anyOf("glpat-"), regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"an npm token", anyOf("npm_"), regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{"a GitHub token", anyOf("ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"), regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})`)},
	{"an AWS access key", anyOf("AKIA", "ASIA"), regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{"a Google API key", anyOf("AIza"), regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}\b`)},
	{"a Slack token", anyOf("xoxa-", "xoxb-", "xoxp-", "xoxr-", "xoxs-"), regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"a Tailscale key", anyOf("tskey-"), regexp.MustCompile(`\btskey-[a-z]+-[A-Za-z0-9-]{16,}`)},
	{"a Stripe key", anyOf("rk_live_", "sk_live_"), regexp.MustCompile(`\b[rs]k_live_[A-Za-z0-9]{20,}`)},
	{"a password or token assignment", hasLongQuotedValue, regexp.MustCompile(`(?i)\b(?:api[_-]?key|secret|token|password|passwd)\b["']?\s*[:=]\s*["'][A-Za-z0-9+/_\-]{24,}["']`)},
}

func anyOf(literals ...string) func(string) bool {
	return func(text string) bool {
		return slices.ContainsFunc(literals, func(literal string) bool { return strings.Contains(text, literal) })
	}
}

// hasLongQuotedValue is true when two quotes have 24 or more bytes between them that could
// all be part of a key. Every byte outside ASCII counts, because (?i) makes [A-Za-z] match
// U+017F (long s) and U+212A (Kelvin sign) too.
func hasLongQuotedValue(text string) bool {
	quoted, length := false, 0
	for i := range len(text) {
		switch c := text[i]; {
		case c == '"' || c == '\'':
			if quoted && length >= 24 {
				return true
			}
			quoted, length = true, 0
		case 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
			c == '+' || c == '/' || c == '_' || c == '-' || c >= utf8.RuneSelf:
			length++
		default:
			quoted = false
		}
	}
	return false
}

// privateKey is a private key's first line followed by key material, so a document that
// shows only the first line passes. The line breaks may be escaped, as in a JSON string, and
// headers such as Proc-Type may come before the material.
var privateKey = regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----(?:\s|\\[nr])*` +
	`(?:[A-Za-z-]+: [^\n\\]*(?:\r?\n|\\[nr])(?:\s|\\[nr])*)*[A-Za-z0-9+/]{40,}`)

// Secret returns a sentence naming the first thing in files that looks like a secret,
// or "" when nothing does. The sentence never quotes the secret.
func Secret(files []File) string {
	for _, file := range files {
		if bytes.IndexByte(file.Content, 0) >= 0 {
			continue // binary
		}
		if at := privateKey.FindIndex(file.Content); at != nil {
			return fmt.Sprintf("%s line %d looks like a private key", file.Path, bytes.Count(file.Content[:at[0]], []byte("\n"))+1)
		}
		if reason := secretLine(file.Path, string(file.Content)); reason != "" {
			return reason
		}
	}
	return ""
}

// secretLine checks text line by line. It takes about a kilobyte of whole lines at a time and
// runs only the patterns that may match somewhere in them, because no line can match a
// pattern whose mayMatch is false for the block that holds the line.
func secretLine(path, text string) string {
	above := 0 // lines before this block
	for text != "" {
		size := len(text)
		if size > 1024 {
			if end := strings.IndexByte(text[1024:], '\n'); end >= 0 {
				size = 1024 + end + 1
			}
		}
		block := text[:size]
		text = text[size:]
		var possible []secretPattern
		for _, pattern := range secretPatterns {
			if pattern.mayMatch(block) {
				possible = append(possible, pattern)
			}
		}
		if len(possible) > 0 {
			for number, line := range strings.Split(block, "\n") {
				for _, pattern := range possible {
					if pattern.re.MatchString(line) {
						return fmt.Sprintf("%s line %d looks like %s", path, above+number+1, pattern.what)
					}
				}
			}
		}
		above += strings.Count(block, "\n")
	}
	return ""
}

// Frontmatter returns the top-level `key: value` pairs from a Markdown file's YAML header.
func Frontmatter(content []byte) map[string]string {
	fields := map[string]string{}
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return fields
	}
	for index := 1; index < len(lines); index++ {
		line := lines[index]
		if strings.TrimSpace(line) == "---" {
			break
		}
		key, value, found := strings.Cut(line, ":")
		if !found || key == "" || strings.ContainsAny(key[:1], " \t#-") {
			continue
		}
		value = strings.TrimSpace(value)
		// A folded or literal block: join the indented lines that follow.
		if value == ">" || value == "|" || value == ">-" || value == "|-" {
			var parts []string
			for index+1 < len(lines) && (strings.HasPrefix(lines[index+1], " ") || strings.HasPrefix(lines[index+1], "\t")) {
				index++
				parts = append(parts, strings.TrimSpace(lines[index]))
			}
			value = strings.Join(parts, " ")
		}
		fields[strings.TrimSpace(key)] = strings.Trim(value, `"'`)
	}
	return fields
}

// SkillFormat returns a sentence saying what is wrong with a skill folder, or "" when it
// is one an agent tool can load. skillFile is the content of its SKILL.md, nil when missing.
func SkillFormat(skillFile []byte) string {
	if skillFile == nil {
		return "It has no SKILL.md, so no agent tool can load it"
	}
	fields := Frontmatter(skillFile)
	var missing []string
	for _, key := range []string{"name", "description"} {
		if fields[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fmt.Sprintf("SKILL.md has no %s in its header, so agent tools may skip it", strings.Join(missing, " or "))
	}
	return ""
}

// SettingsFormat returns a sentence saying why a shared settings file can't be applied, or ""
// when every machine can read it. A .json file must hold one JSON object, and a .toml file
// must be valid TOML.
func SettingsFormat(path string, content []byte) string {
	switch {
	case strings.HasSuffix(path, ".json"):
		var object map[string]json.RawMessage
		if json.Unmarshal(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf")), &object) != nil || object == nil {
			return path + " isn't a JSON object, so no machine can apply it"
		}
	case strings.HasSuffix(path, ".toml"):
		if toml.Unmarshal(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf")), &map[string]any{}) != nil {
			return path + " isn't valid TOML, so no machine can apply it"
		}
	}
	return ""
}
