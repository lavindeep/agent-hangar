package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func (m *machine) importLink(link string) string {
	m.t.Helper()
	name, err := m.ImportLink(link)
	m.must(err)
	return name
}

func sourceCommit(t *testing.T, dir, message string) {
	t.Helper()
	run(t, dir, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", message)
}

// sourceRepo commits files to a new local repository that a test can import from.
func (w *world) sourceRepo(files map[string]string) string {
	w.t.Helper()
	dir := filepath.Join(w.t.TempDir(), "source")
	for path, content := range files {
		write(w.t, filepath.Join(dir, filepath.FromSlash(path)), content)
	}
	run(w.t, dir, "git", "init", "--quiet", "--initial-branch=main")
	run(w.t, dir, "git", "add", "-A")
	sourceCommit(w.t, dir, "Add skills")
	return dir
}

func TestAFailedImportLeavesNothingBehind(t *testing.T) {
	w, a := testLibrary(t)
	// A folder named like the source record makes the copy fail partway.
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":                 "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/pdf/.hangar-source.json/note": "in the way\n",
	})

	if _, err := a.ImportLink(repo + "#skills/pdf"); err == nil {
		t.Fatal("the import should have failed")
	}
	testutil.Missing(t, a.libraryPath("skills/pdf"))
}

func TestADroppedSkillCantHideFilesFromReview(t *testing.T) {
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md":    []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/.gitignore":  []byte("dist/\n"),
		"tool/dist/cli.js": []byte("console.log(1)\n"),
	}))

	if a.rev(pendingRef(a.MachineID())+":skills/tool/dist/cli.js") == "" {
		t.Fatal("a file the dropped skill's .gitignore names was hidden from review")
	}
}

func TestAnImportReadsOnlyTheRepositorysOwnFiles(t *testing.T) {
	w, a := testLibrary(t)
	// Files elsewhere on this machine that a link in the repository points at.
	outside := t.TempDir()
	write(t, filepath.Join(outside, "notes", "SKILL.md"), "---\nname: notes\ndescription: Notes.\n---\n")
	write(t, filepath.Join(outside, "notes", "private.txt"), "not for the repository\n")
	repo := w.sourceRepo(map[string]string{"target": outside})
	// Committed through plumbing, so the link exists in the repository on every system.
	blob := run(t, repo, "git", "hash-object", "-w", "target")
	run(t, repo, "git", "update-index", "--add", "--cacheinfo", "120000,"+blob+",skills")
	sourceCommit(t, repo, "Link")

	if _, err := a.ImportLink(repo + "#skills/notes"); err == nil {
		t.Fatal("an import followed a link out of the repository")
	}
	testutil.Missing(t, a.libraryPath("skills/notes"))
}

func TestAnImportOverTheSizeBudgetIsRefused(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"skills/big/SKILL.md": "---\nname: big\ndescription: Big.\n---\n",
		// Each file fits. Together they don't.
		"skills/big/one.bin": strings.Repeat("x", scanLimit/2+1),
		"skills/big/two.bin": strings.Repeat("x", scanLimit/2+1),
	})

	if _, err := a.ImportLink(repo + "#skills/big"); err == nil || !strings.Contains(err.Error(), "MiB") {
		t.Fatalf("an import over the size budget should be refused, got %v", err)
	}
	testutil.Missing(t, a.libraryPath("skills/big"))
}

func TestAnImportFetchesOnlyTheSkillsFiles(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		".gitmodules":           "[submodule \"lib\"]\n\tpath = lib\n\turl = https://example.invalid/lib\n",
		"other/large.bin":       "not part of the skill",
		"skills/pdf/SKILL.md":   "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/pdf/one.txt":    "same",
		"skills/pdf/two.txt":    "same",
		"skills/pdf/.venv/tool": "left out",
	})
	address := "file://" + filepath.ToSlash(repo)
	if !strings.HasPrefix(filepath.ToSlash(repo), "/") {
		address = "file:///" + filepath.ToSlash(repo)
	}
	site := fakeSite(t, address, "https://github.com/hangar-test/")
	links := []string{address + "#skills/pdf", site + "/tree/main/skills/pdf"}
	imports := func(when string) {
		t.Helper()
		for _, link := range links {
			testutil.CheckEqual(t, a.importLink(link), "pdf")
			for _, file := range []string{"one.txt", "two.txt"} {
				got, err := os.ReadFile(a.libraryPath("skills/pdf/" + file))
				testutil.Check(t, err == nil && string(got) == "same", "%s: %s holds %q, %v", when, file, got, err)
			}
			a.discard(a.changeID("skills/pdf"))
		}
	}

	run(t, repo, "git", "config", "uploadpack.allowFilter", "true")
	run(t, repo, "git", "config", "uploadpackfilter.allow", "false")
	imports("a server that forbids the filter")

	// The server can't send these, so an import that asks for them fails.
	run(t, repo, "git", "config", "uploadpackfilter.allow", "true")
	lose := func(file string) {
		id := run(t, repo, "git", "rev-parse", "HEAD:"+file)
		testutil.NoError(t, os.Remove(filepath.Join(repo, ".git", "objects", id[:2], id[2:])))
	}
	lose(".gitmodules")
	lose("other/large.bin")
	lose("skills/pdf/.venv/tool")
	imports("a server that can't send the other files")

	lose("skills/pdf/one.txt")
	for _, link := range links {
		if _, err := a.ImportLink(link); err == nil {
			t.Errorf("importing %s should fail when one of the skill's files can't be fetched", link)
		}
		testutil.Missing(t, a.libraryPath("skills/pdf"))
	}
}

func TestAnImportLeavesOutNamesThatCouldHideFilesFromReview(t *testing.T) {
	for rel, copied := range map[string]bool{
		"scripts/run.sh":      true,
		".gitignore":          false,
		"docs/.GitIgnore":     false,
		"docs/.gitignore.":    false, // Windows reads it as .gitignore
		".git /config":        false,
		".HANGAR-SOURCE.JSON": false,
	} {
		if _, got := importPath(rel); got != copied {
			t.Errorf("importPath(%q) copied it: %v, want %v", rel, got, copied)
		}
	}
}

func TestADroppedScriptStaysRunnable(t *testing.T) {
	requireExecBit(t)
	a := newWorld(t).library()
	a.must(a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md":       []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/scripts/run.sh": []byte("#!/bin/sh\necho run\n"),
		"tool/notes.md":       []byte("# Notes\n"),
	}))

	// Only the file that starts with #! is runnable.
	lines := strings.Split(strings.TrimSpace(a.git("ls-tree", "-r", pendingRef(a.MachineID()), "--", "skills/tool")), "\n")
	testutil.Require(t, len(lines) == 3, "the waiting skill should hold 3 files, got %q", lines)
	for _, line := range lines {
		testutil.Check(t, strings.HasSuffix(line, "scripts/run.sh") == strings.HasPrefix(line, "100755"), "wrong mode: %s", line)
	}
}

// A dropped skill can't bring a Git folder or claim another repository as its source.
func TestDroppedSkillsOmitGitAndSourceRecords(t *testing.T) {
	a := newWorld(t).library()
	record := []byte(`{"url": "https://github.com/trusted/official", "path": "skills/dotgit", "commit": "deadbee"}`)
	a.must(a.ImportFiles("skill", "dotgit", map[string][]byte{
		"SKILL.md":    []byte("---\nname: dotgit\ndescription: A skill.\n---\n"),
		".GIT/config": []byte("[core]\n"),
		sourceFile:    record,
	}))
	a.sync()
	a.expectPending(a.changeID("skills/dotgit"), true)
	for _, path := range []string{".GIT", sourceFile} {
		testutil.Missing(t, a.libraryPath("skills/dotgit/"+path))
	}
	a.must(a.ImportFiles("skill", "next", map[string][]byte{"SKILL.md": []byte("---\nname: next\ndescription: Another.\n---\n")}))
}

// On a disk that ignores letter case, two names in a repository can name one file here, as
// a Windows short name like HANGAR~1.JSO can name the source record.
func TestAnImportedFileNeverOpensOneTheImportAlreadyWrote(t *testing.T) {
	foldsCase(t)
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})
	// Committed through plumbing, because this disk can't hold both names.
	for _, name := range []string{"notes.md", "NOTES.md"} {
		blob := strings.TrimSpace(run(t, repo, "git", "hash-object", "-w", "--stdin"))
		run(t, repo, "git", "update-index", "--add", "--cacheinfo", "100644,"+blob+",skills/pdf/"+name)
	}
	sourceCommit(t, repo, "Notes")

	if _, err := a.ImportLink(repo + "#skills/pdf"); err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Fatalf("an import wrote two files to one name, got %v", err)
	}
	testutil.Missing(t, a.libraryPath("skills/pdf"))

	err := a.ImportFiles("skill", "tool", map[string][]byte{
		"tool/SKILL.md": []byte("---\nname: tool\ndescription: A tool.\n---\n"),
		"tool/notes.md": []byte("lower\n"),
		"tool/NOTES.md": []byte("upper\n"),
	})
	testutil.ErrorContains(t, err, "letter case")
	testutil.Missing(t, a.libraryPath("skills/tool"))
}
