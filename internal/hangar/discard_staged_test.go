package hangar

import (
	"os"
	"strings"
	"testing"
)

func TestDiscardSavesTheIndexAndWorkingCopy(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	write(t, a.libraryPath(item), "Staged instructions.\n")
	run(t, a.Folder(), "git", "add", "--", item)
	write(t, a.libraryPath(item), "Later instructions.\n")
	a.sync()
	a.must(a.Discard([]string{ChangeID(a.MachineID(), item)}, nil))

	if got := a.backupOf("discarded-edits/" + item); got != "Later instructions.\n" {
		t.Fatalf("working copy in the backup = %q", got)
	}
	if got := a.backupOf("discarded-staged/" + item); got != "Staged instructions.\n" {
		t.Fatalf("staged copy in the backup = %q", got)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("instructions after discard = %q", got)
	}
	if got := run(t, a.Folder(), "git", "status", "--porcelain"); got != "" {
		t.Fatalf("edits left after discard: %s", got)
	}
}

func TestDiscardSavesStagedSkillFilesEvenWhenMissingOnDisk(t *testing.T) {
	a := newWorld(t).library()
	const item = "skills/review"
	const notes = item + "/docs/draft[1].md"
	write(t, a.libraryPath(notes), "Only in the index.\n")
	write(t, a.libraryPath(item+"/SKILL.md"), skill+"Staged.\n")
	run(t, a.Folder(), "git", "add", "--", item)
	a.must(os.Remove(a.libraryPath(notes)))
	write(t, a.libraryPath(item+"/SKILL.md"), skill+"Later.\n")
	a.sync()
	a.must(a.Discard([]string{ChangeID(a.MachineID(), item)}, nil))

	for name, want := range map[string]string{
		"discarded-staged/" + notes:              "Only in the index.\n",
		"discarded-staged/" + item + "/SKILL.md": skill + "Staged.\n",
		"discarded-edits/" + item + "/SKILL.md":  skill + "Later.\n",
	} {
		if got := a.backupOf(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestDiscardKeepsTheIndexWhenItsOnlyCopyCannotBeBackedUp(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	write(t, a.libraryPath(item), "Only in the index.\n")
	run(t, a.Folder(), "git", "add", "--", item)
	a.must(os.Remove(a.libraryPath(item)))
	a.sync()
	write(t, a.placer.Backup, "broken archive")

	if err := a.Discard([]string{ChangeID(a.MachineID(), item)}, nil); err == nil || !strings.Contains(err.Error(), "backup.zip") {
		t.Fatalf("expected a backup error, got %v", err)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+item); got != "Only in the index." {
		t.Fatalf("the failed discard reset the staged instructions to %q", got)
	}
	if _, err := os.Lstat(a.libraryPath(item)); !os.IsNotExist(err) {
		t.Fatalf("the failed discard changed the working copy: %v", err)
	}
}

func TestDiscardLocksTheIndexUntilCheckout(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	const other = "skills/review/notes.md"
	write(t, a.libraryPath(item), "Staged.\n")
	write(t, a.libraryPath(other), "Unrelated.\n")
	run(t, a.Folder(), "git", "add", "--", item, other)
	write(t, a.libraryPath(item), "Working copy.\n")

	// Try a normal git add as soon as reset writes its index. The live index
	// must still hold the backed up version, and the writer must be locked out.
	hook := a.libraryPath(".git/hooks/post-index-change")
	write(t, hook, `#!/bin/sh
test -f ../backup.zip && ! test -f .git/attempt || exit 0
unset GIT_INDEX_FILE
git show :instructions/default.md >.git/attempt
git add -- instructions/default.md 2>>.git/attempt
`)
	a.must(os.Chmod(hook, 0o755))
	a.must(a.Discard([]string{ChangeID(a.MachineID(), item)}, nil))

	attempt, err := os.ReadFile(a.libraryPath(".git/attempt"))
	a.must(err)
	if !strings.HasPrefix(string(attempt), "Staged.\n") || !strings.Contains(string(attempt), "index.lock") {
		t.Fatalf("live index and concurrent git add during discard: %q", attempt)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+item); got != "Be brief." {
		t.Fatalf("index after discard = %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+other); got != "Unrelated." {
		t.Fatalf("discard changed an unrelated staged file to %q", got)
	}
}

func TestDiscardChecksTheWholeSelectionBeforeBackingUp(t *testing.T) {
	a := newWorld(t).library()
	const first = "instructions/default.md"
	const second = "skills/review"
	write(t, a.libraryPath(first), "Staged.\n")
	run(t, a.Folder(), "git", "add", "--", first)
	write(t, a.libraryPath(first), "Working copy.\n")
	write(t, a.libraryPath(second+"/SKILL.md"), skill+"Later.\n")
	run(t, a.Folder(), "git", "update-index", "--add", "--cacheinfo", "160000,"+a.head()+","+second+"/nested")

	err := a.Discard([]string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}, nil)
	if err == nil || !strings.Contains(err.Error(), "unstage "+second+"/nested") {
		t.Fatalf("expected a refusal for the staged Git link, got %v", err)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Working copy.\n" {
		t.Fatalf("the refused discard changed the first edit to %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+first); got != "Staged." {
		t.Fatalf("the refused discard changed the first staged copy to %q", got)
	}
	if _, err := os.Stat(a.placer.Backup); !os.IsNotExist(err) {
		t.Fatalf("the refused discard should leave no backup, got %v", err)
	}
}

func TestQueuedDiscardBacksUpTheDraftAcrossAnUpdate(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "instructions/default.md"
	write(t, a.libraryPath(path), "Before the update.\n")
	run(t, a.Folder(), "git", "add", "--", path)
	write(t, a.libraryPath(path), "Edited again.\n")
	a.sync()
	b.sync()
	id := ChangeID(a.MachineID(), path)
	b.must(b.Discard([]string{id}, map[string]string{id: b.changes()[id].Version}))
	write(t, b.libraryPath("README.md"), "Another update.\n")
	run(t, b.Folder(), "git", "add", "--", "README.md")
	run(t, b.Folder(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "Update README")
	run(t, b.Folder(), "git", "push", "origin", "HEAD:main")
	report := a.sync()
	if got := a.backupOf("discarded-edits/" + path); got != "Edited again.\n" {
		t.Fatalf("working copy is %q, problems %v", got, report.Problems)
	}
	if got := a.backupOf("discarded-staged/" + path); got != "Before the update.\n" {
		t.Fatalf("index backup is %q", got)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("restored %q", got)
	}
}
