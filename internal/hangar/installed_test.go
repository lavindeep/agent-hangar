package hangar

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A machine's copy of a library skill that differs only by its installed packages becomes a
// link, and the packages move into the library's folder so the tool still finds them. Each
// copy is saved to backup.zip first, so nothing lives only in the clone. None of it is a change.
func TestJoiningKeepsASkillsInstalledPackages(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/skills/review/SKILL.md":                  skill,
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
		".claude/skills/review/.git/HEAD":                 "ref: refs/heads/main\n",
		".claude/skills/review/runtime/node_modules/x.js": "runtime\n",
		".claude/skills/review/.venv/pyvenv.cfg":          "home = /usr/bin\n",
		".codex/skills/review/SKILL.md":                   skill,
		".codex/skills/review/node_modules/pkg/index.js":  "codex\n",
	})
	reached := map[string]bool{}
	for _, tool := range []string{".claude", ".codex"} {
		if !b.isLink(tool + "/skills/review") {
			t.Fatalf("%s/skills/review should be a link to the library", tool)
		}
		reached[b.read(tool+"/skills/review/node_modules/pkg/index.js")] = true
	}
	if got := b.read(".claude/skills/review/runtime/node_modules/x.js"); got != "runtime\n" {
		t.Fatalf("node_modules in a folder the library lacks should move too, got %q", got)
	}
	if got := b.read(".claude/skills/review/.venv/pyvenv.cfg"); got != "home = /usr/bin\n" {
		t.Fatalf("the skill's .venv should move along, got %q", got)
	}
	if len(reached) != 1 {
		t.Fatalf("both tools should reach the one node_modules in the library, got %v", reached)
	}
	if _, err := os.Lstat(filepath.Join(b.Folder(), "skills", "review", ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git moved into the library: %v", err)
	}
	archive, err := zip.OpenReader(filepath.Join(b.env.Dir, "backup.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	saved := map[string]string{}
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		saved[file.Name] = string(data)
	}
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
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("installed packages in the library's folder shouldn't be a change: %+v", changes)
	}
}

// When the backup fails, the copy is left exactly as it was, packages included.
func TestAFailedBackupLeavesTheInstalledPackagesInPlace(t *testing.T) {
	w := newWorld(t)
	w.library()
	write(t, filepath.Join(w.root, "beta", "hangar", "backup.zip"), "not a zip")
	b := w.machine("beta", map[string]string{
		".claude/skills/review/SKILL.md":                  skill,
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
	})
	if b.isLink(".claude/skills/review") || b.read(".claude/skills/review/node_modules/pkg/index.js") != "claude\n" {
		t.Fatalf("the skill should stay as it was when backup.zip can't be read")
	}
}

// A found skill is offered without its Python environment, so adding it doesn't upload one.
func TestAFoundSkillIsOfferedWithoutItsPythonEnvironment(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/skills/notes/SKILL.md":         "---\nname: notes\ndescription: Take notes.\n---\n\nWrite it down.\n",
		".claude/skills/notes/.venv/pyvenv.cfg": "home = /usr/bin\n",
	})
	id := ChangeID(b.MachineID(), "skills/notes")
	change, found := b.changes()[id]
	if !found {
		t.Fatalf("the notes skill should be offered: %+v", b.changes())
	}
	for _, file := range change.Files {
		if strings.Contains(file.Path, ".venv") {
			t.Fatalf("the offer holds the Python environment: %+v", change.Files)
		}
	}
	b.must(b.Accept([]string{id}, nil))
	if tree := run(t, b.Folder(), "git", "ls-tree", "-r", "--name-only", "HEAD", "--", "skills/notes"); strings.Contains(tree, ".venv") {
		t.Fatalf("adding the skill committed its Python environment:\n%s", tree)
	}
}

// A clone made before a clutter name was added gets the new rule at its next sync, so an
// edit to a skill doesn't commit the .venv beside it.
func TestAnOlderClonesExcludeFileGainsNewClutterRules(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	exclude := filepath.Join(a.Folder(), ".git", "info", "exclude")
	write(t, exclude, "# the owner's own rule\nscratch/\n.DS_Store\nThumbs.db\ndesktop.ini\n__pycache__/\nnode_modules/\n*.pyc\n")
	write(t, a.path(".claude/skills/review/.venv/pyvenv.cfg"), "home = /usr/bin\n")
	write(t, a.path(".claude/skills/review/SKILL.md"), skill+"\nRead the tests too.\n")
	a.sync()
	id := ChangeID(a.MachineID(), "skills/review")
	if _, found := a.changes()[id]; !found {
		t.Fatalf("the edit should wait: %+v", a.changes())
	}
	a.must(a.Accept([]string{id}, nil))
	if tree := run(t, a.Folder(), "git", "ls-tree", "-r", "--name-only", "HEAD", "--", "skills/review"); strings.Contains(tree, ".venv") {
		t.Fatalf("the edit committed the skill's .venv:\n%s", tree)
	}
	data, _ := os.ReadFile(exclude)
	if got := string(data); !strings.HasPrefix(got, "# the owner's own rule\nscratch/\n") || !strings.Contains(got, ".venv/") {
		t.Fatalf("the exclude file should keep the owner's rules and gain .venv/:\n%s", got)
	}
}
