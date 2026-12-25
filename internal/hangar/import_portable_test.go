package hangar

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSkillImportsRejectNamesWindowsCannotKeep(t *testing.T) {
	w, a := testLibrary(t)
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{"device", []string{"scripts/CON/run"}, "Windows"},
		{"extension", []string{"aux.txt"}, "Windows"},
		{"alias", []string{"GiT~1/notes.md"}, "Windows"},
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
	sourceCommit(t, repo, "Add files")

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
	w, a := testLibrary(t)
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 42\n"
	repo := w.sourceRepo(map[string]string{
		"module/SKILL.md":       skill,
		"asset/SKILL.md":        skill,
		"asset/data/logo.png":   strings.Replace(strings.Replace(pointer, "git-lfs", "hawser", 1), "\noid", "\n\noid", 1),
		"top/SKILL.md":          strings.Replace(pointer, "size", "ext-1-check sha256:"+strings.Repeat("c", 64)+"\nsize", 1),
		"notes/SKILL.md":        skill,
		"notes/docs/Read me.md": pointer + "\nThis is an example of a pointer.\n",
		"notes/.venv/ignored":   pointer,
	})
	commit := run(t, repo, "git", "rev-parse", "HEAD")
	run(t, repo, "git", "update-index", "--add", "--cacheinfo", "160000,"+commit+",module/lib/code")
	sourceCommit(t, repo, "Add submodule")

	_, err := a.ImportLink(repo + "#module")
	checkRejectedSkill(t, a, "module", err, "submodule", "lib/code")
	_, err = a.ImportLink(repo + "#module/lib/code")
	checkRejectedSkill(t, a, "code", err, "submodule", "module/lib/code")
	_, err = a.ImportLink(repo + "#asset")
	checkRejectedSkill(t, a, "asset", err, "Git LFS", "data/logo.png")
	_, err = a.ImportLink(repo + "#top")
	checkRejectedSkill(t, a, "top", err, "Git LFS", "SKILL.md")
	err = a.ImportFiles("skill", "drop", map[string][]byte{
		"SKILL.md": []byte(skill),
		"logo.png": []byte(strings.ReplaceAll(pointer, "\n", "\r\n") + " \t\r\n"),
	})
	checkRejectedSkill(t, a, "drop", err, "Git LFS", "logo.png")

	if _, err := a.ImportLink(repo); err == nil || !strings.Contains(err.Error(), "holds 4 skills") {
		t.Errorf("expected a list of skills, got %v", err)
	}
	_, err = a.ImportLink(repo + "#notes")
	a.must(err)
}

func TestImportRecognizesLFSPointersWithoutRejectingExamples(t *testing.T) {
	const header = "version https://git-lfs.github.com/spec/v1\n"
	hash := "sha256:" + strings.Repeat("f", 64) + "\n"
	ext := "ext-0-verify " + hash
	oid := "oid " + hash
	for _, data := range []string{
		"\n" + header + oid + "size +42\n",
		header + "\n" + oid + ext + "size 42\n",
		ext + header + oid + "size 42\n",
		"version http://git-media.io/v/2\n" + oid + "size 42\n",
		header + ext + ext + oid + "size 42\n",
		header + ext + oid + "size 0\n",
	} {
		testutil.Require(t, checkLFS("asset", []byte(data)) != nil, "missed Git LFS pointer %q", data)
	}
	for _, data := range []string{
		header + "ext-invalid\n" + oid + "size 1\n",
		header + ext + "ext-0-other " + hash + oid + "size 1\n",
		header + oid + "size 9999999999999999999999\n",
	} {
		if err := checkLFS("notes", []byte(data)); err != nil {
			t.Fatalf("mistook %q for a pointer", data)
		}
	}
}

func TestDroppedSubmodulesNeedFiles(t *testing.T) {
	a := newWorld(t).library()
	files := map[string][]byte{
		"tool/SKILL.md":                   []byte(skill),
		"tool/.gitmodules":                []byte("[submodule \"assets\"]\n\tpath = \"lib/my assets\" # required\n"),
		"tool/lib/my assets-old/logo.png": []byte("old"),
	}
	err := a.ImportFiles("skill", "tool", files)
	checkRejectedSkill(t, a, "tool", err, "submodule", "lib/my assets")
	files["tool/lib/my assets/logo.png"] = []byte("logo")
	files["tool/examples/.gitmodules"] = []byte("[submodule \"example\"]\npath = not-a-submodule\n")
	a.must(a.ImportFiles("skill", "tool", files))
}

func TestSecretBeforeLinkIsReportedFirst(t *testing.T) {
	a := newWorld(t).library()
	head := a.head()
	commit, err := a.commitOn(head, "Add a key and a link", a.owner(), func(ix *index) error {
		if err := ix.put("skills/review/key", []byte("sk-ant-"+strings.Repeat("a1B2", 10)), false); err != nil {
			return err
		}
		blob := a.rev(head + ":skills/review/SKILL.md")
		_, err := ix.run(nil, "update-index", "--add", "--cacheinfo", "120000,"+blob+",skills/review/link")
		return err
	})
	a.must(err)
	_, reasons := a.secretsIn(head, commit, []string{reviewDir})
	testutil.Contains(t, reasons[reviewDir], "skills/review/key line 1")
}

func TestAnImportRefusesNamesWindowsOrMacOSCantHold(t *testing.T) {
	a := newWorld(t).library()
	skillFile := []byte("---\nname: x\ndescription: X.\n---\n")
	for name, want := range map[string]string{
		"notes.": "ends with a dot",
		"aux":    "reserved",
		"Con":    "reserved",
		"COM1":   "reserved",
		"REVIEW": "letter case", // the library has skills/review
	} {
		err := a.ImportFiles("skill", name, map[string][]byte{"SKILL.md": skillFile})
		testutil.Check(t, err != nil && strings.Contains(err.Error(), want), "importing %q: got %v, want an error that says %q", name, err, want)
	}

	// A skill that waits on this machine is only on disk, not yet in the library.
	a.must(a.ImportFiles("skill", "notes", map[string][]byte{"SKILL.md": skillFile}))
	testutil.CheckError(t, a.ImportFiles("skill", "Notes", map[string][]byte{"SKILL.md": skillFile}), "letter case")
}
