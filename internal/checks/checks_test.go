package checks

import (
	"strings"
	"testing"
)

func TestSecretFlagsKeysAndNamesTheLineWithoutQuotingIt(t *testing.T) {
	key := "ghp_" + strings.Repeat("a1B2c3", 6)
	reason := Secret([]File{{Path: "skills/deploy/SKILL.md", Content: []byte("# Deploy\n\nexport GH=" + key + "\n")}})
	if !strings.Contains(reason, "skills/deploy/SKILL.md line 3") || strings.Contains(reason, key) {
		t.Fatalf("got %q", reason)
	}
	for name, content := range map[string]string{
		"private key": "-----BEGIN OPENSSH PRIVATE KEY-----",
		"assignment":  `api_key = "` + strings.Repeat("x9", 16) + `"`,
		"aws":         "AKIAIOSFODNN7EXAMPLE",
		"tailscale":   "tskey-auth-" + strings.Repeat("k", 20),
	} {
		if Secret([]File{{Path: "f", Content: []byte(content)}}) == "" {
			t.Errorf("%s wasn't flagged", name)
		}
	}
}

func TestSecretLeavesOrdinarySkillTextAlone(t *testing.T) {
	ordinary := []string{
		"Set ANTHROPIC_API_KEY in your environment before running.",
		"commit 9f8e7d6c5b4a39281706f5e4d3c2b1a098765432 fixed it",
		"token: ${{ secrets.GITHUB_TOKEN }}",
		`password = os.environ["DB_PASSWORD"]`,
		"Use sk-ant-... as the key format.",
	}
	for _, line := range ordinary {
		if reason := Secret([]File{{Path: "f", Content: []byte(line)}}); reason != "" {
			t.Errorf("%q was flagged: %s", line, reason)
		}
	}
}

func TestSkillFormatNeedsANameAndADescription(t *testing.T) {
	if SkillFormat(nil) == "" {
		t.Error("a folder with no SKILL.md isn't a skill")
	}
	if reason := SkillFormat([]byte("---\nname: x\n---\n")); !strings.Contains(reason, "description") {
		t.Errorf("a missing description should be named, got %q", reason)
	}
	folded := "---\nname: review\ndescription: >\n  Review a change\n  before it merges.\n---\nBody\n"
	if SkillFormat([]byte(folded)) != "" || Frontmatter([]byte(folded))["description"] != "Review a change before it merges." {
		t.Errorf("a folded description should be read, got %q", Frontmatter([]byte(folded))["description"])
	}
}

func TestSettingsFormatNeedsAFileEveryMachineCanRead(t *testing.T) {
	for path, content := range map[string]string{
		"settings/claude.json": `{"theme": "dark"}}`,
		"settings/codex.json":  "null",
		"settings/codex.toml":  "model = \n",
	} {
		if SettingsFormat(path, []byte(content)) == "" {
			t.Errorf("%s holding %q should fail", path, content)
		}
	}
	for path, content := range map[string]string{
		"settings/claude.json": "\xef\xbb\xbf{\"theme\": \"dark\", \"limit\": 1e400}",
		"settings/codex.toml":  "model = \"o4\"\n[features]\nmemories = false\n",
	} {
		if reason := SettingsFormat(path, []byte(content)); reason != "" {
			t.Errorf("%s holding %q should pass, got %q", path, content, reason)
		}
	}
}
