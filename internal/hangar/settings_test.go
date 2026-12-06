package hangar

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// backupOf returns the copy of a home-relative file in the machine's backup.zip.
func (m *machine) backupOf(rel string) string {
	m.t.Helper()
	archive, err := zip.OpenReader(filepath.Join(m.env.Dir, "backup.zip"))
	if err != nil {
		m.t.Fatalf("open backup on %s: %v", m.Name(), err)
	}
	defer archive.Close()
	for _, file := range archive.File {
		if file.Name != rel {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			m.t.Fatal(err)
		}
		defer reader.Close()
		data, err := io.ReadAll(reader)
		if err != nil {
			m.t.Fatal(err)
		}
		return string(data)
	}
	m.t.Fatalf("%s isn't in %s's backup", rel, m.Name())
	return ""
}

func TestASettingsFileThatCantBeReadIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file this user can't read")
	}
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/settings.json": `{"owner_setting": "preserve me"}`,
		".codex/config.toml":    "owner_setting = \"preserve me\"\n",
	})
	b.env.Exe = "/opt/hangar"
	for _, rel := range []string{".claude/settings.json", ".codex/config.toml"} {
		if err := os.Chmod(b.path(rel), 0); err != nil {
			t.Fatal(err)
		}
	}
	report := b.sync()
	for _, rel := range []string{".claude/settings.json", ".codex/config.toml"} {
		if err := os.Chmod(b.path(rel), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := b.read(rel); !strings.Contains(got, "preserve me") {
			t.Fatalf("%s was replaced while it couldn't be read:\n%s", rel, got)
		}
	}
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "couldn't read ~/.claude/settings.json") || !strings.Contains(problems, "couldn't read ~/.codex/config.toml") {
		t.Fatalf("both unreadable files should be reported, got %v", report.Problems)
	}
}

func TestSharedSettingsAndHooksBackUpTheOwnersFileOnce(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	claude := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo owner-session"}]}]}, "model": "opus"}`
	codex := "model = \"before\"\n"
	write(t, b.path(".claude/settings.json"), claude)
	write(t, b.path(".codex/config.toml"), codex)

	write(t, filepath.Join(a.Folder(), "settings", "claude.json"), `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "echo library-session"}]}]}}`)
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "model = \"after\"\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/claude.json"), ChangeID(a.MachineID(), "settings/codex.toml")}, nil))

	// One sync both applies the shared settings and adds Agent Hangar's hooks.
	b.env.Exe = "/opt/hangar"
	b.sync()
	if got := b.read(".claude/settings.json"); !strings.Contains(got, "library-session") || !strings.Contains(got, "/opt/hangar") {
		t.Fatalf("settings.json should hold the shared hook and Agent Hangar's:\n%s", got)
	}
	if got := b.read(".codex/config.toml"); !strings.Contains(got, `model = "after"`) || !strings.Contains(got, "trusted_hash") {
		t.Fatalf("config.toml should hold the shared key and the hooks' trust:\n%s", got)
	}
	if got := b.backupOf(".claude/settings.json"); got != claude {
		t.Fatalf("the backup should be the owner's settings.json as it was:\n%s", got)
	}
	if got := b.backupOf(".codex/config.toml"); got != codex {
		t.Fatalf("the backup should be the owner's config.toml as it was:\n%s", got)
	}

	// Nothing changed since, so the next sync writes nothing.
	before, err := os.ReadFile(filepath.Join(b.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	b.sync()
	if after, _ := os.ReadFile(filepath.Join(b.env.Dir, "backup.zip")); string(after) != string(before) {
		t.Fatal("a sync with nothing new rewrote the backup")
	}
}

func TestSharedCodexSettingsApplyWholeAndKeepComments(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".codex/x": ""})
	write(t, b.path(".codex/config.toml"), "# keep this header\nmodel = \"before\" # owner note\n")
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "model = \"after\"\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/codex.toml")}, nil))
	b.sync()
	if got := b.read(".codex/config.toml"); got != "# keep this header\nmodel = \"after\" # owner note\n" {
		t.Fatalf("the shared key should change and keep the owner's comment:\n%s", got)
	}

	// A layout Agent Hangar can't edit blocks the whole file, not just its own keys.
	owner := "model = \"before\"\nfeatures = { alpha = true, beta = true }\n"
	write(t, b.path(".codex/config.toml"), owner)
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "model = \"later\"\n[features]\nalpha = false\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/codex.toml")}, nil))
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
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".codex/config.toml": ""})
	shared := "temperature = 1.0\ntop_p = 0.0\nweights = [1.0, 0.5]\nrelease_date = 2026-01-01\nlimit = inf\n"
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), shared)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/codex.toml")}, nil))
	report := b.sync()
	got := b.read(".codex/config.toml")
	for _, want := range strings.Split(strings.TrimSpace(shared), "\n") {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in config.toml, problems %v:\n%s", want, report.Problems, got)
		}
	}

	// A value Agent Hangar can't write is blamed on the library's file.
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "[[workers]]\nname = \"new\"\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/codex.toml")}, nil))
	report = b.sync()
	if problems := strings.Join(report.Problems, "\n"); !strings.Contains(problems, "workers in settings/codex.toml") {
		t.Fatalf("the value Agent Hangar can't write should be named in settings/codex.toml, got %v", report.Problems)
	}
}

func TestSharedCodexSettingsReachKeysInCommonLayouts(t *testing.T) {
	w := newWorld(t)
	a := w.library()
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
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), `approval_policy = "on-request"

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
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "settings/codex.toml")}, nil))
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
