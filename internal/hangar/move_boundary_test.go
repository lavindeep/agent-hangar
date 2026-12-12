package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStagedDraftIsNotAnOffer(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "instructions/default.md"
	original := b.read(".claude/CLAUDE.md")
	write(t, b.libraryPath(path), "Staged only\n")
	run(t, b.Folder(), "git", "add", path)
	write(t, b.libraryPath(path), original)
	acceptEdit(a, skill+"Alpha's new line.\n")
	b.sync()
	if got := b.changes(); len(got) != 0 || run(t, b.Folder(), "git", "show", ":"+path) != "Staged only" {
		t.Fatalf("a staged-only draft should wait in Git, got %+v", got)
	}
}

func TestStagedConflictLeavesTheCloneUsable(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "skills/review/SKILL.md"
	write(t, b.libraryPath(path), skill+"First draft.\n")
	run(t, b.Folder(), "git", "add", path)
	write(t, b.libraryPath(path), skill+"Second draft.\n")
	acceptEdit(a, skill+"Alpha's edit.\n")
	report, err := b.Sync()
	if err != nil || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "staged") {
		t.Fatalf("want a staged-change problem before moving any file, got %v %v", err, report.Problems)
	}
	unlock, err := b.lock()
	b.must(err)
	unlock()
	if run(t, b.Folder(), "git", "show", ":"+path) != strings.TrimSpace(skill+"First draft.\n") || b.read(".claude/"+path) != skill+"Second draft.\n" {
		t.Fatal("sync should preserve both versions")
	}
}

func TestMoveNeverSurveysAnIncompleteCheckout(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Alpha's new line.\n")
	stopAt(t, b, "index")
	b.must(os.Remove(filepath.Join(b.stagePath(), "new", "skills/review/SKILL.md")))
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

func TestAutoStopsWhenTheFirstMoveFails(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.env.Quiet = time.Minute
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"Edit.\n")
	write(t, a.path(".claude/CLAUDE.md"), "A new rule.\n")
	a.sync()
	later := a.env.Now().Add(a.env.Quiet + time.Second)
	a.env.Now = func() time.Time { return later }
	before := a.head()
	m := stopAt(t, a, "index")
	if m.From != before || m.To != run(t, w.remote, "git", "rev-parse", "main") || run(t, w.remote, "git", "rev-list", "--count", before+"..main") != "1" {
		t.Fatal("auto continued after the first checkout failed")
	}
	a.sync()
	if a.head() != run(t, w.remote, "git", "rev-parse", "main") || len(a.changes()) != 0 {
		t.Fatal("a retry should finish both changes")
	}
}

func TestIndexReplacementIsItsOwnRecoveryMarker(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "skills/review/SKILL.md"
	old := b.rev("HEAD:" + path)
	acceptEdit(a, skill+"From alpha.\n")
	stopMove(t, b)
	if _, err := os.Stat(filepath.Join(b.stagePath(), "index")); !os.IsNotExist(err) || b.rev(":"+path) == old {
		t.Fatal("installing the index must consume the prepared copy")
	}
	run(t, b.Folder(), "git", "add", path)
	write(t, b.libraryPath(path), skill+"Working draft.\n")
	b.sync()
	if b.rev(":"+path) != old || b.read(".claude/"+path) != skill+"Working draft.\n" {
		t.Fatal("a retry overwrote one of beta's drafts")
	}
}

func TestResumedUpdateFinishesEveryUntouchedFile(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	const path = item + "/SKILL.md"
	write(t, a.libraryPath(item+"/guide.md"), "Alpha's guide.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, a.libraryPath(item+"/notes.md"), "New notes.\n")
	acceptEdit(a, skill+"See notes.md.\n")
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "0")))
	b.must(os.Link(filepath.Join(b.stagePath(), "new", path), b.libraryPath(path)))
	b.must(os.Rename(filepath.Join(b.stagePath(), "new", path), filepath.Join(b.stagePath(), "done-0")))
	write(t, b.libraryPath(item+"/guide.md"), "Beta's own guide.\n")
	b.sync()
	if got := b.read(".claude/" + item + "/notes.md"); got != "New notes.\n" || b.read(".claude/"+item+"/guide.md") != "Beta's own guide.\n" {
		t.Fatal("an edit in a different file blocked the rest of a skill update")
	}
	if !b.changes()[ChangeID(b.MachineID(), item)].Stale {
		t.Fatal("the guide was edited before the complete update arrived")
	}
}

func TestMoveRestoresPrunedFolders(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	const path = item + "/assets/config"
	write(t, a.libraryPath(path), "Config.\n")
	write(t, a.libraryPath(item+"/notes.md"), "Notes.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	a.must(os.RemoveAll(a.libraryPath(item)))
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "1")))
	b.must(os.Remove(b.libraryPath(item + "/assets")))
	write(t, b.libraryPath(item+"/notes.md"), "Beta's notes.\n")
	b.sync()
	if got, err := os.ReadFile(b.libraryPath(path)); err != nil || string(got) != "Config.\n" {
		t.Fatalf("expected the original config in the draft, got %q, %v", got, err)
	}
}

func TestMoveFollowsCaseOnlyRename(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	write(t, a.libraryPath(item+"/Notes.md"), "One.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	commit, err := a.commitOn(a.head(), "Rename Notes.md", a.owner(), func(ix *index) error {
		if err := ix.drop(item + "/Notes.md"); err != nil {
			return err
		}
		return ix.put(item+"/notes.md", []byte("Two.\n"), false)
	})
	a.must(err)
	run(t, a.Folder(), "git", "push", "origin", commit+":main")
	b.sync()
	if got := b.read(".claude/" + item + "/notes.md"); got != "Two.\n" || len(b.changes()) != 0 {
		t.Fatalf("the renamed file should be present and clean, got %q", got)
	}
}

func TestMovePreservesUnmanagedGitEntries(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("this filesystem may not allow byte paths")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "file-\xff"
	for _, text := range []string{"first", "second"} {
		write(t, a.libraryPath(path), text)
		a.must(os.Symlink(path, a.libraryPath(text)))
		run(t, a.Folder(), "git", "add", "--", path, text)
		run(t, a.Folder(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", text)
		run(t, a.Folder(), "git", "push", "origin", "HEAD:main")
		stopMove(t, b)
		b.sync()
		if dest, err := os.Readlink(b.libraryPath(text)); err != nil || dest != path {
			t.Fatalf("link changed: %q, %v", dest, err)
		}
		data, err := os.ReadFile(b.libraryPath(path))
		if err != nil || string(data) != text {
			t.Fatalf("file changed: %q, %v", data, err)
		}
	}
}

func TestAReplacementBlockedByANewDraftStaysReviewable(t *testing.T) {
	for _, tc := range []struct{ name, old, next string }{
		{"file to folder", "notes", "notes/overview.md"},
		{"folder to file", "notes/overview.md", "notes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			const item = "skills/review"
			write(t, a.libraryPath(item+"/"+tc.old), "First.\n")
			acceptEdit(a, skill)
			b := w.machine("beta", map[string]string{".claude/x": ""})
			a.must(os.RemoveAll(a.libraryPath(item + "/notes")))
			write(t, a.libraryPath(item+"/"+tc.next), "Second.\n")
			acceptEdit(a, skill)
			stopMove(t, b)
			write(t, b.libraryPath(item+"/"+tc.old), "Draft.\n")
			b.sync()
			b.sync()
			c := b.changes()[ChangeID(b.MachineID(), item)]
			if b.head() != a.head() || !c.Stale || c.Version == "" || b.read(".claude/"+item+"/"+tc.old) != "Draft.\n" {
				t.Fatalf("expected a reviewable draft and a usable clone, got %+v", c)
			}
		})
	}
}

func TestEditorSaveWhileThePreviousFileIsSetAside(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const path = "skills/review/SKILL.md"
	acceptEdit(a, skill+"Incoming.\n")
	stopMove(t, b)
	b.must(os.Rename(b.libraryPath(path), filepath.Join(b.stagePath(), "0")))
	const draft = skill + "From my editor.\n"
	write(t, b.libraryPath(path), draft)
	b.sync()
	if got := b.read(".claude/" + path); got != draft || !b.changes()[ChangeID(b.MachineID(), "skills/review")].Stale {
		t.Fatalf("save during checkout must survive as a stale draft, got %q", got)
	}
}

func TestInterruptedSkillRenameDoesNotRestoreObsoleteFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	write(t, a.libraryPath(item+"/obsolete.md"), "Old guide.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	commit, err := a.commitOn(a.head(), "Rename skill", a.owner(), func(ix *index) error {
		if err := ix.drop(item); err != nil {
			return err
		}
		return ix.put("skills/Review/SKILL.md", []byte(skill), false)
	})
	a.must(err)
	run(t, a.Folder(), "git", "push", "origin", commit+":main")
	stopAt(t, b, "refs/heads/main")
	b.sync()
	if _, err := os.Stat(b.libraryPath("skills/Review/obsolete.md")); !os.IsNotExist(err) {
		t.Fatalf("an obsolete guide came back after a case-only rename: %v", err)
	}
	if got, err := os.ReadFile(b.libraryPath("skills/Review/SKILL.md")); err != nil || string(got) != skill {
		t.Fatalf("renamed skill is missing: %q, %v", got, err)
	}
}

func TestMoveHoldsAnEditAfterTheLastInstall(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	const item = "skills/review"
	const guide = item + "/guide.md"
	write(t, a.libraryPath(guide), "Original.\n")
	acceptEdit(a, skill)
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Incoming.\n")
	stopAt(t, b, "refs/heads/main")
	write(t, b.libraryPath(guide), "Unfinished.\n")
	b.sync()
	if !b.changes()[ChangeID(b.MachineID(), item)].Stale {
		t.Fatal("a draft saved before the move finished must wait for review")
	}
}

func TestMoveKeepsWritesToBothVersions(t *testing.T) {
	const path = "skills/review/SKILL.md"
	for _, which := range []string{"original", "both", "deletion", "interrupted restore"} {
		t.Run(which, func(t *testing.T) {
			both := which == "both"
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			acceptEdit(a, skill+"Incoming.\n")
			stopAt(t, b, "refs/heads/main")
			// A save through the original file handle lands on this inode.
			old := skill + "Saved through the original editor.\n"
			write(t, filepath.Join(b.stagePath(), "0"), old)
			want := old
			if both || which == "interrupted restore" {
				want = skill + "Also edited after checkout.\n"
				write(t, b.libraryPath(path), want)
			}
			if which == "interrupted restore" {
				// The previous editor undoes its edit while recovery has
				// the new draft set aside for inspection.
				parked := filepath.Join(b.stagePath(), "0")
				b.must(os.Rename(b.libraryPath(path), parked+"-later"))
				write(t, parked, skill)
				b.sync()
				b.sync()
				if got := b.read(".claude/" + path); got != want {
					t.Fatalf("lost the new draft: %q", got)
				}
				return
			}
			b.sync()
			if got := b.read(".claude/" + path); got != want {
				t.Fatalf("working file is %q, want %q", got, want)
			}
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
			if both && !b.backupHolds(old) {
				t.Fatal("the draft written through the old handle was lost")
			}
			if !b.changes()[ChangeID(b.MachineID(), "skills/review")].Stale {
				t.Fatal("the update needs review")
			}
		})
	}
}

func TestMoveKeepsDraftWhenRecoveryDataGoesMissing(t *testing.T) {
	for _, step := range []string{"index", "journal"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			b := w.machine("beta", map[string]string{".claude/x": ""})
			const path = "skills/review/SKILL.md"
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
			if data, err := os.ReadFile(draft); err != nil || string(data) != "Draft.\n" {
				t.Fatalf("draft missing after recovery: %q, %v", data, err)
			}
		})
	}
}

func TestRetryAfterInterruptedCheckoutCleanup(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Incoming.\n")
	stopAt(t, b, "refs/heads/main")
	run(t, b.Folder(), "git", "update-ref", mainRef, a.head())

	// Cleanup leaves the receipt in place until the last parked file is gone.
	dir := b.stagePath()
	b.must(os.Rename(filepath.Join(dir, "owner"), filepath.Join(dir, "complete")))
	b.must(os.Remove(b.movePath()))
	b.must(os.Remove(filepath.Join(dir, "indexed")))
	b.sync()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the retired checkout still exists: %v", err)
	}
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill+"Incoming.\n" {
		t.Fatalf("cleanup changed the installed file: %q", got)
	}
}

func TestEditorSaveAfterFirstSurvey(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	const file = "skills/review/SKILL.md"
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
	if b.read(".claude/"+file) != skill+late || !b.changes()[ChangeID(b.MachineID(), "skills/review")].Stale {
		t.Fatal("the original draft should wait for review against its old base")
	}
	if _, err := os.Stat(b.stagePath()); !os.IsNotExist(err) {
		t.Fatalf("checkout still present after rechecking the originals: %v", err)
	}
}

func TestNoteSavedAfterDeletionScan(t *testing.T) {
	for _, step := range []string{"resume", "replacement"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			a := w.library()
			const item = "skills/review"
			write(t, a.libraryPath(item+"/guide.md"), "Original guide.\n")
			acceptEdit(a, skill)
			b := w.machine("beta", map[string]string{".claude/x": ""})
			a.must(os.RemoveAll(a.libraryPath(item)))
			a.sync()
			a.must(a.Accept([]string{ChangeID(a.MachineID(), item)}, nil))
			m := stopAt(t, b, "refs/heads/main")
			run(t, b.Folder(), "git", "update-ref", mainRef, m.To)
			l, err := b.checkedLocal()
			b.must(err)
			b.must(b.endMove(m, &l))
			write(t, b.libraryPath(item+"/late.md"), "New notes.\n")
			// Stop after the first link, before the guide has been restored.
			b.noticeItem(&l, m.From, item)
			b.must(b.saveLocal(l))
			b.must(os.Link(filepath.Join(b.stagePath(), "0"), b.libraryPath(item+"/SKILL.md")))
			if step == "replacement" {
				b.must(os.RemoveAll(b.libraryPath(item)))
				write(t, b.libraryPath(item+"/SKILL.md"), skill+"New local skill.\n")
				b.sync()
				if _, err := os.Stat(b.libraryPath(item + "/guide.md")); !os.IsNotExist(err) {
					t.Fatalf("the replacement skill received an old guide: %v", err)
				}
				return
			}
			b.sync()
			s, ok := b.readState(b.MachineID())
			if got, err := os.ReadFile(b.libraryPath(item + "/guide.md")); err != nil || string(got) != "Original guide.\n" {
				t.Fatalf("the rest of the skill was lost: %q (%v)", got, err)
			}
			if got, err := os.ReadFile(b.libraryPath(item + "/SKILL.md")); err != nil || string(got) != skill ||
				!ok || len(s.Pending) != 1 || s.Pending[0].Base != b.rev(m.From+":"+item) {
				t.Fatalf("late note needs its skill and original base, got file %q (%v), report %+v", got, err, s.Pending)
			}
		})
	}
}

func TestRetryAfterIndexReceiptFailure(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	acceptEdit(a, skill+"Updated.\n")
	m := stopAt(t, b, "index")
	// A directory at the receipt path makes the final rename fail.
	blocker := filepath.Join(b.stagePath(), "indexed")
	b.must(os.Mkdir(blocker, 0700))
	if err := b.moveIndex(m); err == nil {
		t.Fatal("expected an index receipt error")
	}
	lock := filepath.Join(b.Folder(), ".git", "index.lock")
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
	w := newWorld(t)
	a := w.library()
	const dir = "extras/module"
	const file = dir + "/incoming.md"
	commit := func() {
		run(t, a.Folder(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "Update module")
		run(t, a.Folder(), "git", "push", "origin", "HEAD:main")
	}
	run(t, a.Folder(), "git", "update-index", "--add", "--cacheinfo", "160000,"+a.head()+","+dir)
	commit()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	run(t, a.Folder(), "git", "update-index", "--force-remove", "--", dir)
	write(t, a.libraryPath(file), "Incoming.\n")
	run(t, a.Folder(), "git", "add", "--", file)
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
	if b.head() != m.To {
		t.Fatal("the update should finish when the submodule is moved away")
	}
}
