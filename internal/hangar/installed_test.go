package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// A machine's copy of a library skill that differs only by its installed packages becomes a
// link, and the packages move into the library's folder so the tool still finds them. Each
// copy is saved to backup.zip first, so nothing lives only in the clone. None of it is a change.
func TestJoiningKeepsASkillsInstalledPackages(t *testing.T) {
	w := newWorld(t).seedLibrary()
	b := w.machine("beta", map[string]string{
		claudeEntry: skill,
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
		".claude/skills/review/.git/HEAD":                 "ref: refs/heads/main\n",
		".claude/skills/review/runtime/node_modules/x.js": "runtime\n",
		".claude/skills/review/.venv/pyvenv.cfg":          "home = /usr/bin\n",
		".codex/skills/review/SKILL.md":                   skill,
		".codex/skills/review/node_modules/pkg/index.js":  "codex\n",
	})
	reached := map[string]bool{}
	for _, tool := range []string{".claude", ".codex"} {
		testutil.Require(t, b.isLink(tool+"/skills/review"), "%s/skills/review should be a link to the library", tool)
		reached[b.read(tool+"/skills/review/node_modules/pkg/index.js")] = true
	}
	testutil.Equal(t, b.read(".claude/skills/review/runtime/node_modules/x.js"), "runtime\n")
	testutil.Equal(t, b.read(".claude/skills/review/.venv/pyvenv.cfg"), "home = /usr/bin\n")
	testutil.Require(t, len(reached) == 1, "both tools should reach the one node_modules in the library, got %v", reached)
	testutil.Missing(t, b.libraryPath("skills/review/.git"))
	saved := b.backupFiles()
	for name, want := range map[string]string{
		".claude/skills/review/.git/HEAD":                 "ref: refs/heads/main\n",
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
		".codex/skills/review/node_modules/pkg/index.js":  "codex\n",
	} {
		if saved[name] != want {
			t.Fatalf("backup.zip should hold %s as %q, got %q", name, want, saved[name])
		}
	}
	b.sync()
	b.noChanges()
}

// When the backup fails, the copy is left exactly as it was, packages included.
func TestAFailedBackupLeavesTheInstalledPackagesInPlace(t *testing.T) {
	w := newWorld(t).seedLibrary()
	write(t, filepath.Join(w.root, "beta", "hangar", "backup.zip"), "not a zip")
	b := w.machine("beta", map[string]string{
		claudeEntry: skill,
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
	})
	if b.isLink(".claude/skills/review") || b.read(".claude/skills/review/node_modules/pkg/index.js") != "claude\n" {
		t.Fatalf("the skill should stay as it was when backup.zip can't be read")
	}
}

// A found skill is offered without its Python environment, so adding it doesn't upload one.
func TestAFoundSkillIsOfferedWithoutItsPythonEnvironment(t *testing.T) {
	b := newWorld(t).machine("beta", map[string]string{
		".claude/skills/notes/SKILL.md":         "---\nname: notes\ndescription: Take notes.\n---\n\nWrite it down.\n",
		".claude/skills/notes/.venv/pyvenv.cfg": "home = /usr/bin\n",
	})
	id := b.changeID("skills/notes")
	change, found := b.changes()[id]
	if !found {
		t.Fatalf("the notes skill should be offered: %+v", b.changes())
	}
	for _, file := range change.Files {
		if strings.Contains(file.Path, ".venv") {
			t.Fatalf("the offer holds the Python environment: %+v", change.Files)
		}
	}
	b.accept(id)
	if tree := b.git("ls-tree", "-r", "--name-only", "HEAD", "--", "skills/notes"); strings.Contains(tree, ".venv") {
		t.Fatalf("adding the skill committed its Python environment:\n%s", tree)
	}
}

// A clone made before a clutter name was added gets the new rule before anything is
// staged, so accepting an edit right after an upgrade doesn't commit the .venv beside it.
func TestAnOlderClonesExcludeFileGainsNewClutterRules(t *testing.T) {
	a := newWorld(t).library()
	exclude := a.libraryPath(".git/info/exclude")
	owner := "# Ignore .venv/ locally\r\nscratch/\r\n .venv/\n"
	write(t, exclude, owner+".DS_Store\nThumbs.db\ndesktop.ini\n__pycache__/\nnode_modules/\n*.pyc\n")
	a.write(".claude/skills/review/.venv/pyvenv.cfg", "home = /usr/bin\n")
	a.write(claudeEntry, skill+"\nRead the tests too.\n")
	a.accept(a.changeID(reviewDir))
	if tree := a.git("ls-tree", "-r", "--name-only", "HEAD", "--", reviewDir); strings.Contains(tree, ".venv") || !strings.Contains(tree, "SKILL.md") {
		t.Fatalf("the accepted edit should hold SKILL.md and no .venv:\n%s", tree)
	}
	data, _ := os.ReadFile(exclude)
	if got := string(data); !strings.HasPrefix(got, owner) || !strings.Contains(got, "\n.venv/\n") {
		t.Fatalf("the exclude file should keep the owner's lines and gain a .venv/ rule:\n%q", got)
	}
}
