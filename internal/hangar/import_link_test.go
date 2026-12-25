package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestALinkCanBeAnyPageAddressPeopleCopy(t *testing.T) {
	for link, want := range map[string][2]string{
		"https://www.github.com/owner/repo/tree/main/skills/pdf":             {"https://github.com/owner/repo", "main/skills/pdf"},
		"https://gitlab.com/group/sub/repo/-/tree/main/skills/pdf":           {"https://gitlab.com/group/sub/repo", "main/skills/pdf"},
		"https://gitlab.com/group/repo/-/blob/main/skills/pdf/SKILL.md":      {"https://gitlab.com/group/repo", "main/skills/pdf"},
		"https://github.com/owner/repo/tree/main/skills/-/pdf":               {"https://github.com/owner/repo", "main/skills/-/pdf"},
		"https://git.example/team/-/repo.git":                                {"https://git.example/team/-/repo.git", ""},
		"https://gitlab.com/g/repo/-/blob/main/examples/-/tree/pdf/SKILL.md": {"https://gitlab.com/g/repo", "main/examples/-/tree/pdf"},
		"https://alice@git.example/team/repo/-/tree/main/skills/pdf":         {"https://alice@git.example/team/repo", "main/skills/pdf"},
		"https://gitlab.com/g/repo/-/tree/main/skills/pdf?ref_type=heads":    {"https://gitlab.com/g/repo", "main/skills/pdf"},
		"https://gitlab.com/g/repo/-/tree/main/two%0Alines/pdf":              {"https://gitlab.com/g/repo", "main/two\nlines/pdf"},
	} {
		repoURL, tree, _, _, err := parseLink(link)
		if err != nil || repoURL != want[0] || tree != want[1] {
			t.Errorf("parseLink(%q) = %q, %q, %v, want %q, %q", link, repoURL, tree, err, want[0], want[1])
		}
	}
}

func TestALinksFolderIsReadInsideTheRepository(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"SKILL.md":               "---\nname: root\ndescription: At the top.\n---\n",
		"skills/pdf/SKILL.md":    "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		".agents/notes/SKILL.md": "---\nname: notes\ndescription: Notes.\n---\n",
	})
	site := fakeSite(t, repo, "https://github.com/hangar-test/")

	// What follows # on a page address is a place on the page.
	testutil.CheckEqual(t, a.importLink(site+"/tree/main/skills/pdf#readme"), "pdf")
	testutil.CheckEqual(t, a.importLink(site+"/blob/main/SKILL.md#readme"), "root")
	top := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: top\ndescription: At the top.\n---\n"})
	testutil.CheckEqual(t, a.importLink(top+"#."), "top")
	testutil.CheckEqual(t, a.importLink(repo+"#./.agents/notes/"), "notes")
	if _, err := a.ImportLink(repo + "#../.."); err == nil || !strings.Contains(err.Error(), "outside the repository") {
		t.Errorf("#../.. should be refused as outside the repository, got %v", err)
	}
}

func TestAGitLabPageLinkCanNameASHA256Repository(t *testing.T) {
	a := newWorld(t).library()
	repo := filepath.Join(t.TempDir(), "source")
	write(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	run(t, repo, "git", "init", "--quiet", "--initial-branch=main", "--object-format=sha256")
	run(t, repo, "git", "add", "-A")
	sourceCommit(t, repo, "Add pdf")
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	testutil.CheckEqual(t, a.importLink(site+"/-/tree/main/skills/pdf"), "pdf")
}

func TestAGitLabPageLinkSuggestsAGitLabPageLink(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/docx/SKILL.md": "---\nname: docx\ndescription: Read Word files.\n---\n",
	})
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	_, err := a.ImportLink(site + "/-/tree/main/skills")
	next := regexp.MustCompile(`such as (\S+) imports one of them$`).FindStringSubmatch(fmt.Sprint(err))
	if next == nil || !strings.HasPrefix(next[1], site+"/-/tree/") {
		t.Fatalf("a GitLab page link to two skills should suggest a GitLab page link, got %v", err)
	}
	testutil.CheckEqual(t, a.importLink(next[1]), "docx")
}

func TestAGitLabLinkToATagReadsTheTag(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: From the branch.\n---\n"})
	run(t, repo, "git", "branch", "v1")
	// A branch named like the tag's full ref doesn't count when the page shows a tag.
	run(t, repo, "git", "branch", "refs/tags/v1")
	write(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: From the tag.\n---\n")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-am", "Tag")
	run(t, repo, "git", "tag", "v1")
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	// GitLab marks which one a page shows. Without the mark, the branch wins.
	for query, want := range map[string]string{"?ref_type=tags": "From the tag.", "?ref_type=TAGS": "From the tag.", "?ref_type=heads": "From the branch.", "": "From the branch."} {
		a.importLink(site + "/-/tree/v1/skills/pdf" + query)
		got, err := os.ReadFile(a.libraryPath("skills/pdf/SKILL.md"))
		if err != nil || !strings.Contains(string(got), want) {
			t.Errorf("importing with %q copied %q, %v, want it to say %q", query, got, err, want)
		}
		a.discard(a.changeID("skills/pdf"))
	}

	// A link to a tag that is gone doesn't fall back to the branch.
	run(t, repo, "git", "tag", "-d", "v1")
	if _, err := a.ImportLink(site + "/-/tree/v1/skills/pdf?ref_type=tags"); err == nil || !strings.Contains(err.Error(), "has no tag that this link names") {
		t.Errorf("a link to a deleted tag should be refused, got %v", err)
	}
}

func TestABranchNamedLikeAFullRefStillImports(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n"})
	run(t, repo, "git", "branch", "refs/release")
	site := fakeSite(t, repo, "https://github.com/hangar-test/")

	testutil.CheckEqual(t, a.importLink(site+"/tree/refs/release/skills/pdf"), "pdf")
}

func TestACommitInALinkWinsOverABranchNamedLikeIt(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: From the commit.\n---\n"})
	commit := strings.TrimSpace(run(t, repo, "git", "rev-parse", "HEAD"))
	// A branch whose name starts with the commit id, holding another pdf/SKILL.md.
	run(t, repo, "git", "checkout", "--quiet", "-b", commit+"/skills")
	write(t, filepath.Join(repo, "pdf", "SKILL.md"), "---\nname: pdf\ndescription: From the branch.\n---\n")
	run(t, repo, "git", "add", "-A")
	sourceCommit(t, repo, "Branch")
	run(t, repo, "git", "checkout", "--quiet", "main")
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	// GitLab ignores a ref_type other than heads or tags.
	for _, query := range []string{"", "?ref_type=commit"} {
		a.importLink(site + "/-/tree/" + commit + "/skills/pdf" + query)
		got, err := os.ReadFile(a.libraryPath("skills/pdf/SKILL.md"))
		if err != nil || !strings.Contains(string(got), "From the commit.") {
			t.Errorf("a link to a commit with %q copied %q, %v, want the commit's SKILL.md", query, got, err)
		}
		a.discard(a.changeID("skills/pdf"))
	}
}

func TestAGitHubLinkCanNameACommitOrABranchWithASlash(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})
	commit := strings.TrimSpace(run(t, repo, "git", "rev-parse", "HEAD"))
	run(t, repo, "git", "checkout", "--quiet", "-b", "feature/docx")
	write(t, filepath.Join(repo, "skills", "docx", "SKILL.md"), "---\nname: docx\ndescription: Read Word files.\n---\n")
	run(t, repo, "git", "add", "-A")
	sourceCommit(t, repo, "Add docx")
	run(t, repo, "git", "checkout", "--quiet", "main")
	// A tag named like the branch, without docx. The branch wins, as in git clone --branch.
	run(t, repo, "git", "tag", "feature/docx", "main")
	// Git reads this made-up GitHub address as the local repository, in this test's home.
	site := fakeSite(t, repo, "https://github.com/hangar-test/")

	for _, link := range []string{
		site + "/tree/" + commit + "/skills/pdf",
		site + "/blob/feature/docx/skills/docx/SKILL.md",
	} {
		if _, err := a.ImportLink(link); err != nil {
			t.Errorf("importing %s: %v", link, err)
		}
	}
	for _, item := range []string{"skills/pdf", "skills/docx"} {
		if _, waiting := a.changes()[a.changeID(item)]; !waiting {
			t.Errorf("%s should wait for review", item)
		}
	}
}

func TestAnImportErrorSaysWhatToDoNext(t *testing.T) {
	w, a := testLibrary(t)
	nested := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md":  "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		"skills/docx/SKILL.md": "---\nname: docx\ndescription: Read Word files.\n---\n",
	})
	one := w.sourceRepo(map[string]string{"template/SKILL.md": "---\nname: template\ndescription: A start.\n---\n"})
	spaced := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: Root Skill\ndescription: At the top.\n---\n"})
	reserved := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: aux\ndescription: At the top.\n---\n"})
	empty := w.sourceRepo(map[string]string{"README.md": "# Notes\n"})

	for link, want := range map[string]string{
		filepath.Join(t.TempDir(), "missing"): "git on this machine can clone it",
		nested:                                "holds 2 skills: skills/docx, skills/pdf",
		one:                                   "is in template. Import " + one + "#template/ instead",
		empty:                                 "holds no skill. Paste a link to the folder that holds the skill's SKILL.md",
		spaced:                                `names it "Root Skill". A name starts with an ASCII letter or digit, then may also hold dots, dashes and underscores. In a copy of the repository, put such a name on the name: line of its SKILL.md`,
		reserved:                              `"aux" is reserved on Windows. Pick another name. In a copy of the repository, put that name on the name: line of its SKILL.md`,
	} {
		if _, err := a.ImportLink(link); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("importing %s: got %v, want it to say %q", link, err, want)
		}
	}
}

// siteLock keeps parallel tests from writing the test home's git config at once.
var siteLock sync.Mutex

// fakeSite makes git read a made-up address under base as repo, a local path or address.
func fakeSite(t *testing.T, repo, base string) string {
	t.Helper()
	siteLock.Lock()
	defer siteLock.Unlock()
	site := base + strconv.FormatInt(time.Now().UnixNano(), 36)
	run(t, t.TempDir(), "git", "config", "--global", "--add", "url."+repo+".insteadOf", site)
	return site
}

func TestTheLinkAnImportErrorSuggestsWorks(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{"README.md": "# Notes\n"})
	run(t, repo, "git", "checkout", "--quiet", "-b", "release/v1")
	write(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	write(t, filepath.Join(repo, "skills", "c#sharp", "SKILL.md"), "---\nname: docx\ndescription: Read C# files.\n---\n")
	run(t, repo, "git", "add", "-A")
	sourceCommit(t, repo, "Add skills")
	// A tag named like the branch and the folder, without the skill.
	run(t, repo, "git", "tag", "release/v1/skills/c#sharp", "main")
	site := fakeSite(t, repo, "https://github.com/hangar-test/")
	suggested := regexp.MustCompile(`such as (.+) imports one of them$`)

	for _, link := range []string{repo + "#skills", site + "/tree/release/v1/skills"} {
		_, err := a.ImportLink(link)
		testutil.Require(t, err != nil, "importing %s should fail, since it holds two skills", link)
		next := suggested.FindStringSubmatch(err.Error())
		testutil.Require(t, next != nil, "importing %s: %v names no link to import instead", link, err)
		testutil.CheckEqual(t, a.importLink(next[1]), "docx")
		a.discard(a.changeID("skills/docx"))
	}
}

func TestASuggestedLinkKeepsASpaceAtTheEndOfAFolder(t *testing.T) {
	_, _, _, folder, err := parseLink(linkTo("/tmp/source", false, "", "skills/pdf "))
	if err == nil {
		folder, err = insideRepository(folder)
	}
	testutil.Check(t, err == nil && folder == "skills/pdf ", "the suggested link read back as folder %q, %v, want %q", folder, err, "skills/pdf ")
}

func TestALinkCantRunACommandOrLeaveItsFolder(t *testing.T) {
	w, a := testLibrary(t)
	repo := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: root\ndescription: At the top.\n---\n"})
	site := fakeSite(t, repo, "https://github.com/hangar-test/")
	ran := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	config := run(t, a.repo.Dir, "git", "config", "--local", "--list")

	for _, link := range []string{
		// Taken as an option, the first of these would import the skill.
		site + "/tree/--upload-pack=git-upload-pack",
		site + "/tree/--upload-pack=touch%20" + ran + "/x",
		site + "/tree/--output=" + ran,
		"--upload-pack=touch " + ran,
		"--config=core.sshCommand=touch " + ran,
		"ext::touch " + ran,
		"ssh://-oProxyCommand=touch%20" + ran + "/x",
		"-oProxyCommand=touch " + ran + ":x",
		repo + "#--output=" + ran,
		repo + "#../source",
		site + "/tree/main/../../source",
	} {
		if name, err := a.ImportLink(link); err == nil {
			t.Errorf("importing %q should fail, but it copied %s", link, name)
		}
	}
	testutil.Missing(t, ran)
	testutil.CheckEqual(t, run(t, a.repo.Dir, "git", "config", "--local", "--list"), config)
}

func TestAnImportLeavesARepositoryTheEnvironmentNamesAlone(t *testing.T) {
	other := t.TempDir()
	run(t, other, "git", "init", "--quiet")
	config := run(t, other, "git", "config", "--local", "--list")
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, filepath.Join(other, ".git"))
			_, err := (&Hangar{}).ImportLink("https://github.com/hangar-test/none/tree/" + strings.Repeat("a", 40))
			testutil.CheckError(t, err, name+" is set")
		})
	}
	testutil.CheckEqual(t, run(t, other, "git", "config", "--local", "--list"), config)
}

func TestAFolderNamedLikeAGitRevisionStillImports(t *testing.T) {
	w, a := testLibrary(t)
	files := map[string]string{}
	folders := []string{"a..HEAD", "-x", "a^{tree}", "a~1", "@{0}", "[a]", "a/b..c"}
	for _, folder := range folders {
		files[folder+"/SKILL.md"] = "---\nname: odd\ndescription: Odd.\n---\n" + folder
	}
	repo := w.sourceRepo(files)
	run(t, repo, "git", "config", "uploadpack.allowFilter", "true")
	address := fileAddress(repo)
	for _, folder := range folders {
		name := a.importLink(address + "#" + folder)
		got, err := os.ReadFile(a.libraryPath("skills/" + name + "/SKILL.md"))
		testutil.Check(t, err == nil && strings.HasSuffix(string(got), folder), "importing %s copied %q, %v", folder, got, err)
		a.discard(a.changeID("skills/" + name))
	}
}

// fileAddress makes git use its network protocol for a local repository, as a server would.
func fileAddress(repo string) string {
	return "file:///" + strings.TrimPrefix(filepath.ToSlash(repo), "/")
}
