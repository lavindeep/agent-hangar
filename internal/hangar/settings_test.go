package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestASettingsFileThatCantBeReadIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file this user can't read")
	}
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"owner_setting": "preserve me"}`,
		".codex/config.toml":    "owner_setting = \"preserve me\"\n",
	})
	b.env.Exe = "/opt/hangar"
	for _, rel := range []string{".claude/settings.json", ".codex/config.toml"} {
		testutil.NoError(t, os.Chmod(b.path(rel), 0))
	}
	report := b.sync()
	for _, rel := range []string{".claude/settings.json", ".codex/config.toml"} {
		testutil.NoError(t, os.Chmod(b.path(rel), 0o600))
		testutil.Contains(t, b.read(rel), "preserve me")
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "couldn't read ~/.claude/settings.json") || !strings.Contains(problems, "couldn't read ~/.codex/config.toml") {
		t.Fatalf("both unreadable files should be reported, got %v", report.Problems)
	}
}

func TestSharedSettingsAndHooksBackUpTheOwnersFileOnce(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	claude := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo owner-session"}]}]}, "model": "opus"}`
	codex := "model = \"before\"\n"
	b.write(".claude/settings.json", claude)
	b.write(".codex/config.toml", codex)

	a.edit("settings/claude.json", `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo library-session"}]}]}}`)
	a.edit("settings/codex.toml", "model = \"after\"\n")
	a.sync()
	a.accept(a.changeID("settings/claude.json"), a.changeID("settings/codex.toml"))

	// One sync both applies the shared settings and adds Agent Hangar's hooks.
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".claude/settings.json"); !strings.Contains(got, "library-session") || !strings.Contains(got, "/opt/hangar") {
		t.Fatalf("settings.json should hold the shared hook and Agent Hangar's:\n%s", got)
	}
	if got := b.read(".codex/config.toml"); !strings.Contains(got, `model = "after"`) || !strings.Contains(got, "trusted_hash") {
		t.Fatalf("config.toml should hold the shared key and the hooks' trust:\n%s", got)
	}
	testutil.Equal(t, b.backupOf(".claude/settings.json"), claude)
	testutil.Equal(t, b.backupOf(".codex/config.toml"), codex)

	// Nothing changed since, so the next sync writes nothing.
	before, err := os.ReadFile(filepath.Join(b.env.Dir, "backup.zip"))
	testutil.NoError(t, err)
	b.sync()
	if after, _ := os.ReadFile(filepath.Join(b.env.Dir, "backup.zip")); string(after) != string(before) {
		t.Fatal("a sync with nothing new rewrote the backup")
	}
}

func TestSharedCodexSettingsApplyWholeAndKeepComments(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.write(".codex/config.toml", "# keep this header\nmodel = \"before\" # owner note\n")
	a.edit("settings/codex.toml", "model = \"after\"\n")
	a.syncAndAccept("settings/codex.toml")
	b.sync()
	testutil.Equal(t, b.read(".codex/config.toml"), "# keep this header\nmodel = \"after\" # owner note\n")

	// A layout Agent Hangar can't edit blocks the whole file, not just its own keys.
	owner := "model = \"before\"\nfeatures = { alpha = true, beta = true }\n"
	b.write(".codex/config.toml", owner)
	a.edit("settings/codex.toml", "model = \"later\"\n[features]\nalpha = false\n")
	a.syncAndAccept("settings/codex.toml")
	b.env.Exe = "/opt/hangar"
	report := b.sync()
	if got := b.read(".codex/config.toml"); !strings.HasPrefix(got, owner) || strings.Contains(got, "later") || !strings.Contains(got, "trusted_hash") {
		t.Fatalf("none of settings/codex.toml should apply, and Agent Hangar's hooks should still be trusted:\n%s", got)
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "features.alpha") || !strings.Contains(problems, "settings/codex.toml") {
		t.Fatalf("the key that blocks settings/codex.toml should be reported, got %v", report.Problems)
	}
}

func TestSharedCodexSettingsKeepTheirTypes(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".codex/config.toml": ""})
	shared := "temperature = 1.0\ntop_p = 0.0\nweights = [1.0, 0.5]\nrelease_date = 2026-01-01\nlimit = inf\n"
	a.edit("settings/codex.toml", shared)
	a.syncAndAccept("settings/codex.toml")
	report := b.sync()
	got := b.read(".codex/config.toml")
	for _, want := range strings.Split(strings.TrimSpace(shared), "\n") {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in config.toml, problems %v:\n%s", want, report.Problems, got)
		}
	}

	// A value Agent Hangar can't write is blamed on the library's file.
	a.edit("settings/codex.toml", "[[workers]]\nname = \"new\"\n")
	a.syncAndAccept("settings/codex.toml")
	report = b.sync()
	testutil.Contains(t, strings.Join(report.Problems, "\n"), "workers in settings/codex.toml")
}

func TestSharedCodexSettingsReachKeysInCommonLayouts(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".codex/config.toml": `developer_instructions = """
Checklist:
[ ] Run tests before finishing
"""

dotted.flag = true

[sandbox_workspace_write]
writable_roots = [
  "/tmp",
  "/var/tmp",
]

[profiles."work"]
model = "gpt-5"

[ features ]
memories = true

[custom]
'foo.bar' = "old"
`})
	a.edit("settings/codex.toml", `approval_policy = "on-request"

[dotted]
flag = false

[sandbox_workspace_write]
writable_roots = ["/tmp"]

[profiles.work]
model = "o3"

[features]
memories = false

[custom]
"foo.bar" = "new"
`)
	a.syncAndAccept("settings/codex.toml")
	report := b.sync()
	got := b.read(".codex/config.toml")
	for _, want := range []string{
		"developer_instructions = \"\"\"\nChecklist:\n[ ] Run tests before finishing\n\"\"\"",
		"dotted.flag = false\napproval_policy = \"on-request\"\n", "writable_roots = [\"/tmp\"]\n", "[profiles.\"work\"]\nmodel = \"o3\"",
		"[ features ]\nmemories = false", "'foo.bar' = \"new\"",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q, problems %v:\n%s", want, report.Problems, got)
		}
	}
}

func TestASharedSettingsFileNoMachineCanReadShowsWhy(t *testing.T) {
	a := newWorld(t).library()
	for file, content := range map[string]string{"claude.json": `{"theme": "dark"`, "codex.toml": "model = \n"} {
		write(t, filepath.Join(a.repo.Dir, "settings", file), content)
	}
	a.sync()
	for _, file := range []string{"claude.json", "codex.toml"} {
		change := a.changes()[a.changeID("settings/"+file)]
		var detail string
		for _, check := range change.Checks {
			if check.Name == "settings-format" {
				detail = check.Detail
			}
		}
		if !strings.Contains(detail, "settings/"+file+" isn't") || !strings.Contains(detail, "no machine can apply it") {
			t.Errorf("the settings check should say settings/%s can't be read, got %q", file, detail)
		}
	}
}

// Windows editors can start a file with a byte order mark. A shared settings/codex.toml
// with one reads as TOML and applies, as a machine's own config.toml with one does.
func TestASharedCodexTomlWithAByteOrderMarkApplies(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".codex/config.toml": "model = \"before\"\n"})
	a.edit("settings/codex.toml", "\xef\xbb\xbfmodel = \"after\"\n")
	a.sync()
	id := a.changeID("settings/codex.toml")
	for _, check := range a.changes()[id].Checks {
		testutil.Require(t, !strings.Contains(check.Detail, "valid TOML"), "the shared file should read as TOML, got %s", check.Detail)
	}
	a.accept(id)
	report := b.sync()
	if got := b.read(".codex/config.toml"); !strings.HasPrefix(got, "model = \"after\"\n") {
		t.Fatalf("beta should take the shared model, problems %v:\n%s", report.Problems, got)
	}
}

func TestSettingsPolish(t *testing.T) {
	w, a := testLibrary(t)
	bom := "\xef\xbb\xbf"
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"key_<>&": "value"}`,
		".codex/config.toml":    bom + "[features]\nmemories = true\n",
	})
	elsewhere := filepath.Join(w.root, "elsewhere")
	testutil.NoError(t, os.MkdirAll(elsewhere, 0o755))
	testutil.NoError(t, os.MkdirAll(b.path(".gemini"), 0o755))
	testutil.NoError(t, os.Symlink(elsewhere, b.path(".gemini/config")))
	a.edit("settings/antigravity.json", `{"theme": "dark"}`)
	a.edit("settings/codex/config.toml", "model = \"o3\"\n")
	a.sync()
	a.accept(a.changeID("settings/antigravity.json"), a.changeID("settings/codex/config.toml"))

	b.env.Exe = "/opt/hangar"
	report := b.sync()
	problems := strings.Join(report.Problems, "\n")
	testutil.Contains(t, b.read(".claude/settings.json"), `"key_<>&"`)
	if got := b.read(".codex/config.toml"); !strings.HasPrefix(got, bom+"[features]") || !strings.Contains(got, "trusted_hash") {
		t.Fatalf("a config.toml with a byte order mark should be edited and keep the mark, problems %v:\n%q", report.Problems, got)
	}
	if strings.Count(problems, "~/.gemini/config links to") != 1 {
		t.Fatalf("the linked Antigravity folder should be reported once, got %v", report.Problems)
	}
	for _, file := range []string{"settings/antigravity.json", "settings/codex/config.toml"} {
		if strings.Count(problems, file+" in the library") != 1 {
			t.Fatalf("%s, which no tool reads, should be reported once, got %v", file, report.Problems)
		}
	}

	if _, err := b.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	testutil.Equal(t, b.read(".codex/config.toml"), bom+"[features]\nmemories = true\n")
}
