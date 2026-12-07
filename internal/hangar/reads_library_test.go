package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// A tool can reach a library file through a link of the owner's. It reads that library item,
// named by where the link leads, and it isn't a file of the tool's own.
func TestAToolReadingTheLibraryThroughAnotherLinkCountsTheItemItReaches(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "lint", map[string][]byte{"lint/SKILL.md": []byte("---\nname: lint\ndescription: Lint.\n---\n")}))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/lint")}, nil))
	library, err := os.Readlink(a.path(".claude/CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	library = filepath.Dir(filepath.Dir(library))
	relink := func(rel, alias, to string) {
		t.Helper()
		os.RemoveAll(a.path(rel))
		a.must(os.MkdirAll(filepath.Dir(a.path(rel)), 0o755))
		a.must(os.MkdirAll(filepath.Dir(a.path(alias)), 0o755))
		a.must(os.Symlink(filepath.Join(library, to), a.path(alias)))
		a.must(os.Symlink(a.path(alias), a.path(rel)))
	}
	relink(".claude/CLAUDE.md", "aliases/CLAUDE.md", "instructions/default.md")
	relink(".claude/skills/review", "aliases/review", "skills/review")
	// Subagents that lead to a skill's file, or to a file in a folder under agents/, aren't
	// library subagents, so they are Claude Code's own.
	relink(".claude/agents/reader.md", "aliases/reader.md", "skills/review/SKILL.md")
	write(t, filepath.Join(library, "agents", "templates", "writer.md"), "---\nname: writer\ndescription: Write.\n---\n")
	relink(".claude/agents/writer.md", "aliases/writer.md", "agents/templates/writer.md")
	// Codex's skills folder is the owner's, and its review entry leads to the library's lint.
	os.RemoveAll(a.path(".codex/skills"))
	a.must(os.MkdirAll(a.path("codex-skills"), 0o755))
	a.must(os.Symlink(filepath.Join(library, "skills", "lint"), a.path("codex-skills/review")))
	a.must(os.Symlink(a.path("codex-skills"), a.path(".codex/skills")))
	a.sync()

	targets := map[string]api.Target{}
	for _, machine := range a.Overview().Machines {
		for _, target := range machine.Targets {
			targets[target.Name] = target
		}
	}
	claude, codex := targets["Claude Code"], targets["Codex"]
	if claude.Instructions == nil || *claude.Instructions != "default.md" || !slices.Equal(claude.Skills, []string{"lint", "review"}) ||
		len(claude.Agents) > 0 || !slices.Equal(claude.Own, []string{"agents/reader.md", "agents/writer.md"}) {
		t.Errorf("Claude Code reads default.md, lint and review from the library and two subagents of its own, got %v %v %v own %v",
			claude.Instructions, claude.Skills, claude.Agents, claude.Own)
	}
	if !slices.Equal(codex.Skills, []string{"lint"}) || len(codex.Own) > 0 {
		t.Errorf("Codex reads the library's lint through its review entry, got %v own %v", codex.Skills, codex.Own)
	}
}

// Only an accepted library item counts as one, and each counts once however many links lead to it.
func TestALinkIntoTheLibraryCountsOnlyAnAcceptedItemAndOnlyOnce(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.ImportFiles("skill", "lint", map[string][]byte{"lint/SKILL.md": []byte("---\nname: lint\ndescription: Lint.\n---\n")}))
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/lint")}, nil))
	library, err := os.Readlink(a.path(".claude/CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	library = filepath.Dir(filepath.Dir(library))
	write(t, filepath.Join(library, "agents", "templates.txt"), "---\nname: writer\ndescription: Write.\n---\n")
	write(t, filepath.Join(library, "skills", "example.txt"), "---\nname: example\ndescription: An example.\n---\n")
	link := func(rel, to string) {
		t.Helper()
		os.RemoveAll(a.path(rel))
		a.must(os.MkdirAll(filepath.Dir(a.path(rel)), 0o755))
		a.must(os.Symlink(to, a.path(rel)))
	}
	link("aliases/review", filepath.Join(library, "skills", "review"))
	link(".claude/skills/lint", a.path("aliases/review"))
	link("aliases/writer.md", filepath.Join(library, "agents", "templates.txt"))
	link(".claude/agents/writer.md", a.path("aliases/writer.md"))
	link(".codex/skills/example/SKILL.md", filepath.Join(library, "skills", "example.txt"))
	a.sync()

	targets := map[string]api.Target{}
	for _, machine := range a.Overview().Machines {
		for _, target := range machine.Targets {
			targets[target.Name] = target
		}
	}
	claude, codex := targets["Claude Code"], targets["Codex"]
	if !slices.Equal(claude.Skills, []string{"review"}) || len(claude.Agents) > 0 || !slices.Equal(claude.Own, []string{"agents/writer.md"}) {
		t.Errorf("Claude Code reads review once and a subagent of its own, got %v %v own %v", claude.Skills, claude.Agents, claude.Own)
	}
	if !slices.Equal(codex.Skills, []string{"lint", "review"}) || !slices.Equal(codex.Own, []string{"skills/example"}) {
		t.Errorf("Codex reads lint, review and a skill of its own, got %v own %v", codex.Skills, codex.Own)
	}
}
