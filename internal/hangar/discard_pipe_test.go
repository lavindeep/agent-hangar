//go:build darwin || linux

package hangar

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestDiscardWaitsForAllBackupsAndReusesSavedCopies(t *testing.T) {
	a := newWorld(t).library()
	const first = "instructions/default.md"
	const second = "skills/review"
	const third = "skills/unfinished"
	write(t, a.libraryPath(first), "Staged.\n")
	run(t, a.Folder(), "git", "add", "--", first)
	write(t, a.libraryPath(first), "Working copy.\n")
	write(t, a.libraryPath(second+"/SKILL.md"), skill+"Later.\n")
	write(t, a.libraryPath(third+"/SKILL.md"), skill+"Unfinished.\n")
	pipe := a.libraryPath(third + "/" + sourceFile)
	a.must(syscall.Mkfifo(pipe, 0o600))

	ids := []string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second), ChangeID(a.MachineID(), third)}
	if err := a.Discard(ids, nil); err == nil || !strings.Contains(err.Error(), "named pipe") {
		t.Fatalf("expected a backup error for the pipe, got %v", err)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Working copy.\n" {
		t.Fatalf("the failed discard changed the first edit to %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+first); got != "Staged." {
		t.Fatalf("the failed discard changed the first staged copy to %q", got)
	}
	if got := a.backupOf("discarded-staged/" + first); got != "Staged.\n" {
		t.Fatalf("staged backup before retry = %q", got)
	}
	a.must(os.Remove(pipe))
	a.must(a.Discard(ids, nil))
	saved := a.backedUp()
	if saved["discarded-edits/skills/review (2)/SKILL.md"] {
		t.Fatal("retry saved a second copy of the same working skill")
	}
	if saved["discarded-staged/instructions/default (2).md"] {
		t.Fatal("retry saved a second copy of the same staged instructions")
	}
	if got := run(t, a.Folder(), "git", "status", "--porcelain"); got != "" {
		t.Fatalf("edits left after retry: %s", got)
	}
}

func TestDiscardBacksUpAllFoundCopiesBeforeLinking(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/CLAUDE.md":              "Mine.\n",
		".claude/skills/review/SKILL.md": skill + "Mine.\n",
	})
	b.must(syscall.Mkfifo(b.path(".claude/skills/review/events"), 0o600))
	ids := []string{ChangeID(b.MachineID(), "instructions/default.md"), ChangeID(b.MachineID(), "skills/review")}
	if err := b.Discard(ids, nil); err == nil || !strings.Contains(err.Error(), "named pipe") {
		t.Fatalf("expected a backup error for the pipe, got %v", err)
	}
	if got := b.read(".claude/CLAUDE.md"); got != "Mine.\n" {
		t.Fatalf("the failed backup replaced the first copy with %q", got)
	}
}
