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
// link, and the packages move into the library's folder so the tool still finds them. A
// second copy's packages, and .git, go to backup.zip instead. None of it is a change.
func TestJoiningKeepsASkillsInstalledPackages(t *testing.T) {
	w := newWorld(t)
	w.library()
	b := w.machine("beta", map[string]string{
		".claude/skills/review/SKILL.md":                  skill,
		".claude/skills/review/node_modules/pkg/index.js": "claude\n",
		".claude/skills/review/.git/HEAD":                 "ref: refs/heads/main\n",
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
	if saved[".claude/skills/review/.git/HEAD"] == "" {
		t.Fatalf("Claude's .git should be in backup.zip: %v", saved)
	}
	other := map[bool]string{true: "codex\n", false: "claude\n"}[reached["claude\n"]]
	found := false
	for name, data := range saved {
		found = found || strings.HasSuffix(name, "node_modules/pkg/index.js") && data == other
	}
	if !found {
		t.Fatalf("the node_modules that couldn't move should be in backup.zip: %v", saved)
	}
	b.sync()
	if changes := b.changes(); len(changes) != 0 {
		t.Fatalf("installed packages in the library's folder shouldn't be a change: %+v", changes)
	}
}
