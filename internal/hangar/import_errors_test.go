package hangar

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAnImportErrorSaysWhatToDoNext(t *testing.T) {
	w := newWorld(t)
	a := w.library()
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

// fakeSite makes git read a made-up address under base as the local repository repo.
func fakeSite(t *testing.T, repo, base string) string {
	t.Helper()
	siteLock.Lock()
	defer siteLock.Unlock()
	site := base + strconv.FormatInt(time.Now().UnixNano(), 36)
	run(t, repo, "git", "config", "--global", "--add", "url."+repo+".insteadOf", site)
	return site
}

func TestTheLinkAnImportErrorSuggestsWorks(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{"README.md": "# Notes\n"})
	run(t, repo, "git", "checkout", "--quiet", "-b", "release/v1")
	write(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	write(t, filepath.Join(repo, "skills", "c#sharp", "SKILL.md"), "---\nname: docx\ndescription: Read C# files.\n---\n")
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add skills")
	// A tag named like the branch and the folder, without the skill.
	run(t, repo, "git", "tag", "release/v1/skills/c#sharp", "main")
	site := fakeSite(t, repo, "https://github.com/hangar-test/")
	suggested := regexp.MustCompile(`such as (.+) imports one of them$`)

	for _, link := range []string{repo + "#skills", site + "/tree/release/v1/skills"} {
		_, err := a.ImportLink(link)
		if err == nil {
			t.Fatalf("importing %s should fail, since it holds two skills", link)
		}
		next := suggested.FindStringSubmatch(err.Error())
		if next == nil {
			t.Fatalf("importing %s: %v names no link to import instead", link, err)
		}
		if name, err := a.ImportLink(next[1]); err != nil || name != "docx" {
			t.Errorf("the suggested %s imported %q, %v, want docx", next[1], name, err)
		}
		a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/docx")}, nil))
	}
}

func TestASuggestedLinkKeepsASpaceAtTheEndOfAFolder(t *testing.T) {
	_, _, _, folder, err := parseLink(linkTo("/tmp/source", false, "", "skills/pdf "))
	if err == nil {
		folder, err = insideRepository(folder)
	}
	if err != nil || folder != "skills/pdf " {
		t.Errorf("the suggested link read back as folder %q, %v, want %q", folder, err, "skills/pdf ")
	}
}
