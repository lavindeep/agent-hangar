package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ignoreOutside gives the clone the three kinds of ignore rule an owner can have outside an
// item: core.excludesFile, as in ~/.config/git/ignore, info/exclude, and a .gitignore at the
// top of the library. core.excludesFile is set on the clone alone, so other tests keep theirs.
func (m *machine) ignoreOutside() {
	m.t.Helper()
	global := filepath.Join(m.t.TempDir(), "ignore")
	write(m.t, global, "dist/\n.hangar-source.json\n")
	run(m.t, m.Folder(), "git", "config", "core.excludesFile", global)
	exclude := filepath.Join(m.Folder(), ".git", "info", "exclude")
	rules, err := os.ReadFile(exclude)
	m.must(err)
	write(m.t, exclude, string(rules)+"scripts/\n")
	write(m.t, filepath.Join(m.Folder(), ".gitignore"), "build/\n")
}

func (m *machine) filesIn(rev, item string) []string {
	m.t.Helper()
	return strings.Fields(run(m.t, m.Folder(), "git", "ls-tree", "-r", "--name-only", rev, "--", item))
}

func TestNoIgnoreRuleOutsideASkillHidesItsFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", nil)
	a.ignoreOutside()
	repo := w.sourceRepo(map[string]string{
		"skills/tool/SKILL.md":       "---\nname: tool\ndescription: A tool.\n---\n",
		"skills/tool/dist/cli.js":    "console.log('dist')\n",
		"skills/tool/scripts/run.sh": "echo run\n",
		"skills/tool/build/out.js":   "console.log('build')\n",
		"skills/tool/lib/cached.pyc": "compiled\n",
	})
	want := []string{"skills/tool/.hangar-source.json", "skills/tool/SKILL.md", "skills/tool/build/out.js", "skills/tool/dist/cli.js", "skills/tool/lib/cached.pyc", "skills/tool/scripts/run.sh"}
	id := ChangeID(a.MachineID(), "skills/tool")

	// A discard removes every file the import wrote, so it can be imported again.
	if _, err := a.ImportLink(repo + "#skills/tool"); err != nil {
		t.Fatal(err)
	}
	// An ignored folder the owner emptied goes too.
	a.must(os.Remove(filepath.Join(a.Folder(), "skills", "tool", "dist", "cli.js")))
	a.must(a.Discard([]string{id}, nil))
	if _, err := os.Stat(filepath.Join(a.Folder(), "skills", "tool")); !os.IsNotExist(err) {
		t.Fatalf("the discarded skill's folder is still there: %v", err)
	}
	if _, err := a.ImportLink(repo + "#skills/tool"); err != nil {
		t.Fatalf("importing again after a discard: %v", err)
	}

	// Every file waits for review, and reaches the other machine once accepted.
	a.sync()
	if got := a.filesIn(pendingRef(a.MachineID()), "skills/tool"); !slices.Equal(got, want) {
		t.Fatalf("the waiting skill holds %q, want %q", got, want)
	}
	var shown []string
	for _, file := range a.changes()[id].Files {
		shown = append(shown, file.Path)
	}
	if len(shown) != len(want) {
		t.Errorf("the change shows %q, want all of %q", shown, want)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	if got := b.filesIn("HEAD", "skills/tool"); !slices.Equal(got, want) {
		t.Errorf("beta's library holds %q, want %q", got, want)
	}

	// The secret check reads an ignored file too.
	leaky := w.sourceRepo(map[string]string{
		"SKILL.md":   "---\nname: leaky\ndescription: Leaks.\n---\n",
		"dist/is.js": "const token = 'sk-ant-" + strings.Repeat("a1B2", 10) + "'\n",
	})
	if _, err := a.ImportLink(leaky); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if change := a.changes()[ChangeID(a.MachineID(), "skills/leaky")]; !change.Held {
		t.Errorf("a secret in an ignored file should hold the import, got %+v", change.Checks)
	}
}

func TestNoIgnoreRuleHidesAFoundSkillsFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.ignoreOutside()
	write(t, a.path(".claude/skills/own/SKILL.md"), "---\nname: own\ndescription: Mine.\n---\n")
	write(t, a.path(".claude/skills/own/dist/cli.js"), "console.log('dist')\n")
	write(t, a.path(".claude/skills/own/build/out.js"), "console.log('build')\n")
	a.sync()

	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/own")}, nil))
	want := []string{"skills/own/SKILL.md", "skills/own/build/out.js", "skills/own/dist/cli.js"}
	if got := a.filesIn("origin/main", "skills/own"); !slices.Equal(got, want) {
		t.Errorf("the library holds %q, want %q", got, want)
	}
}

func TestNoIgnoreRuleHidesAnEditToASkill(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	write(t, filepath.Join(a.Folder(), ".gitignore"), "skills/new/\ndist/\n*.bak\n")
	write(t, filepath.Join(a.Folder(), "skills", "new", "SKILL.md"), "---\nname: new\ndescription: A rule hides it whole.\n---\n")
	// A file the owner staged with git add -f is still part of the edit.
	write(t, filepath.Join(a.Folder(), "skills", "review", "dist", "staged.js"), "console.log('staged')\n")
	run(t, a.Folder(), "git", "add", "-f", "skills/review/dist/staged.js")
	// A tool reads an agent only once it is accepted, so the owner's rule keeps this local.
	write(t, filepath.Join(a.Folder(), "agents", "reviewer.md.bak"), "An old copy.\n")
	// A repository inside a skill is the owner's own, and git can't add it file by file.
	vendor := filepath.Join(a.Folder(), "skills", "review", "vendor")
	write(t, filepath.Join(vendor, "cli.js"), "console.log('vendor')\n")
	run(t, vendor, "git", "init", "--quiet")
	a.sync()

	waiting := a.filesIn(pendingRef(a.MachineID()), ".")
	for file, want := range map[string]bool{"skills/new/SKILL.md": true, "skills/review/dist/staged.js": true, "agents/reviewer.md.bak": false, "skills/review/vendor/cli.js": false} {
		if slices.Contains(waiting, file) != want {
			t.Errorf("%s waiting for review: %v, want %v. The waiting changes hold %q", file, !want, want, waiting)
		}
	}
	// As on main, git clean leaves that repository, so the discard reports it still there.
	a.Discard([]string{ChangeID(a.MachineID(), "skills/review")}, nil)
	if _, err := os.Stat(filepath.Join(vendor, "cli.js")); err != nil {
		t.Errorf("a discard removed a file in the repository inside the skill: %v", err)
	}
}

func TestARepositoryInsideASkillKeepsItsFiles(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	vendor := filepath.Join(a.Folder(), "skills", "review", "vendor")
	write(t, filepath.Join(vendor, "README"), "Vendored.\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/review")}, nil))

	// The folder becomes a repository of its own, with a file the owner's rule ignores.
	run(t, vendor, "git", "init", "--quiet")
	write(t, filepath.Join(a.Folder(), ".gitignore"), "*.bak\n")
	write(t, filepath.Join(vendor, "draft.bak"), "A draft.\n")
	write(t, filepath.Join(a.Folder(), "skills", "review", "SKILL.md"), skill+"An edit.\n")
	a.sync()
	if slices.Contains(a.filesIn(pendingRef(a.MachineID()), "skills/review"), "skills/review/vendor/draft.bak") {
		t.Error("a file in the repository inside the skill was uploaded")
	}
	a.Discard([]string{ChangeID(a.MachineID(), "skills/review")}, nil)
	if _, err := os.Stat(filepath.Join(vendor, "draft.bak")); err != nil {
		t.Errorf("a discard removed a file in the repository inside the skill: %v", err)
	}
}

// Outside skills/, an item is linked one accepted file at a time, so the owner's ignore
// rules keep a file out of what is recorded, as they keep it out of review.
func TestOutsideSkillsTheOwnersRulesKeepAFileLocal(t *testing.T) {
	a := newWorld(t).library()
	agent := filepath.Join(a.Folder(), "agents", "reviewer.md")
	write(t, agent, "---\nname: reviewer\ndescription: Reviews.\n---\n")
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "agents/reviewer.md")}, nil))
	write(t, filepath.Join(a.Folder(), ".gitignore"), "*.bak\n")
	a.must(os.Remove(agent))
	write(t, filepath.Join(agent, "notes.bak"), "An old copy.\n")
	a.sync()
	if got := a.filesIn(pendingRef(a.MachineID()), "agents"); slices.Contains(got, "agents/reviewer.md/notes.bak") {
		t.Errorf("an ignored file that review doesn't show was recorded: %q", got)
	}
}

// main's clutter names leave a tool's usual output out of a skill.
func TestAToolsNamedOutputDoesntWait(t *testing.T) {
	a := newWorld(t).library()
	review := filepath.Join(a.Folder(), "skills", "review")
	write(t, filepath.Join(review, ".venv", ".gitignore"), "*\n")
	write(t, filepath.Join(review, ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	write(t, filepath.Join(review, ".ruff_cache", ".gitignore"), "*\n")
	write(t, filepath.Join(review, ".ruff_cache", "0.1", "x"), "cache\n")
	a.sync()
	if changes := a.changes(); len(changes) != 0 {
		t.Errorf("a tool's named output waits as %d changes, want none", len(changes))
	}
}

// Under any other name, a folder that ignores itself is part of the skill and waits, as the
// guide says. On purpose: this is no bug.
func TestASelfIgnoringFolderUnderAnotherNameWaits(t *testing.T) {
	a := newWorld(t).library()
	review := filepath.Join(a.Folder(), "skills", "review")
	write(t, filepath.Join(review, "venv", ".gitignore"), "*\n")
	write(t, filepath.Join(review, "venv", "pyvenv.cfg"), "home = /usr/bin\n")
	write(t, filepath.Join(review, "htmlcov", ".gitignore"), "# Created by coverage.py\n*\n")
	write(t, filepath.Join(review, "htmlcov", "index.html"), "<html></html>\n")
	a.sync()
	waiting := a.filesIn(pendingRef(a.MachineID()), "skills/review")
	for _, file := range []string{"skills/review/venv/pyvenv.cfg", "skills/review/htmlcov/index.html"} {
		if !slices.Contains(waiting, file) {
			t.Errorf("%s should wait as part of the skill, got %q", file, waiting)
		}
	}
}
