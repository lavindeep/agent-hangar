package hangar

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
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
