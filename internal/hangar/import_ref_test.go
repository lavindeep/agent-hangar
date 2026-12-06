package hangar

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAGitHubLinkCanNameACommitOrABranchWithASlash(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{
		"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n",
	})
	commit := strings.TrimSpace(run(t, repo, "git", "rev-parse", "HEAD"))
	run(t, repo, "git", "checkout", "--quiet", "-b", "feature/docx")
	write(t, filepath.Join(repo, "skills", "docx", "SKILL.md"), "---\nname: docx\ndescription: Read Word files.\n---\n")
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Add docx")
	run(t, repo, "git", "checkout", "--quiet", "main")
	// A tag named like the branch, without docx. The branch wins, as in git clone --branch.
	run(t, repo, "git", "tag", "feature/docx", "main")
	// Git reads this made-up GitHub address as the local repository, in this test's home.
	site := "https://github.com/hangar-test/" + strconv.FormatInt(time.Now().UnixNano(), 36)
	run(t, repo, "git", "config", "--global", "--add", "url."+repo+".insteadOf", site)

	for _, link := range []string{
		site + "/tree/" + commit + "/skills/pdf",
		site + "/blob/feature/docx/skills/docx/SKILL.md",
	} {
		if _, err := a.ImportLink(link); err != nil {
			t.Errorf("importing %s: %v", link, err)
		}
	}
	for _, item := range []string{"skills/pdf", "skills/docx"} {
		if _, waiting := a.changes()[ChangeID(a.MachineID(), item)]; !waiting {
			t.Errorf("%s should wait for review", item)
		}
	}
}
