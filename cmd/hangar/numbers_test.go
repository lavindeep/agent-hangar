package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A change number names the row that hangar changes printed. Once that row's content
// changes, the number no longer names anything the owner saw.
func TestANumberRefusesARowThatChangedSinceTheList(t *testing.T) {
	root := t.TempDir()
	for key, value := range map[string]string{
		"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "home", ".config"), "HANGAR_DIR": filepath.Join(root, "hangar"),
		"GIT_CONFIG_NOSYSTEM": "1",
	} {
		t.Setenv(key, value)
	}
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	must := func(args ...string) {
		t.Helper()
		if err := run(args); err != nil {
			t.Fatalf("hangar %v: %v", args, err)
		}
	}
	edit := func(content string) {
		t.Helper()
		path := filepath.Join(root, "hangar", "library", "settings", "claude.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must("init", "--no-service", "--name", "alpha", remote)
	edit(`{"model":"shown"}`)
	must("sync")
	must("changes")
	if err := run([]string{"keep", "1"}); err == nil || !strings.Contains(err.Error(), "can't stay on one machine") || strings.Contains(err.Error(), "hangar sync") {
		t.Errorf("an ineligible change doesn't need a fresh list: %v", err)
	}

	// Until the next sync, diff 1 shows what that sync saw, which is the row the list showed.
	edit(`{"model":"never shown, and longer"}`)
	must("diff", "1")
	if err := run([]string{"discard", "1"}); err == nil || !strings.Contains(err.Error(), "hangar sync") || !strings.Contains(err.Error(), "hangar changes again") {
		t.Fatalf("an edit since the last sync needs a fresh list: %v", err)
	}
	must("sync")
	if err := run([]string{"discard", "1"}); err == nil || !strings.Contains(err.Error(), "hangar changes again") {
		t.Fatalf("a newer report needs a fresh list: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "hangar", "library", "settings", "claude.json"))
	if string(data) != `{"model":"never shown, and longer"}` {
		t.Fatalf("the newer edit was discarded: %q", data)
	}

	// A name instead of a number decides on what the last sync showed, too.
	edit(`{"model":"newest, never shown"}`)
	if err := run([]string{"discard", "settings/claude.json"}); err == nil {
		t.Fatal("discard by name acted on content no sync had shown")
	}
	data, _ = os.ReadFile(filepath.Join(root, "hangar", "library", "settings", "claude.json"))
	if string(data) != `{"model":"newest, never shown"}` {
		t.Fatalf("the newest edit was discarded: %q", data)
	}
}
