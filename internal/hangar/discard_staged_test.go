package hangar

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

	// Try a normal git add after checkout. The live index must still
	// hold the backed up version, and the writer must be locked out.
	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, `#!/bin/sh
test -f ../backup.zip && ! test -f .git/attempt || exit 0
unset GIT_INDEX_FILE
git show :instructions/default.md >.git/attempt
git add -- instructions/default.md 2>>.git/attempt || exit 0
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

func TestDiscardLeavesALaterSaveAndItsStagedDraft(t *testing.T) {
	a := newWorld(t).library()
	const first = "instructions/default.md"
	const second = "skills/review"
	const draft = second + "/SKILL.md"
	write(t, a.libraryPath(first), "Instructions draft.\n")
	write(t, a.libraryPath(draft), skill+"Staged.\n")
	run(t, a.Folder(), "git", "add", "--", draft)
	write(t, a.libraryPath(draft), skill+"Earlier.\n")
	a.sync()
	ids := []string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}
	before := a.changes()[ids[1]].Version
	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, `#!/bin/sh
test ! -f .git/first-checkout || exit 0
touch .git/first-checkout
printf 'Later.\n' >> skills/review/SKILL.md
`)
	a.must(os.Chmod(hook, 0o755))

	err := a.Discard(ids, nil)
	var stale *StaleChangeError
	if !errors.As(err, &stale) {
		t.Fatalf("expected a stale change, got %v", err)
	}
	changes := a.changes()
	if len(changes) != 1 || changes[ids[1]].Version == "" || changes[ids[1]].Version == before {
		t.Fatalf("only the later save should still wait: %+v", changes)
	}
	if got := a.read(".claude/skills/review/SKILL.md"); got != skill+"Earlier.\nLater.\n" {
		t.Fatalf("working copy after the later save = %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+draft); got != skill+"Staged." {
		t.Fatalf("staged draft = %q", got)
	}
	if got := a.backupOf("discarded-edits/" + draft); got != skill+"Earlier.\n" {
		t.Fatalf("working copy saved before checkout = %q", got)
	}
}

func TestDiscardKeepsTheDraftWhenCheckoutCannotStart(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	write(t, a.libraryPath(item), "Staged.\n")
	run(t, a.Folder(), "git", "add", "--", item)
	write(t, a.libraryPath(item), "Working.\n")

	// Fail while Git prepares the replacement, before any file moves.
	write(t, a.libraryPath(".gitattributes"), item+" filter=stop\n")
	run(t, a.Folder(), "git", "config", "filter.stop.required", "true")
	run(t, a.Folder(), "git", "config", "filter.stop.clean", "cat")
	run(t, a.Folder(), "git", "config", "filter.stop.smudge", "exit 1")
	if err := a.Discard([]string{ChangeID(a.MachineID(), item)}, nil); err == nil || !strings.Contains(err.Error(), "checkout-index") {
		t.Fatalf("expected a checkout filter error, got %v", err)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Working.\n" {
		t.Fatalf("working copy = %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+item); got != "Staged." {
		t.Fatalf("staged draft = %q", got)
	}
}

func TestDiscardPublishesRestoredFilesEvenWhenTheHookFails(t *testing.T) {
	a := newWorld(t).library()
	const first = "instructions/default.md"
	const second = "skills/review"
	const draft = second + "/SKILL.md"
	write(t, a.libraryPath(first), "Staged instructions.\n")
	write(t, a.libraryPath(draft), skill+"Staged.\n")
	run(t, a.Folder(), "git", "add", "--", first, draft)
	write(t, a.libraryPath(first), "Working instructions.\n")
	write(t, a.libraryPath(draft), skill+"Working copy.\n")
	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, "#!/bin/sh\ntest ! -f .git/first-checkout || exit 1\ntouch .git/first-checkout\n")
	a.must(os.Chmod(hook, 0o755))

	if err := a.Discard([]string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}, nil); err == nil {
		t.Fatal("expected the second checkout to fail")
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("first checkout = %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+first); got != "Be brief." {
		t.Fatalf("first index entry = %q", got)
	}
	if got := a.read(".claude/skills/review/SKILL.md"); got != skill {
		t.Fatalf("second checkout = %q", got)
	}
	if got := run(t, a.Folder(), "git", "show", ":"+draft); got != strings.TrimSpace(skill) {
		t.Fatalf("the hook failed after checkout but the index still holds %q", got)
	}
	if got := a.backupOf("discarded-staged/" + draft); got != skill+"Staged.\n" {
		t.Fatalf("staged draft in the backup = %q", got)
	}
}

func TestInterruptedDiscardReleasesOnlyItsOwnIndexLock(t *testing.T) {
	a := newWorld(t).library()
	owner := a.libraryPath(".git/hangar-discard")
	lock := a.libraryPath(".git/index.lock")
	write(t, owner, "")
	a.must(os.Link(owner, lock))
	a.sync()
	run(t, a.Folder(), "git", "add", "--", "instructions/default.md")

	// An interruption after unlinking index.lock leaves the marker behind.
	// Even an empty Git lock must survive the next sync.
	write(t, owner, "")
	write(t, lock, "")
	before, err := os.Stat(lock)
	a.must(err)
	a.sync()
	after, err := os.Stat(lock)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("recovery touched Git's own index lock: %v", err)
	}
}

func TestDiscardRefusesAFileStagedAtAParentPath(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	a.must(os.Remove(a.libraryPath(item)))
	a.must(os.Remove(a.libraryPath("instructions")))
	write(t, a.libraryPath("instructions"), "Staged parent.\n")
	run(t, a.Folder(), "git", "add", "-A", "--", "instructions")
	a.must(os.Remove(a.libraryPath("instructions")))
	write(t, a.libraryPath(item), "Working copy.\n")

	err := a.Discard([]string{ChangeID(a.MachineID(), item)}, nil)
	if err == nil || !strings.Contains(err.Error(), "unstage instructions") {
		t.Fatalf("expected the staged parent to block discard, got %v", err)
	}
	if got := run(t, a.Folder(), "git", "show", ":instructions"); got != "Staged parent." {
		t.Fatalf("staged parent = %q", got)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Working copy.\n" {
		t.Fatalf("working copy = %q", got)
	}
	if _, err := os.Stat(a.placer.Backup); !os.IsNotExist(err) {
		t.Fatalf("expected no backup before refusal, got %v", err)
	}
}

func TestQueuedDiscardChecksEachVersionAfterBackup(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const first = "instructions/default.md"
	const second = "skills/review"
	write(t, a.libraryPath(first), "Draft.\n")
	write(t, a.libraryPath(second+"/SKILL.md"), skill+"Earlier.\n")
	a.sync()
	b.sync()
	ids := []string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}
	before := b.changes()[ids[1]].Version
	b.must(b.Discard(ids, nil))

	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, "#!/bin/sh\nprintf 'Later.\\n' >> skills/review/SKILL.md\n")
	a.must(os.Chmod(hook, 0o755))
	report := a.sync()
	if report.Waiting != 1 || !strings.Contains(strings.Join(report.Problems, " "), "changed") {
		t.Fatalf("expected a newer save to wait: %+v", report)
	}
	if got := a.changes()[ids[1]].Version; got == "" || got == before {
		t.Fatalf("the report missed the later save: %q", got)
	}
	if got := a.read(".claude/skills/review/SKILL.md"); got != skill+"Earlier.\nLater.\n" {
		t.Fatalf("the second discard lost a save made during the first checkout: %q", got)
	}
}

func TestDiscardLeavesSavesMadeDuringCheckout(t *testing.T) {
	a := newWorld(t).library()
	const item = "skills/review"
	write(t, a.libraryPath(item+"/SKILL.md"), skill+"Draft.\n")
	write(t, a.libraryPath(item+"/notes.md"), "First save.\n")
	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, `#!/bin/sh
printf 'Later save.\n' > skills/review/notes.md
printf 'New file.\n' > skills/review/other.md
`)
	a.must(os.Chmod(hook, 0o755))

	var stale *StaleChangeError
	if err := a.Discard([]string{ChangeID(a.MachineID(), item)}, nil); !errors.As(err, &stale) {
		t.Fatalf("expected a newer save, got %v", err)
	}
	if got := a.read(".claude/skills/review/notes.md"); got != "Later save.\n" {
		t.Fatalf("edited note = %q", got)
	}
	if got := a.read(".claude/skills/review/other.md"); got != "New file.\n" {
		t.Fatalf("new note = %q", got)
	}
	if got := a.backupOf("discarded-edits/" + item + "/notes.md"); got != "First save.\n" {
		t.Fatalf("backup = %q", got)
	}
}

func TestDiscardSavesTrackedFilesAmongInstalledPackages(t *testing.T) {
	a := newWorld(t).library()
	const item = "skills/review"
	const config = item + "/node_modules/config.txt"
	const packageFile = item + "/node_modules/pkg/index.js"
	write(t, a.libraryPath(config), "Original.\n")
	run(t, a.Folder(), "git", "add", "-f", "--", config)
	run(t, a.Folder(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "Track the config")
	write(t, a.libraryPath(config), "Local edits.\n")
	write(t, a.libraryPath(packageFile), "Installed.\n")
	write(t, a.libraryPath(item+"/SKILL.md"), skill+"Draft.\n")

	l, err := a.loadLocal()
	a.must(err)
	s, err := a.survey(&l)
	a.must(err)
	p, ok := findPending(s.State.Pending, item)
	if !ok {
		t.Fatal("expected a skill edit")
	}
	a.must(a.discardHere([]pendingItem{p}, &l))
	if got := a.backupOf("discarded-edits/" + config); got != "Local edits.\n" {
		t.Fatalf("tracked config backup = %q", got)
	}
	if a.backedUp()["discarded-edits/"+packageFile] || a.read(".claude/"+packageFile) != "Installed.\n" {
		t.Fatal("discard included an untracked package")
	}
}

func TestDiscardRestoresAFileReplacedByAFolderOnce(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	const child = item + "/notes.md"
	a.must(os.Remove(a.libraryPath(item)))
	write(t, a.libraryPath(child), "Notes.\n")
	a.must(a.Discard([]string{ChangeID(a.MachineID(), item), ChangeID(a.MachineID(), child)}, nil))
	if got := a.backupOf("discarded-edits/" + child); got != "Notes.\n" {
		t.Fatalf("notes backup = %q", got)
	}
	if got := a.read(".claude/CLAUDE.md"); got != "Be brief.\n" {
		t.Fatalf("restored instructions = %q", got)
	}
}

func TestInterruptedDiscardPublishesOnlyTheBackedUpReset(t *testing.T) {
	for _, name := range []string{"restored", "verification failed", "index changed", "backup missing", "foreign lock"} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t).library()
			const item = "instructions/default.md"
			write(t, a.libraryPath(item), "Staged.\n")
			run(t, a.Folder(), "git", "add", "--", item)
			write(t, a.libraryPath(item), "Working.\n")
			p := pendingItem{Item: item, InLibrary: true}
			live := a.libraryPath(".git/index")
			owner := a.libraryPath(".git/hangar-discard")
			write(t, owner, "")
			a.must(os.Link(owner, live+".lock"))
			backup, err := a.saveEdit(p)
			a.must(err)
			files, err := a.stagedFiles(item)
			a.must(err)
			a.must(a.placer.SaveFiles("discarded-staged/"+item, files))
			data, err := os.ReadFile(live)
			a.must(err)
			ix := &index{d: a.Hangar, path: live + ".discard-interrupted"}
			a.must(createFile(ix.path, data, 0600))
			_, err = ix.run(nil, "reset", "--quiet", "HEAD", "--", item)
			a.must(err)
			a.must(ix.restoreEdit(p, backup))

			want := "Staged."
			switch name {
			case "restored", "verification failed":
				want = "Be brief."
				if name == "verification failed" {
					ready, err := os.ReadFile(ix.path)
					a.must(err)
					write(t, ix.path, "Unreadable index")
					if _, err := a.Sync(); err == nil || !strings.Contains(err.Error(), "retry") {
						t.Fatalf("expected a retryable Git read failure, got %v", err)
					}
					if _, err := os.Stat(owner + ".json"); err != nil {
						t.Fatalf("lost the unfinished reset: %v", err)
					}
					a.must(os.WriteFile(ix.path, ready, 0600))
				}
			case "index changed":
				write(t, a.libraryPath(item), "Newer draft.\n")
				other := &index{d: a.Hangar, path: live + ".other"}
				a.must(createFile(other.path, data, 0600))
				_, err = other.run(nil, "add", "--", item)
				a.must(err)
				a.must(os.Rename(other.path, live))
				write(t, a.libraryPath(item), "Be brief.\n")
				want = "Newer draft."
			case "backup missing":
				a.must(os.Remove(a.placer.Backup))
			case "foreign lock":
				a.must(os.Remove(live + ".lock"))
				write(t, live+".lock", "Git")
			}
			if name == "restored" || name == "verification failed" {
				a.sync()
			} else if _, err := a.Sync(); err == nil || !strings.Contains(err.Error(), "git diff --cached") {
				t.Fatalf("expected advice about the staged draft, got %v", err)
			}
			if got := run(t, a.Folder(), "git", "show", ":"+item); got != want {
				t.Fatalf("recovered index = %q, want %q", got, want)
			}
			if name == "foreign lock" {
				if got, err := os.ReadFile(live + ".lock"); err != nil || string(got) != "Git" {
					t.Fatalf("Git's lock = %q, %v", got, err)
				}
			}
		})
	}
}

func TestDiscardIsolatesCheckoutFiltersAndHooks(t *testing.T) {
	t.Run("later edit during smudge", func(t *testing.T) {
		a := newWorld(t).library()
		const item = "skills/review"
		const note = item + "/notes.md"
		write(t, a.libraryPath(".gitattributes"), item+"/SKILL.md filter=save-note\n")
		write(t, a.libraryPath(note), "Original.\n")
		run(t, a.Folder(), "git", "add", "--", ".gitattributes", note)
		run(t, a.Folder(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Add notes")
		run(t, a.Folder(), "git", "push", "--quiet", "origin", "HEAD:main")
		a.sync()
		write(t, a.libraryPath(item+"/SKILL.md"), skill+"Draft.\n")
		write(t, a.libraryPath(note), "First save.\n")
		run(t, a.Folder(), "git", "config", "filter.save-note.smudge", "cat; echo Later. > "+note)
		var stale *StaleChangeError
		if err := a.Discard([]string{ChangeID(a.MachineID(), item)}, nil); !errors.As(err, &stale) {
			t.Fatalf("expected an updated draft, got %v", err)
		}
		if got := a.read(".claude/" + note); got != "Later.\n" {
			t.Fatalf("latest note = %q", got)
		}
		if got := a.backupOf("discarded-edits/" + note); got != "First save.\n" {
			t.Fatalf("backed up note = %q", got)
		}
	})

	t.Run("unselected git add", func(t *testing.T) {
		a := newWorld(t).library()
		const item = "instructions/default.md"
		const other = "skills/review/SKILL.md"
		write(t, a.libraryPath(item), "Draft.\n")
		write(t, a.libraryPath(other), skill+"Staged.\n")
		run(t, a.Folder(), "git", "add", "--", other)
		write(t, a.libraryPath(other), skill+"Working.\n")
		reset := a.libraryPath(".git/hooks/post-index-change")
		write(t, reset, `#!/bin/sh
case "$GIT_INDEX_FILE" in
    *.discard-*) test -f .git/reset-ran || { touch .git/reset-ran && git add -- `+other+`; } ;;
esac
`)
		a.must(os.Chmod(reset, 0755))
		hook := a.libraryPath(".git/hooks/post-checkout")
		write(t, hook, "#!/bin/sh\ngit add -- "+other+"\n")
		a.must(os.Chmod(hook, 0755))
		a.must(a.Discard([]string{ChangeID(a.MachineID(), item)}, nil))
		if got := run(t, a.Folder(), "git", "show", ":"+other); got != skill+"Staged." {
			t.Fatalf("unselected index entry = %q", got)
		}
	})
}

func TestInterruptedDiscardRemembersUntrackedFiles(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "new save"}[change], func(t *testing.T) {
			a := newWorld(t).library()
			const item = "skills/review"
			const note = item + "/notes.md"
			write(t, a.libraryPath(item+"/SKILL.md"), skill+"Draft.\n")
			write(t, a.libraryPath(note), "Discard.\n")
			p := pendingItem{Item: item, InLibrary: true}
			backup, err := a.saveEdit(p)
			a.must(err)
			live := a.libraryPath(".git/index")
			marker := a.libraryPath(".git/hangar-discard")
			write(t, marker, "")
			a.must(os.Link(marker, live+".lock"))
			data, err := os.ReadFile(live)
			a.must(err)
			ix := &index{d: a.Hangar, path: live + ".discard-interrupted"}
			a.must(createFile(ix.path, data, 0600))
			a.must(ix.restoreEdit(p, backup))
			var reset discardReset
			a.must(readJSON(marker+".json", &reset))
			// Stop before the untracked note has moved, with all other
			// replacements already installed.
			for i, file := range reset.Checkout.Files {
				if string(file.Path) == note {
					file.locations(filepath.Join(".git", reset.Index+".files"), i)
					a.must(os.Rename(a.libraryPath(file.parked), a.libraryPath(note)))
				}
			}
			if change {
				write(t, a.libraryPath(note), "Keep this.\n")
				var stale *StaleChangeError
				if _, err := a.Sync(); !errors.As(err, &stale) {
					t.Fatalf("expected a newer save, got %v", err)
				}
				if got := a.read(".claude/" + note); got != "Keep this.\n" {
					t.Fatalf("newer note = %q", got)
				}
			} else {
				a.sync()
				if _, err := os.Stat(a.libraryPath(note)); !os.IsNotExist(err) {
					t.Fatalf("the recovered discard left the note: %v", err)
				}
			}
		})
	}
}

func TestDiscardChecksTheOriginalAfterTheBatch(t *testing.T) {
	a := newWorld(t).library()
	const item = "skills/review"
	const file = item + "/SKILL.md"
	const draft = skill + "Draft.\n"
	write(t, a.libraryPath(file), draft)
	root, err := os.OpenRoot(a.Folder())
	a.must(err)
	defer root.Close()
	old, err := root.OpenFile(filepath.FromSlash(file), os.O_WRONLY|os.O_APPEND, 0)
	a.must(err)
	defer old.Close()
	id := ChangeID(a.MachineID(), item)
	a.must(a.Discard([]string{id}, nil))
	_, err = old.WriteString("New save.\n")
	a.must(err)
	a.must(old.Close())
	a.sync()
	if got := a.read(".claude/" + file); got != draft+"New save.\n" {
		t.Fatalf("late save = %q", got)
	}
	if _, waiting := a.changes()[id]; !waiting {
		t.Fatal("the late save should wait for review")
	}
	if got := a.backupOf("discarded-edits/" + file); got != draft {
		t.Fatalf("earlier draft in backup = %q", got)
	}
}

func TestDiscardKeepsSavesThroughBothOpenFiles(t *testing.T) {
	a := newWorld(t).library()
	const item = "instructions/default.md"
	write(t, a.libraryPath(item), "Draft.\n")
	root, err := os.OpenRoot(a.Folder())
	a.must(err)
	defer root.Close()
	open := func() *os.File {
		file, err := root.OpenFile(filepath.FromSlash(item), os.O_WRONLY|os.O_APPEND, 0)
		a.must(err)
		t.Cleanup(func() { file.Close() })
		return file
	}
	first := open()
	var second *os.File
	a.must(a.withLockedIndex(func(live *index) error {
		p := pendingItem{Item: item, InLibrary: true}
		backup, err := a.saveEdit(p)
		a.must(err)
		data, err := os.ReadFile(live.path)
		a.must(err)
		ix := &index{d: a.Hangar, path: live.path + ".discard-editors"}
		a.must(createFile(ix.path, data, 0600))
		a.must(ix.restoreEdit(p, backup))
		second = open()
		_, err = first.WriteString("First save.\n")
		a.must(err)
		var stale *StaleChangeError
		if err := live.finishDiscard(); !errors.As(err, &stale) {
			t.Fatalf("expected a later edit, got %v", err)
		}
		return nil
	}))
	_, err = second.WriteString("Second save.\n")
	a.must(err)
	a.must(second.Close())
	a.sync()
	if got := a.read(".claude/CLAUDE.md"); got != "Draft.\nFirst save.\n" {
		t.Fatalf("restored draft = %q", got)
	}
	if got := a.backupOf("interrupted-edits/" + item); got != "Be brief.\nSecond save.\n" {
		t.Fatalf("other editor's save = %q", got)
	}
}

func TestQueuedDiscardDoesNotReplayARestoredFile(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const first, second = "instructions/default.md", "skills/review"
	const draft = "My draft.\n"
	write(t, a.libraryPath(first), draft)
	write(t, a.libraryPath(second+"/SKILL.md"), skill+"Edit.\n")
	a.sync()
	b.sync()
	b.must(b.Discard([]string{ChangeID(a.MachineID(), first), ChangeID(a.MachineID(), second)}, nil))
	hook := a.libraryPath(".git/hooks/post-checkout")
	write(t, hook, "#!/bin/sh\nexit 1\n")
	a.must(os.Chmod(hook, 0755))
	report := a.sync()
	if len(report.Problems) == 0 || a.read(".claude/CLAUDE.md") != "Be brief.\n" {
		t.Fatalf("expected the first checkout to finish before the hook failed: %+v", report)
	}
	if queue := a.readRequests(a.MachineID()); len(queue) != 1 || queue[0].Item != second {
		t.Fatalf("only the second draft should wait: %+v", queue)
	}
	a.must(os.Remove(hook))
	write(t, a.libraryPath(first), draft)
	a.sync()
	if a.read(".claude/CLAUDE.md") != draft || a.read(".claude/skills/review/SKILL.md") != skill {
		t.Fatal("the retry should only discard the second draft")
	}
}

func TestDiscardRechecksAFoundCopyBeforeRemovingIt(t *testing.T) {
	w := newWorld(t)
	w.library()
	const dir, file = ".claude/skills/review", "SKILL.md"
	const draft = skill + "Draft.\n"
	b := w.machine("beta", map[string]string{dir + "/" + file: draft})
	root, err := os.OpenRoot(b.path(dir))
	b.must(err)
	editor, err := root.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	b.must(root.Close())
	b.must(err)
	defer editor.Close()
	ids := []string{ChangeID(b.MachineID(), "skills/review")}
	moveErr := b.Discard(ids, nil)
	if moveErr != nil {
		// Windows may refuse to move a folder with an open file inside.
		if runtime.GOOS != "windows" || !errors.Is(moveErr, os.ErrPermission) || !strings.Contains(moveErr.Error(), "Close any files") {
			t.Fatal(moveErr)
		}
		if b.isLink(dir) || b.read(dir+"/"+file) != draft {
			t.Fatal("a blocked move should leave the original in place")
		}
	}
	_, err = editor.WriteString("New save.\n")
	b.must(err)
	b.must(editor.Close())
	if moveErr != nil {
		if b.read(dir+"/"+file) != draft+"New save.\n" {
			t.Fatal("the new save did not reach the original file")
		}
		b.must(b.Discard(ids, nil))
	}
	b.sync()
	if got := b.backupOf(dir + " (2)/" + file); got != draft+"New save.\n" {
		t.Fatalf("late save in backup = %q", got)
	}
	if !b.isLink(dir) || b.read(dir+"/"+file) != skill {
		t.Fatal("the shared copy should stay linked")
	}
	if matches, err := filepath.Glob(b.path(".claude/skills/.hangar-replaced-*")); err != nil || len(matches) > 0 {
		t.Fatalf("retained originals after sync = %v, %v", matches, err)
	}
}
