package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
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

func TestAGitLabPageLinkSuggestsAGitLabPageLink(t *testing.T) {
	w := newWorld(t)
	a := w.library()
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
	if name, err := a.ImportLink(next[1]); err != nil || name != "docx" {
		t.Errorf("the suggested %s imported %q, %v, want docx", next[1], name, err)
	}
}

func TestAGitLabLinkToATagReadsTheTag(t *testing.T) {
	w := newWorld(t)
	a := w.library()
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
		if _, err := a.ImportLink(site + "/-/tree/v1/skills/pdf" + query); err != nil {
			t.Fatalf("importing with %q: %v", query, err)
		}
		got, err := os.ReadFile(filepath.Join(a.Folder(), "skills", "pdf", "SKILL.md"))
		if err != nil || !strings.Contains(string(got), want) {
			t.Errorf("importing with %q copied %q, %v, want it to say %q", query, got, err, want)
		}
		a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	}

	// A link to a tag that is gone doesn't fall back to the branch.
	run(t, repo, "git", "tag", "-d", "v1")
	if _, err := a.ImportLink(site + "/-/tree/v1/skills/pdf?ref_type=tags"); err == nil || !strings.Contains(err.Error(), "has no tag that this link names") {
		t.Errorf("a link to a deleted tag should be refused, got %v", err)
	}
}

func TestABranchNamedLikeAFullRefStillImports(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: Read PDFs.\n---\n"})
	run(t, repo, "git", "branch", "refs/release")
	site := fakeSite(t, repo, "https://github.com/hangar-test/")

	if name, err := a.ImportLink(site + "/tree/refs/release/skills/pdf"); err != nil || name != "pdf" {
		t.Errorf("a link to the branch refs/release imported %q, %v, want pdf", name, err)
	}
}

func TestACommitInALinkWinsOverABranchNamedLikeIt(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: From the commit.\n---\n"})
	commit := strings.TrimSpace(run(t, repo, "git", "rev-parse", "HEAD"))
	// A branch whose name starts with the commit id, holding another pdf/SKILL.md.
	run(t, repo, "git", "checkout", "--quiet", "-b", commit+"/skills")
	write(t, filepath.Join(repo, "pdf", "SKILL.md"), "---\nname: pdf\ndescription: From the branch.\n---\n")
	run(t, repo, "git", "add", "-A")
	run(t, repo, "git", "-c", "user.name=Source", "-c", "user.email=source@example.net", "commit", "--quiet", "-m", "Branch")
	run(t, repo, "git", "checkout", "--quiet", "main")
	site := fakeSite(t, repo, "https://gitlab.com/hangar-test/")

	// GitLab ignores a ref_type other than heads or tags.
	for _, query := range []string{"", "?ref_type=commit"} {
		if _, err := a.ImportLink(site + "/-/tree/" + commit + "/skills/pdf" + query); err != nil {
			t.Fatalf("importing with %q: %v", query, err)
		}
		got, err := os.ReadFile(filepath.Join(a.Folder(), "skills", "pdf", "SKILL.md"))
		if err != nil || !strings.Contains(string(got), "From the commit.") {
			t.Errorf("a link to a commit with %q copied %q, %v, want the commit's SKILL.md", query, got, err)
		}
		a.must(a.Discard([]string{ChangeID(a.MachineID(), "skills/pdf")}, nil))
	}
}
