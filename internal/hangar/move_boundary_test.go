package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestStagedDraftIsNotAnOffer(t *testing.T) {
	a, b := newWorld(t).pair()
	const path = defaultRules
	original := b.read(claudeRules)
	b.edit(path, "Staged only\n")
	b.git("add", path)
	b.edit(path, original)
	acceptEdit(a, skill+"Alpha's new line.\n")
	b.sync()
	if got := b.changes(); len(got) != 0 || b.git("show", ":"+path) != "Staged only" {
		t.Fatalf("a staged-only draft should wait in Git, got %+v", got)
	}
}

func TestStagedConflictLeavesTheCloneUsable(t *testing.T) {
	a, b := newWorld(t).pair()
	const path = reviewEntry
	b.edit(path, skill+"First draft.\n")
	b.git("add", path)
	b.edit(path, skill+"Second draft.\n")
	acceptEdit(a, skill+"Alpha's edit.\n")
	report, err := b.Sync()
	if err != nil || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "staged") {
		t.Fatalf("want a staged-change problem before moving any file, got %v %v", err, report.Problems)
	}
	unlock, err := b.lock()
	b.must(err)
	unlock()
	if b.git("show", ":"+path) != strings.TrimSpace(skill+"First draft.\n") || b.read(".claude/"+path) != skill+"Second draft.\n" {
		t.Fatal("sync should preserve both versions")
	}
}

func TestMoveNeverSurveysAnIncompleteCheckout(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Alpha's new line.\n")
	stopAt(t, b, "index")
	b.must(os.Remove(filepath.Join(b.stagePath(), "new", reviewEntry)))
	if _, err := b.UninstallWith(false, func() error {
		t.Fatal("the service stopped before checking the interrupted update")
		return nil
	}, nil); err == nil {
		t.Fatal("preflight should report an incomplete checkout before stopping the service")
	}
	if _, err := b.Sync(); err == nil {
		t.Fatal("sync forgot a move with missing recovery data")
	}
	if _, err := os.Stat(b.movePath()); err != nil {
		t.Fatal("sync discarded the record of the interrupted move")
	}
}

// Edits accepted together are all in the library before the checkout, as with an owner's
// selection. One by one, nothing may follow the edit whose checkout failed.
func TestAutoStopsWhenTheFirstMoveFails(t *testing.T) {
	for name, published := range map[string]string{"together": "2", "one by one": "1"} {
		t.Run(name, func(t *testing.T) {
			w, a := testLibrary(t)
			a.must(a.SetMode("auto"))
			a.env.Quiet = time.Minute
			a.write(claudeEntry, skill+"Edit.\n")
			a.write(claudeRules, "A new rule.\n")
			a.sync()
			a.elapse(a.env.Quiet + time.Second)
			if name == "one by one" {
				w.takeOneCommitAtATime()
			}
			before := a.head()
			m := stopAt(t, a, "index")
			if m.From != before || m.To != w.git("rev-parse", "main") || w.git("rev-list", "--count", before+"..main") != published {
				t.Fatal("auto continued after the first checkout failed")
			}
			a.sync()
			testutil.Require(t, a.head() == w.git("rev-parse", "main") && len(a.changes()) == 0, "a retry should finish both changes")
			testutil.Equal(t, w.git("rev-list", "--count", before+"..main"), "2")
			testutil.Equal(t, w.git("show", "main:"+defaultRules), "A new rule.")
			testutil.Equal(t, w.git("show", "main:"+reviewEntry), strings.TrimSpace(skill+"Edit.\n"))
		})
	}
}

func TestIndexReplacementIsItsOwnRecoveryMarker(t *testing.T) {
	a, b := newWorld(t).pair()
	const path = reviewEntry
	old := b.rev("HEAD:" + path)
	acceptEdit(a, skill+"From alpha.\n")
	stopMove(t, b)
	if _, err := os.Stat(filepath.Join(b.stagePath(), "index")); !os.IsNotExist(err) || b.rev(":"+path) == old {
		t.Fatal("installing the index must consume the prepared copy")
	}
	b.git("add", path)
	b.edit(path, skill+"Working draft.\n")
	b.sync()
	testutil.Require(t, b.rev(":"+path) == old && b.read(".claude/"+path) == skill+"Working draft.\n", "a retry overwrote one of beta's drafts")
}

func TestResumedUpdateFinishesEveryUntouchedFile(t *testing.T) {
	w, a := testLibrary(t)
	const path = reviewEntry
	a.edit(reviewDir+"/guide.md", "Alpha's guide.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	a.edit(reviewDir+"/notes.md", "New notes.\n")
	acceptEdit(a, skill+"See notes.md.\n")
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "0")))
	b.must(os.Link(filepath.Join(b.stagePath(), "new", path), b.libraryPath(path)))
	b.must(os.Rename(filepath.Join(b.stagePath(), "new", path), filepath.Join(b.stagePath(), "done-0")))
	b.edit(reviewDir+"/guide.md", "Beta's own guide.\n")
	b.sync()
	if got := b.read(".claude/" + reviewDir + "/notes.md"); got != "New notes.\n" || b.read(".claude/"+reviewDir+"/guide.md") != "Beta's own guide.\n" {
		t.Fatal("an edit in a different file blocked the rest of a skill update")
	}
	testutil.Require(t, b.changes()[b.changeID(reviewDir)].Stale, "the guide was edited before the complete update arrived")
}

func TestMoveRestoresPrunedFolders(t *testing.T) {
	w, a := testLibrary(t)
	const path = reviewDir + "/assets/config"
	a.edit(path, "Config.\n")
	a.edit(reviewDir+"/notes.md", "Notes.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.syncAndAccept(reviewDir)
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "1")))
	b.must(os.Remove(b.libraryPath(reviewDir + "/assets")))
	b.edit(reviewDir+"/notes.md", "Beta's notes.\n")
	b.sync()
	testutil.File(t, b.libraryPath(path), "Config.\n")
}

func TestMoveFollowsCaseOnlyRename(t *testing.T) {
	w, a := testLibrary(t)
	a.edit(reviewDir+"/Notes.md", "One.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	commit, err := a.commitOn(a.head(), "Rename Notes.md", a.owner(), func(ix *index) error {
		if err := ix.drop(reviewDir + "/Notes.md"); err != nil {
			return err
		}
		return ix.put(reviewDir+"/notes.md", []byte("Two.\n"), false)
	})
	a.must(err)
	a.git("push", "origin", commit+":main")
	b.sync()
	if got := b.read(".claude/" + reviewDir + "/notes.md"); got != "Two.\n" || len(b.changes()) != 0 {
		t.Fatalf("the renamed file should be present and clean, got %q", got)
	}
}

func TestMovePreservesUnmanagedGitEntries(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("this filesystem may not allow byte paths")
	}
	a, b := newWorld(t).pair()
	const path = "file-\xff"
	for _, text := range []string{"first", "second"} {
		a.edit(path, text)
		a.must(os.Symlink(path, a.libraryPath(text)))
		a.git("add", "--", path, text)
		a.commitStaged(text)
		a.git("push", "origin", "HEAD:main")
		stopMove(t, b)
		b.sync()
		if dest, err := os.Readlink(b.libraryPath(text)); err != nil || dest != path {
			t.Fatalf("link changed: %q, %v", dest, err)
		}
		data, err := os.ReadFile(b.libraryPath(path))
		testutil.Require(t, err == nil && string(data) == text, "file changed: %q, %v", data, err)
	}
}

func TestAReplacementBlockedByANewDraftStaysReviewable(t *testing.T) {
	for _, tc := range []struct{ name, old, next string }{
		{"file to folder", "notes", "notes/overview.md"},
		{"folder to file", "notes/overview.md", "notes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, a := testLibrary(t)
			const item = reviewDir
			a.edit(item+"/"+tc.old, "First.\n")
			acceptEdit(a, skill)
			b := w.claude("beta")
			a.must(os.RemoveAll(a.libraryPath(item + "/notes")))
			a.edit(item+"/"+tc.next, "Second.\n")
			acceptEdit(a, skill)
			stopMove(t, b)
			b.edit(item+"/"+tc.old, "Draft.\n")
			b.sync()
			b.sync()
			c := b.changes()[b.changeID(item)]
			if b.head() != a.head() || !c.Stale || c.Version == "" || b.read(".claude/"+item+"/"+tc.old) != "Draft.\n" {
				t.Fatalf("expected a reviewable draft and a usable clone, got %+v", c)
			}
		})
	}
}

func TestEditorSaveWhileThePreviousFileIsSetAside(t *testing.T) {
	a, b := newWorld(t).pair()
	const path = reviewEntry
	acceptEdit(a, skill+"Incoming.\n")
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "0")))
	const draft = skill + "From my editor.\n"
	b.edit(path, draft)
	b.sync()
	if got := b.read(".claude/" + path); got != draft || !b.changes()[b.changeID(reviewDir)].Stale {
		t.Fatalf("save during checkout must survive as a stale draft, got %q", got)
	}
}

func TestInterruptedSkillRenameDoesNotRestoreObsoleteFiles(t *testing.T) {
	w, a := testLibrary(t)
	a.edit(reviewDir+"/obsolete.md", "Old guide.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	commit, err := a.commitOn(a.head(), "Rename skill", a.owner(), func(ix *index) error {
		if err := ix.drop(reviewDir); err != nil {
			return err
		}
		return ix.put("skills/Review/SKILL.md", []byte(skill), false)
	})
	a.must(err)
	a.git("push", "origin", commit+":main")
	stopAt(t, b, "refs/heads/main")
	b.sync()
	if _, err := os.Stat(b.libraryPath("skills/Review/obsolete.md")); !os.IsNotExist(err) {
		t.Fatalf("an obsolete guide came back after a case-only rename: %v", err)
	}
	testutil.File(t, b.libraryPath("skills/Review/SKILL.md"), skill)
}

func TestMoveHoldsAnEditAfterTheLastInstall(t *testing.T) {
	w, a := testLibrary(t)
	const guide = reviewDir + "/guide.md"
	a.edit(guide, "Original.\n")
	acceptEdit(a, skill)
	b := w.claude("beta")
	acceptEdit(a, skill+"Incoming.\n")
	stopAt(t, b, "refs/heads/main")
	b.edit(guide, "Unfinished.\n")
	b.sync()
	testutil.Require(t, b.changes()[b.changeID(reviewDir)].Stale, "a draft saved before the move finished must wait for review")
}

func TestMoveKeepsWritesToBothVersions(t *testing.T) {
	const path = reviewEntry
	for _, which := range []string{"original", "both", "deletion", "interrupted restore"} {
		t.Run(which, func(t *testing.T) {
			both := which == "both"
			a, b := newWorld(t).pair()
			acceptEdit(a, skill+"Incoming.\n")
			stopAt(t, b, "refs/heads/main")
			// A save through the original file handle lands on this inode.
			old := skill + "Saved through the original editor.\n"
			write(t, filepath.Join(b.stagePath(), "0"), old)
			want := old
			if both || which == "interrupted restore" {
				want = skill + "Also edited after checkout.\n"
				b.edit(path, want)
			}
			if which == "interrupted restore" {
				// The previous editor undoes its edit while recovery has
				// the new draft set aside for inspection.
				parked := filepath.Join(b.stagePath(), "0")
				b.must(os.Rename(b.libraryPath(path), parked+"-later"))
				write(t, parked, skill)
				b.sync()
				b.sync()
				testutil.Equal(t, b.read(".claude/"+path), want)
				return
			}
			b.sync()
			testutil.Equal(t, b.read(".claude/"+path), want)
			if which == "original" {
				// A second editor writes to the now displaced checkout.
				const later = skill + "Edited after the original was restored.\n"
				installed := filepath.Join(b.stagePath(), "done-0")
				if _, err := os.Lstat(installed); err != nil {
					t.Fatal(err)
				}
				write(t, installed, later)
				b.sync()
				if b.read(".claude/"+path) != old || !b.backupHolds(later) {
					t.Fatal("the second save should be in the backup beside the restored original")
				}
			}
			if which == "deletion" {
				b.must(os.Remove(b.libraryPath(path)))
				b.sync()
				if _, err := os.Lstat(b.libraryPath(path)); !os.IsNotExist(err) || !b.backupHolds(old) {
					t.Fatalf("retry must keep the deletion and archive the old save: %v", err)
				}
				return
			}
			testutil.Require(t, !both || b.backupHolds(old), "the draft written through the old handle was lost")
			testutil.Require(t, b.changes()[b.changeID(reviewDir)].Stale, "the update needs review")
		})
	}
}

func TestMoveKeepsDraftWhenRecoveryDataGoesMissing(t *testing.T) {
	for _, step := range []string{"index", "journal"} {
		t.Run(step, func(t *testing.T) {
			a, b := newWorld(t).pair()
			const path = reviewEntry
			before := b.head()
			acceptEdit(a, skill+"Incoming.\n")
			draft := b.libraryPath(path)
			if step == "index" {
				stopAt(t, b, "index")
				b.must(os.Remove(filepath.Join(b.stagePath(), "index")))
			} else {
				stopMove(t, b)
				draft = filepath.Join(b.stagePath(), "0")
				b.must(os.Rename(b.libraryPath(path), draft))
				b.must(os.Remove(b.movePath()))
			}
			write(t, draft, "Draft.\n")
			if _, err := b.Sync(); err == nil || b.head() != before {
				t.Fatal("an incomplete checkout must stop the sync")
			}
			testutil.File(t, draft, "Draft.\n")
		})
	}
}

func TestRetryAfterInterruptedCheckoutCleanup(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Incoming.\n")
	stopAt(t, b, "refs/heads/main")
	b.git("update-ref", mainRef, a.head())

	// Cleanup leaves the receipt in place until the last parked file is gone.
	dir := b.stagePath()
	b.must(os.Rename(filepath.Join(dir, "owner"), filepath.Join(dir, "complete")))
	b.must(os.Remove(b.movePath()))
	b.must(os.Remove(filepath.Join(dir, "indexed")))
	b.sync()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the retired checkout still exists: %v", err)
	}
	testutil.Equal(t, b.read(claudeEntry), skill+"Incoming.\n")
}

func TestEditorSaveAfterFirstSurvey(t *testing.T) {
	a, b := newWorld(t).pair()
	const file = reviewEntry
	// Root opens the file with delete sharing on Windows, as required
	// for an editor that lets others rename its open file.
	root, err := os.OpenRoot(b.Folder())
	b.must(err)
	defer root.Close()
	old, err := root.OpenFile(filepath.FromSlash(file), os.O_WRONLY|os.O_APPEND, 0)
	b.must(err)
	defer old.Close()
	acceptEdit(a, skill+"Incoming.\n")
	b.sync()
	const late = "Saved while the editor still had the file open.\n"
	_, err = old.WriteString(late)
	b.must(err)
	b.must(old.Close())
	b.sync()
	if b.read(".claude/"+file) != skill+late || !b.changes()[b.changeID(reviewDir)].Stale {
		t.Fatal("the original draft should wait for review against its old base")
	}
	if _, err := os.Stat(b.stagePath()); !os.IsNotExist(err) {
		t.Fatalf("checkout still present after rechecking the originals: %v", err)
	}
}

func TestNoteSavedAfterDeletionScan(t *testing.T) {
	for _, step := range []string{"resume", "replacement"} {
		t.Run(step, func(t *testing.T) {
			w, a := testLibrary(t)
			const item = reviewDir
			a.edit(item+"/guide.md", "Original guide.\n")
			acceptEdit(a, skill)
			b := w.claude("beta")
			a.must(os.RemoveAll(a.libraryPath(item)))
			a.syncAndAccept(item)
			m := stopAt(t, b, "refs/heads/main")
			b.git("update-ref", mainRef, m.To)
			l, err := b.checkedLocal()
			b.must(err)
			b.must(b.endMove(m, &l))
			b.edit(item+"/late.md", "New notes.\n")
			// Stop after the first link, before the guide has been restored.
			b.noticeItem(&l, m.From, item)
			b.must(b.saveLocal(l))
			b.must(os.Link(filepath.Join(b.stagePath(), "0"), b.libraryPath(item+"/SKILL.md")))
			if step == "replacement" {
				b.must(os.RemoveAll(b.libraryPath(item)))
				b.edit(item+"/SKILL.md", skill+"New local skill.\n")
				b.sync()
				if _, err := os.Stat(b.libraryPath(item + "/guide.md")); !os.IsNotExist(err) {
					t.Fatalf("the replacement skill received an old guide: %v", err)
				}
				return
			}
			b.sync()
			s, ok := b.readState(b.MachineID())
			testutil.File(t, b.libraryPath(item+"/guide.md"), "Original guide.\n")
			if got, err := os.ReadFile(b.libraryPath(item + "/SKILL.md")); err != nil || string(got) != skill ||
				!ok || len(s.Pending) != 1 || s.Pending[0].Base != b.rev(m.From+":"+item) {
				t.Fatalf("late note needs its skill and original base, got file %q (%v), report %+v", got, err, s.Pending)
			}
		})
	}
}

func TestRetryAfterIndexReceiptFailure(t *testing.T) {
	a, b := newWorld(t).pair()
	acceptEdit(a, skill+"Updated.\n")
	m := stopAt(t, b, "index")
	// A directory at the receipt path makes the final rename fail.
	blocker := filepath.Join(b.stagePath(), "indexed")
	b.must(os.Mkdir(blocker, 0700))
	testutil.Require(t, b.moveIndex(m) != nil, "expected an index receipt error")
	lock := b.libraryPath(".git/index.lock")
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("index released before receipt: %v", err)
	}
	b.must(os.Remove(blocker))
	b.sync()
	if _, err := os.Stat(lock); !os.IsNotExist(err) || b.head() != a.head() {
		t.Fatalf("couldn't finish recording the index after retry: %v", err)
	}
}

func TestRetryLeavesNewlyCheckedOutSubmoduleAlone(t *testing.T) {
	w, a := testLibrary(t)
	const dir = "extras/module"
	const file = dir + "/incoming.md"
	commit := func() {
		a.commitStaged("Update module")
		a.git("push", "origin", "HEAD:main")
	}
	a.git("update-index", "--add", "--cacheinfo", "160000,"+a.head()+","+dir)
	commit()
	b := w.claude("beta")
	a.git("update-index", "--force-remove", "--", dir)
	a.stage(file, "Incoming.\n")
	commit()
	m := stopAt(t, b, "index")
	b.must(os.MkdirAll(b.libraryPath(dir), 0755))
	run(t, b.libraryPath(dir), "git", "init", "-q")
	if _, err := b.Sync(); err == nil || !strings.Contains(err.Error(), "submodule") || b.head() != m.From {
		t.Fatalf("retry should stop before writing into the submodule: %v", err)
	}
	if _, err := os.Stat(b.libraryPath(file)); !os.IsNotExist(err) {
		t.Fatalf("retry wrote inside the submodule: %v", err)
	}
	b.must(os.Rename(b.libraryPath(dir), filepath.Join(b.env.Dir, "saved-module")))
	b.sync()
	testutil.Require(t, b.head() == m.To, "the update should finish when the submodule is moved away")
}
