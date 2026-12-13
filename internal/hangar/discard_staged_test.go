package hangar

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestDiscardSavesTheIndexAndWorkingCopy(t *testing.T) {
	a := newWorld(t).library()
	a.stage(defaultRules, "Staged instructions.\n")
	a.edit(defaultRules, "Later instructions.\n")
	a.sync()
	a.discard(a.changeID(defaultRules))

	testutil.Equal(t, a.backupOf("discarded-edits/"+defaultRules), "Later instructions.\n")
	testutil.Equal(t, a.backupOf("discarded-staged/"+defaultRules), "Staged instructions.\n")
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	testutil.Equal(t, a.git("status", "--porcelain"), "")
}

func TestDiscardSavesStagedSkillFilesEvenWhenMissingOnDisk(t *testing.T) {
	a := newWorld(t).library()
	const notes = reviewDir + "/docs/draft[1].md"
	a.edit(notes, "Only in the index.\n")
	a.edit(reviewEntry, skill+"Staged.\n")
	a.git("add", "--", reviewDir)
	a.must(os.Remove(a.libraryPath(notes)))
	a.edit(reviewEntry, skill+"Later.\n")
	a.sync()
	a.discard(a.changeID(reviewDir))

	for name, want := range map[string]string{
		"discarded-staged/" + notes:       "Only in the index.\n",
		"discarded-staged/" + reviewEntry: skill + "Staged.\n",
		"discarded-edits/" + reviewEntry:  skill + "Later.\n",
	} {
		if got := a.backupOf(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestDiscardKeepsTheIndexWhenItsOnlyCopyCannotBeBackedUp(t *testing.T) {
	a := newWorld(t).library()
	a.stage(defaultRules, "Only in the index.\n")
	a.must(os.Remove(a.libraryPath(defaultRules)))
	a.sync()
	write(t, a.placer.Backup, "broken archive")

	testutil.ErrorContains(t, a.Discard([]string{a.changeID(defaultRules)}, nil), "backup.zip")
	testutil.Equal(t, a.git("show", ":"+defaultRules), "Only in the index.")
	testutil.Missing(t, a.libraryPath(defaultRules))
}

func TestDiscardLocksTheIndexUntilCheckout(t *testing.T) {
	a := newWorld(t).library()
	const other = "skills/review/notes.md"
	a.edit(defaultRules, "Staged.\n")
	a.edit(other, "Unrelated.\n")
	a.git("add", "--", defaultRules, other)
	a.edit(defaultRules, "Working copy.\n")

	// Try a normal git add after checkout. The live index must still
	// hold the backed up version, and the writer must be locked out.
	a.installHook("post-checkout", `#!/bin/sh
test -f ../backup.zip && ! test -f .git/attempt || exit 0
unset GIT_INDEX_FILE
git show :instructions/default.md >.git/attempt
git add -- instructions/default.md 2>>.git/attempt || exit 0
`)
	a.discard(a.changeID(defaultRules))

	attempt, err := os.ReadFile(a.libraryPath(".git/attempt"))
	a.must(err)
	if !strings.HasPrefix(string(attempt), "Staged.\n") || !strings.Contains(string(attempt), "index.lock") {
		t.Fatalf("live index and concurrent git add during discard: %q", attempt)
	}
	testutil.Equal(t, a.git("show", ":"+defaultRules), "Be brief.")
	testutil.Equal(t, a.git("show", ":"+other), "Unrelated.")
}

func TestDiscardChecksTheWholeSelectionBeforeBackingUp(t *testing.T) {
	a := newWorld(t).library()
	const first = defaultRules
	const second = reviewDir
	a.stage(first, "Staged.\n")
	a.edit(first, "Working copy.\n")
	a.edit(second+"/SKILL.md", skill+"Later.\n")
	a.git("update-index", "--add", "--cacheinfo", "160000,"+a.head()+","+second+"/nested")

	err := a.Discard([]string{a.changeID(first), a.changeID(second)}, nil)
	testutil.ErrorContains(t, err, "unstage "+second+"/nested")
	testutil.Equal(t, a.read(claudeRules), "Working copy.\n")
	testutil.Equal(t, a.git("show", ":"+first), "Staged.")
	if _, err := os.Stat(a.placer.Backup); !os.IsNotExist(err) {
		t.Fatalf("the refused discard should leave no backup, got %v", err)
	}
}

func TestQueuedDiscardBacksUpTheDraftAcrossAnUpdate(t *testing.T) {
	a, b := newWorld(t).pair()
	const path = defaultRules
	a.stage(path, "Before the update.\n")
	a.edit(path, "Edited again.\n")
	a.sync()
	b.sync()
	id := a.changeID(path)
	b.discardListed(id)
	b.stage("README.md", "Another update.\n")
	b.commitStaged("Update README")
	b.git("push", "origin", "HEAD:main")
	report := a.sync()
	if got := a.backupOf("discarded-edits/" + path); got != "Edited again.\n" {
		t.Fatalf("working copy is %q, problems %v", got, report.Problems)
	}
	testutil.Equal(t, a.backupOf("discarded-staged/"+path), "Before the update.\n")
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
}

func TestDiscardLeavesALaterSaveAndItsStagedDraft(t *testing.T) {
	a := newWorld(t).library()
	const first = defaultRules
	const second = reviewDir
	const draft = second + "/SKILL.md"
	a.edit(first, "Instructions draft.\n")
	a.stage(draft, skill+"Staged.\n")
	a.edit(draft, skill+"Earlier.\n")
	a.sync()
	ids := []string{a.changeID(first), a.changeID(second)}
	before := a.changes()[ids[1]].Version
	a.installHook("post-checkout", `#!/bin/sh
test ! -f .git/first-checkout || exit 0
touch .git/first-checkout
printf 'Later.\n' >> skills/review/SKILL.md
`)

	err := a.Discard(ids, nil)
	var stale *StaleChangeError
	testutil.Require(t, errors.As(err, &stale), "expected a stale change, got %v", err)
	changes := a.changes()
	if len(changes) != 1 || changes[ids[1]].Version == "" || changes[ids[1]].Version == before {
		t.Fatalf("only the later save should still wait: %+v", changes)
	}
	testutil.Equal(t, a.read(claudeEntry), skill+"Earlier.\nLater.\n")
	testutil.Equal(t, a.git("show", ":"+draft), skill+"Staged.")
	testutil.Equal(t, a.backupOf("discarded-edits/"+draft), skill+"Earlier.\n")
}

func TestDiscardKeepsTheDraftWhenCheckoutCannotStart(t *testing.T) {
	a := newWorld(t).library()
	a.stage(defaultRules, "Staged.\n")
	a.edit(defaultRules, "Working.\n")

	// Fail while Git prepares the replacement, before any file moves.
	a.edit(".gitattributes", defaultRules+" filter=stop\n")
	a.git("config", "filter.stop.required", "true")
	a.git("config", "filter.stop.clean", "cat")
	a.git("config", "filter.stop.smudge", "exit 1")
	testutil.ErrorContains(t, a.Discard([]string{a.changeID(defaultRules)}, nil), "checkout-index")
	testutil.Equal(t, a.read(claudeRules), "Working.\n")
	testutil.Equal(t, a.git("show", ":"+defaultRules), "Staged.")
}

func TestDiscardPublishesRestoredFilesEvenWhenTheHookFails(t *testing.T) {
	a := newWorld(t).library()
	const first = defaultRules
	const second = reviewDir
	const draft = second + "/SKILL.md"
	a.edit(first, "Staged instructions.\n")
	a.edit(draft, skill+"Staged.\n")
	a.git("add", "--", first, draft)
	a.edit(first, "Working instructions.\n")
	a.edit(draft, skill+"Working copy.\n")
	a.installHook("post-checkout", "#!/bin/sh\ntest ! -f .git/first-checkout || exit 1\ntouch .git/first-checkout\n")

	if err := a.Discard([]string{a.changeID(first), a.changeID(second)}, nil); err == nil {
		t.Fatal("expected the second checkout to fail")
	}
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
	testutil.Equal(t, a.git("show", ":"+first), "Be brief.")
	testutil.Equal(t, a.read(claudeEntry), skill)
	testutil.Equal(t, a.git("show", ":"+draft), strings.TrimSpace(skill))
	testutil.Equal(t, a.backupOf("discarded-staged/"+draft), skill+"Staged.\n")
}

func TestInterruptedDiscardReleasesOnlyItsOwnIndexLock(t *testing.T) {
	a := newWorld(t).library()
	owner := a.libraryPath(".git/hangar-discard")
	lock := a.libraryPath(".git/index.lock")
	write(t, owner, "")
	a.must(os.Link(owner, lock))
	a.sync()
	a.git("add", "--", defaultRules)

	// An interruption after unlinking index.lock leaves the marker behind.
	// Even an empty Git lock must survive the next sync.
	write(t, owner, "")
	write(t, lock, "")
	before, err := os.Stat(lock)
	a.must(err)
	a.sync()
	after, err := os.Stat(lock)
	testutil.Require(t, err == nil && os.SameFile(before, after), "recovery touched Git's own index lock: %v", err)
}

func TestDiscardRefusesAFileStagedAtAParentPath(t *testing.T) {
	a := newWorld(t).library()
	a.must(os.Remove(a.libraryPath(defaultRules)))
	a.must(os.Remove(a.libraryPath("instructions")))
	a.edit("instructions", "Staged parent.\n")
	a.git("add", "-A", "--", "instructions")
	a.must(os.Remove(a.libraryPath("instructions")))
	a.edit(defaultRules, "Working copy.\n")

	err := a.Discard([]string{a.changeID(defaultRules)}, nil)
	testutil.ErrorContains(t, err, "unstage instructions")
	testutil.Equal(t, a.git("show", ":instructions"), "Staged parent.")
	testutil.Equal(t, a.read(claudeRules), "Working copy.\n")
	if _, err := os.Stat(a.placer.Backup); !os.IsNotExist(err) {
		t.Fatalf("expected no backup before refusal, got %v", err)
	}
}

func TestQueuedDiscardChecksEachVersionAfterBackup(t *testing.T) {
	a, b := newWorld(t).pair()
	const first = defaultRules
	const second = reviewDir
	a.edit(first, "Draft.\n")
	a.edit(second+"/SKILL.md", skill+"Earlier.\n")
	a.sync()
	b.sync()
	ids := []string{a.changeID(first), a.changeID(second)}
	before := b.changes()[ids[1]].Version
	b.must(b.Discard(ids, nil))

	a.installHook("post-checkout", "#!/bin/sh\nprintf 'Later.\\n' >> skills/review/SKILL.md\n")
	report := a.sync()
	if report.Waiting != 1 || !strings.Contains(strings.Join(report.Problems, " "), "changed") {
		t.Fatalf("expected a newer save to wait: %+v", report)
	}
	if got := a.changes()[ids[1]].Version; got == "" || got == before {
		t.Fatalf("the report missed the later save: %q", got)
	}
	testutil.Equal(t, a.read(claudeEntry), skill+"Earlier.\nLater.\n")
}

func TestDiscardLeavesSavesMadeDuringCheckout(t *testing.T) {
	a := newWorld(t).library()
	a.edit(reviewEntry, skill+"Draft.\n")
	a.edit(reviewDir+"/notes.md", "First save.\n")
	a.installHook("post-checkout", `#!/bin/sh
printf 'Later save.\n' > skills/review/notes.md
printf 'New file.\n' > skills/review/other.md
`)

	var stale *StaleChangeError
	if err := a.Discard([]string{a.changeID(reviewDir)}, nil); !errors.As(err, &stale) {
		t.Fatalf("expected a newer save, got %v", err)
	}
	testutil.Equal(t, a.read(".claude/skills/review/notes.md"), "Later save.\n")
	testutil.Equal(t, a.read(".claude/skills/review/other.md"), "New file.\n")
	testutil.Equal(t, a.backupOf("discarded-edits/"+reviewDir+"/notes.md"), "First save.\n")
}

func TestDiscardSavesTrackedFilesAmongInstalledPackages(t *testing.T) {
	a := newWorld(t).library()
	const config = reviewDir + "/node_modules/config.txt"
	const packageFile = reviewDir + "/node_modules/pkg/index.js"
	a.edit(config, "Original.\n")
	a.git("add", "-f", "--", config)
	a.commitStaged("Track the config")
	a.edit(config, "Local edits.\n")
	a.edit(packageFile, "Installed.\n")
	a.edit(reviewEntry, skill+"Draft.\n")

	l, err := a.loadLocal()
	a.must(err)
	s, err := a.survey(&l)
	a.must(err)
	p, ok := findPending(s.State.Pending, reviewDir)
	testutil.Require(t, ok, "expected a skill edit")
	a.must(a.discardHere([]pendingItem{p}, &l))
	saved := a.backupFiles()
	testutil.Equal(t, saved["discarded-edits/"+config], "Local edits.\n")
	if _, included := saved["discarded-edits/"+packageFile]; included || a.read(".claude/"+packageFile) != "Installed.\n" {
		t.Fatal("discard included an untracked package")
	}
}

func TestDiscardRestoresAFileReplacedByAFolderOnce(t *testing.T) {
	a := newWorld(t).library()
	const child = defaultRules + "/notes.md"
	a.must(os.Remove(a.libraryPath(defaultRules)))
	a.edit(child, "Notes.\n")
	a.discard(a.changeID(defaultRules), a.changeID(child))
	testutil.Equal(t, a.backupOf("discarded-edits/"+child), "Notes.\n")
	testutil.Equal(t, a.read(claudeRules), "Be brief.\n")
}

func TestInterruptedDiscardPublishesOnlyTheBackedUpReset(t *testing.T) {
	for _, name := range []string{"restored", "verification failed", "index changed", "backup missing", "foreign lock"} {
		t.Run(name, func(t *testing.T) {
			a := newWorld(t).library()
			const item = defaultRules
			a.stage(item, "Staged.\n")
			a.edit(item, "Working.\n")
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
				a.edit(item, "Newer draft.\n")
				other := &index{d: a.Hangar, path: live + ".other"}
				a.must(createFile(other.path, data, 0600))
				_, err = other.run(nil, "add", "--", item)
				a.must(err)
				a.must(os.Rename(other.path, live))
				a.edit(item, "Be brief.\n")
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
			testutil.Equal(t, a.git("show", ":"+item), want)
			if name == "foreign lock" {
				testutil.File(t, live+".lock", "Git")
			}
		})
	}
}

func TestDiscardIsolatesCheckoutFiltersAndHooks(t *testing.T) {
	t.Run("later edit during smudge", func(t *testing.T) {
		a := newWorld(t).library()
		const item = reviewDir
		const note = item + "/notes.md"
		a.edit(".gitattributes", item+"/SKILL.md filter=save-note\n")
		a.edit(note, "Original.\n")
		a.git("add", "--", ".gitattributes", note)
		a.commitStaged("Add notes")
		a.git("push", "--quiet", "origin", "HEAD:main")
		a.sync()
		a.edit(item+"/SKILL.md", skill+"Draft.\n")
		a.edit(note, "First save.\n")
		a.git("config", "filter.save-note.smudge", "cat; echo Later. > "+note)
		var stale *StaleChangeError
		if err := a.Discard([]string{a.changeID(item)}, nil); !errors.As(err, &stale) {
			t.Fatalf("expected an updated draft, got %v", err)
		}
		testutil.Equal(t, a.read(".claude/"+note), "Later.\n")
		testutil.Equal(t, a.backupOf("discarded-edits/"+note), "First save.\n")
	})

	t.Run("unselected git add", func(t *testing.T) {
		a := newWorld(t).library()
		const item = defaultRules
		const other = reviewEntry
		a.edit(item, "Draft.\n")
		a.stage(other, skill+"Staged.\n")
		a.edit(other, skill+"Working.\n")
		a.installHook("post-index-change", `#!/bin/sh
case "$GIT_INDEX_FILE" in
    *.discard-*) test -f .git/reset-ran || { touch .git/reset-ran && git add -- `+other+`; } ;;
esac
`)
		a.installHook("post-checkout", "#!/bin/sh\ngit add -- "+other+"\n")
		a.discard(a.changeID(item))
		testutil.Equal(t, a.git("show", ":"+other), skill+"Staged.")
	})
}

func TestInterruptedDiscardRemembersUntrackedFiles(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "new save"}[change], func(t *testing.T) {
			a := newWorld(t).library()
			const item = reviewDir
			const note = item + "/notes.md"
			a.edit(item+"/SKILL.md", skill+"Draft.\n")
			a.edit(note, "Discard.\n")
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
				a.edit(note, "Keep this.\n")
				var stale *StaleChangeError
				if _, err := a.Sync(); !errors.As(err, &stale) {
					t.Fatalf("expected a newer save, got %v", err)
				}
				testutil.Equal(t, a.read(".claude/"+note), "Keep this.\n")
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
	const file = reviewEntry
	const draft = skill + "Draft.\n"
	a.edit(file, draft)
	root, err := os.OpenRoot(a.Folder())
	a.must(err)
	defer root.Close()
	old, err := root.OpenFile(filepath.FromSlash(file), os.O_WRONLY|os.O_APPEND, 0)
	a.must(err)
	defer old.Close()
	id := a.changeID(reviewDir)
	a.discard(id)
	_, err = old.WriteString("New save.\n")
	a.must(err)
	a.must(old.Close())
	a.sync()
	testutil.Equal(t, a.read(".claude/"+file), draft+"New save.\n")
	a.expectPending(id, true)
	testutil.Equal(t, a.backupOf("discarded-edits/"+file), draft)
}

func TestDiscardKeepsSavesThroughBothOpenFiles(t *testing.T) {
	a := newWorld(t).library()
	a.edit(defaultRules, "Draft.\n")
	root, err := os.OpenRoot(a.Folder())
	a.must(err)
	defer root.Close()
	open := func() *os.File {
		file, err := root.OpenFile(filepath.FromSlash(defaultRules), os.O_WRONLY|os.O_APPEND, 0)
		a.must(err)
		t.Cleanup(func() { file.Close() })
		return file
	}
	first := open()
	var second *os.File
	a.must(a.withLockedIndex(func(live *index) error {
		p := pendingItem{Item: defaultRules, InLibrary: true}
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
	testutil.Equal(t, a.read(claudeRules), "Draft.\nFirst save.\n")
	testutil.Equal(t, a.backupOf("interrupted-edits/"+defaultRules), "Be brief.\nSecond save.\n")
}

func TestQueuedDiscardDoesNotReplayARestoredFile(t *testing.T) {
	a, b := newWorld(t).pair()
	const first, second = defaultRules, reviewDir
	const draft = "My draft.\n"
	a.edit(first, draft)
	a.edit(second+"/SKILL.md", skill+"Edit.\n")
	a.sync()
	b.sync()
	b.discard(a.changeID(first), a.changeID(second))
	hook := a.installHook("post-checkout", "#!/bin/sh\nexit 1\n")
	report := a.sync()
	if len(report.Problems) == 0 || a.read(claudeRules) != "Be brief.\n" {
		t.Fatalf("expected the first checkout to finish before the hook failed: %+v", report)
	}
	if queue := a.readRequests(a.MachineID()); len(queue) != 1 || queue[0].Item != second {
		t.Fatalf("only the second draft should wait: %+v", queue)
	}
	a.must(os.Remove(hook))
	a.edit(first, draft)
	a.sync()
	if a.read(claudeRules) != draft || a.read(claudeEntry) != skill {
		t.Fatal("the retry should only discard the second draft")
	}
}

func TestDiscardRechecksAFoundCopyBeforeRemovingIt(t *testing.T) {
	w := newWorld(t).seedLibrary()
	const dir, file = ".claude/skills/review", "SKILL.md"
	const draft = skill + "Draft.\n"
	b := w.machine("beta", map[string]string{dir + "/" + file: draft})
	root, err := os.OpenRoot(b.path(dir))
	b.must(err)
	editor, err := root.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0)
	b.must(root.Close())
	b.must(err)
	defer editor.Close()
	ids := []string{b.changeID(reviewDir)}
	moveErr := b.Discard(ids, nil)
	if moveErr != nil {
		// Windows may refuse to move a folder with an open file inside.
		if runtime.GOOS != "windows" || !errors.Is(moveErr, os.ErrPermission) || !strings.Contains(moveErr.Error(), "Close any files") {
			t.Fatal(moveErr)
		}
		testutil.Require(t, !b.isLink(dir) && b.read(dir+"/"+file) == draft, "a blocked move should leave the original in place")
	}
	_, err = editor.WriteString("New save.\n")
	b.must(err)
	b.must(editor.Close())
	if moveErr != nil {
		testutil.Require(t, b.read(dir+"/"+file) == draft+"New save.\n", "the new save did not reach the original file")
		b.must(b.Discard(ids, nil))
	}
	b.sync()
	testutil.Equal(t, b.backupOf(dir+" (2)/"+file), draft+"New save.\n")
	testutil.Require(t, b.isLink(dir) && b.read(dir+"/"+file) == skill, "the shared copy should stay linked")
	if matches, err := filepath.Glob(b.path(".claude/skills/.hangar-replaced-*")); err != nil || len(matches) > 0 {
		t.Fatalf("retained originals after sync = %v, %v", matches, err)
	}
}
