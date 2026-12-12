package hangar

import (
	"strings"
	"testing"
)

func TestOverviewReadsTheAcceptedSkillsAndEachMachinesPendingVersions(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	repo := w.sourceRepo(map[string]string{
		"skills/write/SKILL.md": "---\nname: write\ndescription: Write a guide.\n---\n",
	})
	if _, err := a.ImportLink(repo + "#skills/write"); err != nil {
		t.Fatal(err)
	}
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/write")}, nil))
	b := w.machine("beta", map[string]string{
		".claude/CLAUDE.md":              "Beta's rules.\n",
		".claude/skills/review/SKILL.md": skill + "Check tests.\n",
		".claude/skills/new/SKILL.md":    skill,
	})
	write(t, a.path(".claude/skills/write/SKILL.md"), skill)
	a.sync()

	page := a.Overview()
	items := page.Library.Skills
	if len(items) != 2 || items[0].Description != "Review a change." || items[0].Source != nil ||
		items[1].Description != "Write a guide." || items[1].Source == nil || items[1].Source.Path != "skills/write" {
		t.Fatalf("accepted skills mixed up with edits or missing sources: %+v", items)
	}
	if len(page.Changes) != 4 {
		t.Fatalf("expected alpha's edit and beta's three files, got %+v", page.Changes)
	}
	for _, change := range page.Changes {
		offered, accepted, ok := strings.Cut(change.Version, ":")
		want := a.rev("origin/main:" + change.Item)
		if !ok || accepted != want || change.InLibrary != (want != "") || offered != a.rev(pendingRef(change.Machine)+":"+change.Item) {
			t.Errorf("wrong versions for %s: %s", change.ID, change.Version)
		}
		if change.Item != "skills/write" && change.Machine != b.MachineID() {
			t.Errorf("expected beta's copy of %s", change.Item)
		}
	}
}
