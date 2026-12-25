package checks

import (
	"math/rand/v2"
	"regexp/syntax"
	"strings"
	"testing"
	"unicode"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSecretFlagsKeysAndNamesTheLineWithoutQuotingIt(t *testing.T) {
	key := "ghp_" + strings.Repeat("a1B2c3", 6)
	reason := Secret([]File{{Path: "skills/deploy/SKILL.md", Content: []byte("# Deploy\n\nexport GH=" + key + "\n")}})
	testutil.Require(t, strings.Contains(reason, "skills/deploy/SKILL.md line 3") && !strings.Contains(reason, key), "got %q", reason)
	for name, content := range map[string]string{
		"private key":       "-----BEGIN OPENSSH PRIVATE KEY-----\n" + keyLine + "\n",
		"encrypted rsa key": "-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,0F\n\n" + keyLine + "\n",
		"key in json":       `{"private_key": "-----BEGIN PRIVATE KEY-----\n` + keyLine + `\n-----END PRIVATE KEY-----\n"}`,
		"gitlab":            "glpat-" + strings.Repeat("Ab3_", 5),
		"npm":               "//registry.npmjs.org/:_authToken=npm_" + strings.Repeat("aB3", 12),
		"assignment":        `api_key = "` + strings.Repeat("x9", 16) + `"`,
		"aws":               "AKIAIOSFODNN7EXAMPLE",
		"tailscale":         "tskey-auth-" + strings.Repeat("k", 20),
	} {
		testutil.Check(t, Secret([]File{{Path: "f", Content: []byte(content)}}) != "", "%s wasn't flagged", name)
	}
}

const keyLine = "b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQAAAAAAAAABAAAAMwAAAAtzc2gtZW"

func TestAPrivateKeyIsNamedByItsFirstLine(t *testing.T) {
	content := "# Deploy\n\n-----BEGIN OPENSSH PRIVATE KEY-----\n" + keyLine + "\n"
	testutil.Equal(t, Secret([]File{{Path: "notes.md", Content: []byte(content)}}), "notes.md line 3 looks like a private key")
}

func TestSecretLeavesOrdinarySkillTextAlone(t *testing.T) {
	ordinary := []string{
		"A key file starts with this line:\n\n-----BEGIN OPENSSH PRIVATE KEY-----\n\nNever paste the rest.",
		"-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
		"-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("=", 40),
		"-----BEGIN PGP PRIVATE KEY BLOCK-----\nComment: SHA1 " + strings.Repeat("a1", 20),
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

// A pattern whose mayMatch is false for something its expression matches lets a secret out.
func TestMayMatchIsTrueForEverythingAPatternMatches(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for _, pattern := range secretPatterns {
		tree, err := syntax.Parse(pattern.re.String(), syntax.Perl)
		testutil.NoError(t, err)
		matched := 0
		for range 2000 {
			var out strings.Builder
			writeMatch(random, tree, &out)
			text := strings.ReplaceAll(out.String(), "\n", " ") // Secret reads one line at a time
			if !pattern.re.MatchString(text) {
				continue // a random last character can break a closing \b
			}
			matched++
			testutil.Require(t, pattern.mayMatch(text), "mayMatch misses %s: %q", pattern.what, text)
			testutil.Require(t, Secret([]File{{Content: []byte("first\n" + text)}}) != "", "%s wasn't flagged: %q", pattern.what, text)
		}
		testutil.Check(t, matched > 1000, "only %d samples matched %s", matched, pattern.what)
	}
}

// writeMatch writes random text that fits an expression. A class picks a range first, so
// the rare characters that (?i) adds come up often.
func writeMatch(random *rand.Rand, tree *syntax.Regexp, out *strings.Builder) {
	repeat := func(low, high int) {
		for range low + random.IntN(high-low+1) {
			writeMatch(random, tree.Sub[0], out)
		}
	}
	switch tree.Op {
	case syntax.OpLiteral:
		for _, char := range tree.Rune {
			if tree.Flags&syntax.FoldCase != 0 {
				for range random.IntN(3) {
					char = unicode.SimpleFold(char)
				}
			}
			out.WriteRune(char)
		}
	case syntax.OpCharClass:
		at := 2 * random.IntN(len(tree.Rune)/2)
		low, high := tree.Rune[at], tree.Rune[at+1]
		out.WriteRune(low + random.Int32N(high-low+1))
	case syntax.OpAlternate:
		writeMatch(random, tree.Sub[random.IntN(len(tree.Sub))], out)
	case syntax.OpConcat, syntax.OpCapture:
		for _, sub := range tree.Sub {
			writeMatch(random, sub, out)
		}
	case syntax.OpQuest:
		repeat(0, 1)
	case syntax.OpStar:
		repeat(0, 3)
	case syntax.OpPlus:
		repeat(1, 3)
	case syntax.OpRepeat:
		high := tree.Max
		if high < 0 {
			high = tree.Min + 3
		}
		repeat(tree.Min, high)
	case syntax.OpWordBoundary:
	default:
		panic("writeMatch doesn't know " + tree.Op.String())
	}
}

func TestSkillFormatNeedsANameAndADescription(t *testing.T) {
	testutil.Check(t, SkillFormat(nil) != "", "a folder with no SKILL.md isn't a skill")
	testutil.CheckContains(t, SkillFormat([]byte("---\nname: x\n---\n")), "description")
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
		testutil.Check(t, SettingsFormat(path, []byte(content)) != "", "%s holding %q should fail", path, content)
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
