package hangar

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestSkillImportsRejectNamesWindowsCannotKeep(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{"device", []string{"scripts/CON/run"}, "Windows"},
		{"extension", []string{"aux.txt"}, "Windows"},
		{"colon", []string{"bad:colon.txt"}, "Windows"},
		{"dot", []string{"notes."}, "Windows"},
		{"space", []string{"docs /one"}, "Windows"},
		{"ignore", []string{"docs/.gitignore."}, "Windows"},
		{"backslash", []string{`docs\notes`}, "Windows"},
		{"files", []string{"README.md", "readme.md"}, "letter case"},
		{"unicode", []string{"Σ.md", "ς.md"}, "letter case"},
		{"folders", []string{"Docs/one", "docs/two"}, "letter case"},
		{"both", []string{"Docs", "docs/two"}, "letter case"},
	}

	// Add the names to the index directly so the source disk needn't support them.
	repo := w.sourceRepo(map[string]string{"SKILL.md": skill})
	blob := run(t, repo, "git", "rev-parse", "HEAD:SKILL.md")
	for _, tc := range cases {
		for _, file := range append(tc.paths, "SKILL.md") {
			run(t, repo, "git", "-c", "core.ignoreCase=false", "-c", "core.protectNTFS=false", "update-index", "--add", "--cacheinfo", "100644,"+blob+","+tc.name+"/"+file)
		}
	}
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add files")

	for _, tc := range cases {
		drop := "drop-" + tc.name
		files := map[string][]byte{drop + "/SKILL.md": []byte(skill)}
		for _, file := range tc.paths {
			files[drop+"/"+file] = []byte("notes")
		}
		err := a.ImportFiles("skill", drop, files)
		checkRejectedSkill(t, a, drop, err, tc.want, tc.paths[0])
		_, err = a.ImportLink(repo + "#" + tc.name)
		checkRejectedSkill(t, a, tc.name, err, tc.want, tc.paths[0])
	}
	err := a.ImportFiles("skill", "overlap", map[string][]byte{
		"SKILL.md":  []byte(skill),
		"docs":      []byte("file"),
		"docs/note": []byte("note"),
	})
	checkRejectedSkill(t, a, "overlap", err, "Rename", "docs")
}

func checkRejectedSkill(t *testing.T, a *machine, name string, err error, reason, file string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) || !strings.Contains(err.Error(), strconv.Quote(file)) {
		t.Errorf("importing %s: got %v, want an error naming %q and %q", name, err, file, reason)
	}
	if _, err := os.Lstat(a.libraryPath("skills/" + name)); !os.IsNotExist(err) {
		t.Errorf("importing %s left a folder behind: %v", name, err)
	}
}

func TestSkillImportsNeedTheActualFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 42\n"
	repo := w.sourceRepo(map[string]string{
		"module/SKILL.md":       skill,
		"asset/SKILL.md":        skill,
		"asset/data/logo.png":   pointer,
		"top/SKILL.md":          pointer,
		"notes/SKILL.md":        skill,
		"notes/docs/Read me.md": pointer + "\nThis is an example of a pointer.\n",
		"notes/.venv/ignored":   pointer,
	})
	commit := run(t, repo, "git", "rev-parse", "HEAD")
	run(t, repo, "git", "update-index", "--add", "--cacheinfo", "160000,"+commit+",module/lib/code")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add submodule")

	_, err := a.ImportLink(repo + "#module")
	checkRejectedSkill(t, a, "module", err, "submodule", "lib/code")
	_, err = a.ImportLink(repo + "#asset")
	checkRejectedSkill(t, a, "asset", err, "Git LFS", "data/logo.png")
	_, err = a.ImportLink(repo + "#top")
	checkRejectedSkill(t, a, "top", err, "Git LFS", "SKILL.md")
	err = a.ImportFiles("skill", "drop", map[string][]byte{
		"SKILL.md": []byte(skill),
		"logo.png": []byte(strings.ReplaceAll(pointer, "\n", "\r\n")),
	})
	checkRejectedSkill(t, a, "drop", err, "Git LFS", "logo.png")

	if _, err := a.ImportLink(repo); err == nil || !strings.Contains(err.Error(), "holds 4 skills") {
		t.Errorf("expected a list of skills, got %v", err)
	}
	_, err = a.ImportLink(repo + "#notes")
	a.must(err)
}
