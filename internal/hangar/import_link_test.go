package hangar

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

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

func TestALinkCanBeAnyPageAddressPeopleCopy(t *testing.T) {
	for link, want := range map[string][2]string{
		"https://www.github.com/owner/repo/tree/main/skills/pdf":             {"https://github.com/owner/repo", "main/skills/pdf"},
		"https://gitlab.com/group/sub/repo/-/tree/main/skills/pdf":           {"https://gitlab.com/group/sub/repo", "main/skills/pdf"},
		"https://gitlab.com/group/repo/-/blob/main/skills/pdf/SKILL.md":      {"https://gitlab.com/group/repo", "main/skills/pdf"},
		"https://github.com/owner/repo/tree/main/skills/-/pdf":               {"https://github.com/owner/repo", "main/skills/-/pdf"},
		"https://git.example/team/-/repo.git":                                {"https://git.example/team/-/repo.git", ""},
		"https://gitlab.com/g/repo/-/blob/main/examples/-/tree/pdf/SKILL.md": {"https://gitlab.com/g/repo", "main/examples/-/tree/pdf"},
	} {
		repoURL, tree, _, err := parseLink(link)
		if err != nil || repoURL != want[0] || tree != want[1] {
			t.Errorf("parseLink(%q) = %q, %q, %v, want %q, %q", link, repoURL, tree, err, want[0], want[1])
		}
	}
}

func TestALinksFolderIsReadInsideTheRepository(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{
		"SKILL.md":               "---\nname: root\ndescription: At the top.\n---\n",
		"skills/pdf/SKILL.md":    "---\nname: pdf\ndescription: Read PDFs.\n---\n",
		".agents/notes/SKILL.md": "---\nname: notes\ndescription: Notes.\n---\n",
	})
	site := fakeSite(t, repo, "https://github.com/hangar-test/")

	// What follows # on a page address is a place on the page.
	if name, err := a.ImportLink(site + "/tree/main/skills/pdf#readme"); err != nil || name != "pdf" {
		t.Errorf("a page address with #readme imported %q, %v, want pdf", name, err)
	}
	if name, err := a.ImportLink(site + "/blob/main/SKILL.md#readme"); err != nil || name != "root" {
		t.Errorf("a page address of the top SKILL.md with #readme imported %q, %v, want root", name, err)
	}
	top := w.sourceRepo(map[string]string{"SKILL.md": "---\nname: top\ndescription: At the top.\n---\n"})
	if name, err := a.ImportLink(top + "#."); err != nil || name != "top" {
		t.Errorf("#. imported %q, %v, want the skill at the top", name, err)
	}
	if name, err := a.ImportLink(repo + "#./.agents/notes/"); err != nil || name != "notes" {
		t.Errorf("#./.agents/notes/ imported %q, %v, want notes", name, err)
	}
	if _, err := a.ImportLink(repo + "#../.."); err == nil || !strings.Contains(err.Error(), "outside the repository") {
		t.Errorf("#../.. should be refused as outside the repository, got %v", err)
	}
}

func TestAGitLabPageLinkCanNameASHA256Repository(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := filepath.Join(t.TempDir(), "source")
	write(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Read PDFs.\n---\n")
	run(t, repo, "git", "init", "--quiet", "--initial-branch=main", "--object-format=sha256")
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add pdf")
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	if name, err := a.ImportLink(site + "/-/tree/main/skills/pdf"); err != nil || name != "pdf" {
		t.Errorf("a GitLab page link to a SHA-256 repository imported %q, %v, want pdf", name, err)
	}
}
