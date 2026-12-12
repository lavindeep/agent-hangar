//go:build darwin || linux

package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestDiscardWaitsForAllBackupsAndReusesSavedCopies(t *testing.T) {
	a := newWorld(t).library()
	const first = defaultRules
	const second = reviewDir
	const third = "skills/unfinished"
	a.stage(first, "Staged.\n")
	a.edit(first, "Working copy.\n")
	a.edit(second+"/SKILL.md", skill+"Later.\n")
	a.edit(third+"/SKILL.md", skill+"Unfinished.\n")
	pipe := a.libraryPath(third + "/" + sourceFile)
	a.must(syscall.Mkfifo(pipe, 0o600))

	ids := []string{a.changeID(first), a.changeID(second), a.changeID(third)}
	testutil.ErrorContains(t, a.Discard(ids, nil), "named pipe")
	testutil.Equal(t, a.read(claudeRules), "Working copy.\n")
	testutil.Equal(t, a.git("show", ":"+first), "Staged.")
	testutil.Equal(t, a.backupOf("discarded-staged/"+first), "Staged.\n")
	a.must(os.Remove(pipe))
	a.must(a.Discard(ids, nil))
	saved := a.backupFiles()
	for _, path := range []string{"discarded-edits/skills/review (2)/SKILL.md", "discarded-staged/instructions/default (2).md"} {
		if _, duplicate := saved[path]; duplicate {
			t.Errorf("retry saved a second copy at %s", path)
		}
	}
	testutil.Equal(t, a.git("status", "--porcelain"), "")
}

func TestDiscardBacksUpAllFoundCopiesBeforeLinking(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{
		claudeRules: "Mine.\n",
		claudeEntry: skill + "Mine.\n",
	})
	b.must(syscall.Mkfifo(b.path(".claude/skills/review/events"), 0o600))
	ids := []string{b.changeID(defaultRules), b.changeID(reviewDir)}
	testutil.ErrorContains(t, b.Discard(ids, nil), "named pipe")
	testutil.Equal(t, b.read(claudeRules), "Mine.\n")
}

func TestDiscardReportsWhatFinishedBeforeAPushFailed(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	c := w.claude("gamma")
	if b.MachineID() > c.MachineID() {
		b, c = c, b
	}
	const local = defaultRules
	const remote = reviewDir
	a.edit(local, "Local draft.\n")
	for _, other := range []*machine{b, c} {
		write(t, other.libraryPath(remote+"/SKILL.md"), skill+"Draft.\n")
		other.sync()
	}
	a.sync()
	hook := filepath.Join(w.remote, "hooks", "pre-receive")
	write(t, hook, "#!/bin/sh\nread old new ref\ntest \"$ref\" != "+requestsRef(c.MachineID())+"\n")
	a.must(os.Chmod(hook, 0o755))
	ids := []string{a.changeID(local), b.changeID(remote), c.changeID(remote)}
	err := a.Discard(ids, nil)
	if err == nil || !strings.Contains(err.Error(), local) || !strings.Contains(err.Error(), remote+" on "+b.Name()) || !strings.Contains(err.Error(), c.Name()) {
		t.Fatalf("expected a local discard and the first successful send, got %v", err)
	}
	if a.read(claudeRules) != "Be brief.\n" || len(a.readRequests(b.MachineID())) != 1 || len(a.readRequests(c.MachineID())) != 0 {
		t.Fatal("the report didn't match the changes that took effect")
	}
}

func TestQueuedDiscardWaitsForAllBackups(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	const first = defaultRules
	const second = reviewDir
	a.stage(first, "Staged.\n")
	a.edit(first, "Working copy.\n")
	a.edit(second+"/SKILL.md", skill+"Draft.\n")
	pipe := a.libraryPath(second + "/events")
	a.must(syscall.Mkfifo(pipe, 0o600))
	a.sync()
	b.sync()

	// Alpha could sync after any push. It must get both decisions at once.
	hook := filepath.Join(w.remote, "hooks", "post-receive")
	write(t, hook, "#!/bin/sh\ncat >> updates\n")
	a.must(os.Chmod(hook, 0o755))
	b.discard(a.changeID(first), a.changeID(second))
	updates, err := os.ReadFile(filepath.Join(w.remote, "updates"))
	a.must(err)
	testutil.Require(t, strings.Count(string(updates), requestsRef(a.MachineID())) == 1, "expected one push for both discards, got %s", updates)

	report := a.sync()
	if report.Waiting != 2 || !strings.Contains(strings.Join(report.Problems, " "), "named pipe") {
		t.Fatalf("both drafts should still wait after the backup failed: %+v", report)
	}
	testutil.Equal(t, a.read(claudeRules), "Working copy.\n")
	testutil.Equal(t, a.git("show", ":"+first), "Staged.")
	a.must(os.Remove(pipe))
	testutil.Equal(t, a.sync().Waiting, 0)
}

func TestQueuedDiscardsRetryOnlyTheFailedSubmission(t *testing.T) {
	for _, format := range []string{"current", "legacy"} {
		t.Run(format, func(t *testing.T) {
			a, b := newWorld(t).pair()
			const blocked = reviewDir
			const other = defaultRules
			a.edit(blocked+"/SKILL.md", skill+"Draft.\n")
			a.edit(other, "Independent draft.\n")
			pipe := a.libraryPath(blocked + "/events")
			a.must(syscall.Mkfifo(pipe, 0o600))
			a.sync()
			b.sync()

			for _, item := range []string{blocked, other} {
				b.discard(a.changeID(item))
			}
			if format == "legacy" {
				ref := requestsRef(a.MachineID())
				list := b.readRequests(a.MachineID())
				for i := range list {
					list[i].Batch = ""
				}
				sent, err := b.pushRequests(ref, b.rev(ref), list)
				testutil.Require(t, sent && err == nil, "couldn't queue legacy requests: %v", err)
			}

			report := a.sync()
			if got := a.read(claudeRules); got != "Be brief.\n" {
				t.Fatalf("independent discard left %q in place: %v", got, report.Problems)
			}
			if list := a.readRequests(a.MachineID()); len(list) != 1 || list[0].Item != blocked {
				t.Fatalf("only the failed discard should still wait: %+v", list)
			}
			a.must(os.Remove(pipe))
			testutil.Equal(t, a.sync().Waiting, 0)
		})
	}
}
