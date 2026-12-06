package hangar

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAnOfflineEditIsNotTakenForOneTheLibraryGotElsewhere(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	c := w.machine("gamma", map[string]string{".claude/x": ""})
	write(t, c.path(".claude/skills/review/SKILL.md"), skill+"From gamma.\n")
	c.sync()
	write(t, c.path(".claude/CLAUDE.md"), "Gamma draft.\n")

	// Alpha writes the same text on its own, then accepts gamma's skill edit.
	write(t, a.path(".claude/CLAUDE.md"), "Gamma draft.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	a.must(a.Accept([]string{ChangeID(c.MachineID(), "skills/review")}, nil))
	write(t, a.path(".claude/CLAUDE.md"), "Later.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))

	c.sync()
	if got := c.read(".claude/CLAUDE.md"); got != "Gamma draft.\n" {
		t.Fatalf("gamma's offline draft was replaced: %q", got)
	}
}

func TestAModeEditSurvivesAnUnrelatedAccept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	script := filepath.Join(a.Folder(), "skills", "review", "SKILL.md")
	a.must(os.Chmod(script, 0o755))
	write(t, a.path(".claude/CLAUDE.md"), "Be brief.\nAnd kind.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "instructions/default.md")}, nil))
	info, err := os.Stat(script)
	a.must(err)
	if info.Mode()&0o111 == 0 {
		t.Fatalf("the unaccepted chmod +x was undone: %v", info.Mode())
	}
}

func TestARolledBackModeEditDoesNotComeBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	script := filepath.Join(b.Folder(), "skills", "review", "SKILL.md")
	b.must(os.Chmod(script, 0o755))
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	info, err := os.Stat(script)
	b.must(err)
	if info.Mode()&0o111 != 0 || len(b.changes()) != 0 {
		t.Fatalf("beta kept the rolled back chmod +x: %v, waiting %+v", info.Mode(), b.changes())
	}
}

// A clone on a file system that doesn't keep the execute bit, such as FAT, has
// core.fileMode false, and its files can all look executable. Only the content counts there.
func TestARolledBackEditFollowsTheLibraryWhereGitIgnoresTheExecuteBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	run(t, b.Folder(), "git", "config", "core.fileMode", "false")
	script := filepath.Join(b.Folder(), "skills", "review", "SKILL.md")
	b.must(os.Chmod(script, 0o755))
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"From beta.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	if got := b.read(".claude/skills/review/SKILL.md"); got != skill || len(b.changes()) != 0 {
		t.Fatalf("beta kept the rolled back edit: %q, waiting %+v", got, b.changes())
	}
}

func TestALinkWithTheRolledBackContentIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	run(t, b.Folder(), "git", "config", "core.fileMode", "false")
	script := filepath.Join(b.Folder(), "skills", "review", "SKILL.md")
	write(t, script, skill+"From beta.\n")
	b.sync()
	a.sync()
	a.must(a.Accept([]string{ChangeID(b.MachineID(), "skills/review")}, nil))

	// Offline, beta swaps the file for a link to the same text.
	elsewhere := filepath.Join(t.TempDir(), "SKILL.md")
	write(t, elsewhere, skill+"From beta.\n")
	b.must(os.Remove(script))
	b.must(os.Symlink(elsewhere, script))
	a.must(a.Rollback(a.Overview().History[0].Commit))

	b.sync()
	if target, err := os.Readlink(script); err != nil || target != elsewhere {
		t.Fatalf("beta's link was replaced: %q, %v", target, err)
	}
}
