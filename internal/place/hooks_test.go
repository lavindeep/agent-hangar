package place

import (
	"path/filepath"
	"testing"
)

func TestOnlyTheCommandsAgentHangarWritesAreItsHooks(t *testing.T) {
	for command, want := range map[string]bool{
		`"/opt/hangar" hook guard --tool claude`:                                  true,
		`"/home/me/bin/hangar-linux-amd64" hook session-start --tool codex`:       true,
		`& "C:/Users/me/hangar.exe" hook guard --tool codex; exit $LASTEXITCODE`:  true,
		`logger 'hangar hook session-start configured'`:                           false,
		`"/opt/hangar" hook guard --tool claude && echo mine`:                     false,
		`"/opt/hangar" hook session-start --tool antigravity || exit 0`:           false,
		`& "C:/tools/audit.exe" hook guard --tool claude`:                         false,
		`"/opt/hangar" hook guard --tool codex; exit $LASTEXITCODE`:               false,
		`& "C:/Users/me/hangar.exe" hook guard --tool claude; exit $LASTEXITCODE`: false,
	} {
		handler := NewObject()
		handler.Set("command", command)
		if got := isHangarHandler(handler); got != want {
			t.Errorf("%s: got %v, want %v", command, got, want)
		}
	}
}

func TestRemovingATOMLTableKeepsTheCommentsOfTheNextOne(t *testing.T) {
	text := "[hooks.state.\"/h/hooks.json:session_start:0:0\"]\nenabled = true\n\n# my projects\n[projects.x]\ntrust_level = \"trusted\"\n"
	if got, want := dropTOML(text, []string{"hooks", "state", "/h/hooks.json:session_start:0:0"}), "\n# my projects\n[projects.x]\ntrust_level = \"trusted\"\n"; got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRemovingCodexHooksLeavesHooksAloneWhenConfigIsBroken(t *testing.T) {
	p := placer(t)
	original := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"/bin/hangar\" hook session-start --tool codex", "timeout": 15}]}]}}`
	hooksPath := write(t, filepath.Join(p.Home, ".codex", "hooks.json"), original)
	configPath := write(t, filepath.Join(p.Home, ".codex", "config.toml"), "model = \n")
	s := Settings{Placer: p}
	s.RemoveCodexHooks(hooksPath, configPath)
	if len(s.Problems) != 1 || read(t, hooksPath) != original {
		t.Fatalf("hooks.json should stay until config.toml can be cleaned too, got %v", s.Problems)
	}
}

func TestHooksAreLeftWhole(t *testing.T) {
	p := placer(t)
	original := `{"hooks": {"SessionStart": [], "PreToolUse": {}}}`
	path := write(t, filepath.Join(p.Home, ".claude", "settings.json"), original)
	s := Settings{Placer: p}
	s.Claude(path, nil, hooks("/bin/hangar"))
	if len(s.Problems) != 1 || read(t, path) != original {
		t.Fatalf("hooks Agent Hangar can't add to should stay whole, got %v:\n%s", s.Problems, read(t, path))
	}
}
