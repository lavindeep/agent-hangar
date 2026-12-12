package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscardNamesTheBackupForADeletedFileWithStagedEdits(t *testing.T) {
	_, status := pretendMachine(t)
	status("init", "--no-service")
	dir := os.Getenv("HANGAR_DIR")
	library := filepath.Join(dir, "library")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = library
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	const item = "instructions/work.md"
	path := filepath.Join(library, item)
	put(t, path, "Original.\n")
	git("add", "--", item)
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "Add instructions")
	git("push", "origin", "HEAD:main")
	write(t, path, "Staged.\n")
	git("add", "--", item)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	status("sync")
	text := status("discard", item)
	if !strings.Contains(text, filepath.Join(dir, "backup.zip")) {
		t.Fatalf("missing the staged copy's backup location: %s", text)
	}
}
