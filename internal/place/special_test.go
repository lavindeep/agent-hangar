//go:build darwin || linux

package place

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAPipeStopsReplacementBeforeTheSkillOrBackupChanges(t *testing.T) {
	p := placer(t)
	testutil.NoError(t, p.Save(write(t, filepath.Join(p.Home, "notes.md"), "earlier backup")))
	before := read(t, p.Backup)
	source := filepath.Join(p.Library, "skills", "review")
	write(t, filepath.Join(source, "SKILL.md"), "library")
	dest := filepath.Join(p.Home, ".claude", "skills", "review")
	mine := write(t, filepath.Join(dest, "SKILL.md"), "mine")
	pipe := filepath.Join(dest, "events")
	testutil.NoError(t, syscall.Mkfifo(pipe, 0o600))

	done := make(chan error, 1)
	go func() { done <- p.Replace(dest, source) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "events") || !strings.Contains(err.Error(), "Move") {
			t.Fatalf("expected advice about the pipe, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("backup waited for a writer on the pipe")
	}
	if IsLink(dest) || read(t, mine) != "mine" || read(t, p.Backup) != before {
		t.Fatal("the failed replacement changed the skill or the earlier backup")
	}
	if info, err := os.Lstat(pipe); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("the pipe is gone")
	}
}
