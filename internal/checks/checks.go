// Package checks holds the tests every change passes before it can be accepted
// without a person, and before its content leaves the machine.
package checks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// File is one file of a change as it is on the machine.
type File struct {
	Path    string
	Content []byte
}

type secretPattern struct {
	what string
	re   *regexp.Regexp
}

// Formats that are keys by construction. A generic "looks random" rule would flag hashes
// and ids in ordinary skills, and a check that cries wolf gets switched off.
var secretPatterns = []secretPattern{
	{"an Anthropic API key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{"an OpenAI API key", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{32,}`)},
	{"a GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"an npm token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{"a GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})`)},
	{"an AWS access key", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{"a Google API key", regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}\b`)},
	{"a Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"a Tailscale key", regexp.MustCompile(`\btskey-[a-z]+-[A-Za-z0-9-]{16,}`)},
	{"a Stripe key", regexp.MustCompile(`\b[rs]k_live_[A-Za-z0-9]{20,}`)},
	{"a password or token assignment", regexp.MustCompile(`(?i)(?:\b|_)(?:api[_-]?key|secret|token|password|passwd)\b["']?\s*[:=]\s*["'][A-Za-z0-9+/_\-]{24,}["']`)},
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
		for number, line := range strings.Split(string(file.Content), "\n") {
			for _, pattern := range secretPatterns {
				if pattern.re.MatchString(line) {
					return fmt.Sprintf("%s line %d looks like %s", file.Path, number+1, pattern.what)
				}
			}
		}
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
