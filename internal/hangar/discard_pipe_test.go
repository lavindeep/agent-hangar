//go:build darwin || linux

package hangar

import (
	"os"
	"path/filepath"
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

func TestDiscardReportsWhatFinishedBeforeAPushFailed(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	c := w.machine("gamma", map[string]string{".claude/x": ""})
	if b.MachineID() > c.MachineID() {
		b, c = c, b
	}
	const local = "instructions/default.md"
	const remote = "skills/review"
	write(t, a.libraryPath(local), "Local draft.\n")
	for _, other := range []*machine{b, c} {
		write(t, other.libraryPath(remote+"/SKILL.md"), skill+"Draft.\n")
		other.sync()
	}
	a.sync()
	hook := filepath.Join(w.remote, "hooks", "pre-receive")
	write(t, hook, "#!/bin/sh\nread old new ref\ntest \"$ref\" != "+requestsRef(c.MachineID())+"\n")
	a.must(os.Chmod(hook, 0o755))
	ids := []string{ChangeID(a.MachineID(), local), ChangeID(b.MachineID(), remote), ChangeID(c.MachineID(), remote)}
	err := a.Discard(ids, nil)
	if err == nil || !strings.Contains(err.Error(), local) || !strings.Contains(err.Error(), remote+" on "+b.Name()) || !strings.Contains(err.Error(), c.Name()) {
		t.Fatalf("expected a local discard and the first successful send, got %v", err)
	}
	if a.read(".claude/CLAUDE.md") != "Be brief.\n" || len(a.readRequests(b.MachineID())) != 1 || len(a.readRequests(c.MachineID())) != 0 {
		t.Fatal("the report didn't match the changes that took effect")
	}
}

func TestQueuedDiscardWaitsForAllBackups(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const first = "instructions/default.md"
	const second = "skills/review"
	write(t, a.libraryPath(first), "Staged.\n")
	run(t, a.Folder(), "git", "add", "--", first)
	write(t, a.libraryPath(first), "Working copy.\n")
	write(t, a.libraryPath(second+"/SKILL.md"), skill+"Draft.\n")
	pipe := a.libraryPath(second + "/events")
	a.must(syscall.Mkfifo(pipe, 0o600))
	a.sync()
	b.sync()

	// Alpha could sync after any push. It must get both decisions at once.
	hook := filepath.Join(w.remote, "hooks", "post-receive")
	write(t, hook, "#!/bin/sh\ncat >> updates\n")
	a.must(os.Chmod(hook, 0o755))
	b.must(b.Discard([]string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}, nil))
	updates, err := os.ReadFile(filepath.Join(w.remote, "updates"))
	a.must(err)
	if strings.Count(string(updates), requestsRef(a.MachineID())) != 1 {
		t.Fatalf("expected one push for both discards, got %s", updates)
	}

	report := a.sync()
	if report.Waiting != 2 || !strings.Contains(strings.Join(report.Problems, " "), "named pipe") {
		t.Fatalf("both drafts should still wait after the backup failed: %+v", report)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Working copy.\n" {
		t.Fatalf("the failed backup changed the working copy to %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+first); got != "Staged." {
		t.Fatalf("the failed backup changed the staged copy to %q", got)
	}
	a.must(os.Remove(pipe))
	if retry := a.sync(); retry.Waiting != 0 {
		t.Fatalf("the queued discard didn't finish on retry: %+v", retry)
	}
}

func TestQueuedDiscardsRetryOnlyTheFailedSubmission(t *testing.T) {
	for _, format := range []string{"current", "legacy"} {
		t.Run(format, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			const blocked = "skills/review"
			const other = "instructions/default.md"
			write(t, a.libraryPath(blocked+"/SKILL.md"), skill+"Draft.\n")
			write(t, a.libraryPath(other), "Independent draft.\n")
			pipe := a.libraryPath(blocked + "/events")
			a.must(syscall.Mkfifo(pipe, 0o600))
			a.sync()
			b.sync()

			for _, item := range []string{blocked, other} {
				b.must(b.Discard([]string{ChangeID(a.MachineID(), item)}, nil))
			}
			if format == "legacy" {
				ref := requestsRef(a.MachineID())
				list := b.readRequests(a.MachineID())
				for i := range list {
					list[i].Batch = ""
				}
				sent, err := b.pushRequests(ref, b.rev(ref), list)
				if !sent || err != nil {
					t.Fatalf("couldn't queue legacy requests: %v", err)
				}
			}

			report := a.sync()
			if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
				t.Fatalf("independent discard left %q in place: %v", got, report.Problems)
			}
			if list := a.readRequests(a.MachineID()); len(list) != 1 || list[0].Item != blocked {
				t.Fatalf("only the failed discard should still wait: %+v", list)
			}
			a.must(os.Remove(pipe))
			if retry := a.sync(); retry.Waiting != 0 {
				t.Fatalf("the failed discard didn't finish on retry: %+v", retry)
			}
		})
	}
}
