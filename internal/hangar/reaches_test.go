package hangar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Only a machine's own instructions file becomes the default when it is accepted, so an
// edit that adds instructions/default.md reaches no other machine.
func TestAnEditThatAddsTheDefaultInstructionsReachesNoMachine(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/x": ""})
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, filepath.Join(a.Folder(), "instructions", "default.md"), "Be brief.\n")
	a.sync()
	id := ChangeID(a.MachineID(), "instructions/default.md")
	change, waiting := a.changes()[id]
	if !waiting || change.Origin != "edit" || len(change.Reaches) != 0 {
		t.Fatalf("the edit should reach no machine, got %+v", change)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	if _, err := os.Lstat(b.path(".claude/CLAUDE.md")); err == nil {
		t.Fatal("beta got the accepted file, so the dashboard should have named it")
	}
}

// A shared settings file reaches only the machines with the tool that reads it.
func TestSharedSettingsReachOnlyMachinesWithTheirTool(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	g := w.machine("gamma", map[string]string{".claude/x": ""})
	write(t, filepath.Join(a.Folder(), "settings", "claude.json"), "{\"model\": \"opus\"}\n")
	write(t, filepath.Join(a.Folder(), "settings", "codex.toml"), "model = \"o3\"\n")
	a.sync()
	changes := a.changes()
	if got := changes[ChangeID(a.MachineID(), "settings/claude.json")].Reaches; !slices.Equal(got, []string{g.MachineID()}) {
		t.Fatalf("claude.json should reach gamma only, not %s, got %v", b.MachineID(), got)
	}
	if got := changes[ChangeID(a.MachineID(), "settings/codex.toml")].Reaches; len(got) != 0 {
		t.Fatalf("no other machine has Codex, got %v", got)
	}
}

func TestReachSkipsCompetingCopiesButCountsOtherTools(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{
		".claude/CLAUDE.md": "Shared rules.\n", ".claude/skills/review/SKILL.md": skill, ".codex/x": "",
	})
	b := w.machine("beta", map[string]string{
		".claude/CLAUDE.md": "Local rules.\n", ".claude/skills/review/SKILL.md": skill + "Local.\n",
	})
	g := w.machine("gamma", map[string]string{
		".claude/CLAUDE.md": "Local rules.\n", ".claude/skills/review/SKILL.md": skill + "Local.\n", ".codex/x": "",
	})
	a.sync()
	rules := ChangeID(a.MachineID(), "instructions/default.md")
	review := ChangeID(a.MachineID(), "skills/review")
	changes := a.changes()
	for _, id := range []string{rules, review} {
		if got := changes[id].LocalTargets; !slices.Equal(got, []string{a.MachineID() + "/codex"}) {
			t.Errorf("%s should reach Codex on the original machine, got %v", id, got)
		}
		if got := changes[id].Reaches; !slices.Equal(got, []string{g.MachineID()}) {
			t.Errorf("%s should reach gamma's Codex but neither machine's Claude, got %v", id, got)
		}
	}
	a.must(a.Accept([]string{rules, review}, nil))
	b.sync()
	g.sync()
	for file, want := range map[string]string{
		a.path(".codex/AGENTS.md"):               "Shared rules.\n",
		b.path(".claude/CLAUDE.md"):              "Local rules.\n",
		g.path(".claude/skills/review/SKILL.md"): skill + "Local.\n",
		g.path(".codex/AGENTS.md"):               "Shared rules.\n",
		g.path(".codex/skills/review/SKILL.md"):  skill,
	} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v, want %q", file, got, err, want)
		}
	}
	a.must(os.RemoveAll(filepath.Join(a.Folder(), "skills", "review")))
	a.sync()
	if deletion := a.changes()[review]; len(deletion.LocalTargets) > 0 || !slices.Equal(deletion.Reaches, []string{g.MachineID()}) {
		t.Errorf("deletion already happened on the source machine, got %+v", deletion)
	}
}

func TestReachHonoursAnAssignmentWhenAFileReturns(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/x": ""})
	b := w.machine("beta", map[string]string{".claude/x": ""})
	path := filepath.Join(a.Folder(), "instructions", "work.md")
	id := ChangeID(a.MachineID(), "instructions/work.md")
	write(t, path, "First version.\n")
	a.sync()
	a.must(a.Accept([]string{id}, nil))
	a.must(a.AssignInstructions("machine", b.MachineID(), "work.md"))
	b.sync()
	a.must(os.Remove(path))
	a.sync()
	if deletion := a.changes()[id]; len(deletion.LocalTargets) > 0 || !slices.Equal(deletion.Reaches, []string{b.MachineID()}) {
		t.Errorf("only beta should lose its copy, got %+v", deletion)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	write(t, path, "Second version.\n")
	a.sync()
	if got := a.changes()[id].Reaches; !slices.Equal(got, []string{b.MachineID()}) {
		t.Errorf("the machine rule should still point to work.md, got %v", got)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	if data, err := os.ReadFile(b.path(".claude/CLAUDE.md")); err != nil || string(data) != "Second version.\n" {
		t.Errorf("beta should read the file again, got %q, %v", data, err)
	}
}

func TestLegacyMachineKeepBlocksDelivery(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/review/SKILL.md": skill})
	b := w.machine("beta", map[string]string{".codex/skills/review/SKILL.md": skill + "Local.\n"})
	b.must(b.KeepLocal([]string{ChangeID(b.MachineID(), "skills/review")}, nil))
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Targets[0].Own, old.Targets[0].Kept = nil, nil
	b.must(writeJSON(b.statePath(), old))
	change := b.changes()[ChangeID(a.MachineID(), "skills/review")]
	if change.Item == "" || len(change.Reaches) != 0 {
		t.Fatalf("beta's only tool keeps its own copy: %+v", change)
	}
}

func TestBlankInstructionsBlockTheFirstDefaultWithoutAnOffer(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/CLAUDE.md": "Be brief.\n"})
	b := w.machine("beta", map[string]string{".codex/AGENTS.md": ""})
	a.sync()
	id := ChangeID(a.MachineID(), "instructions/default.md")
	changes := a.changes()
	if len(changes) != 1 || changes[id].Item == "" || len(changes[id].Reaches) != 0 {
		t.Fatalf("beta should neither offer nor receive instructions: %+v", changes)
	}
	a.must(a.Accept([]string{id}, nil))
	b.sync()
	if b.isLink(".codex/AGENTS.md") || b.read(".codex/AGENTS.md") != "" {
		t.Fatal("the blank instructions should stay on beta")
	}
}

func TestSkillNameEndingInMarkdownExtensionKeepsItsLimit(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/review.md/SKILL.md": skill})
	b := w.machine("beta", map[string]string{".codex/x": ""})
	id := ChangeID(a.MachineID(), "skills/review.md")
	a.must(a.Accept([]string{id}, nil))
	a.must(a.AssignOnly("skill", "review.md", []string{"tool:claude"}))
	b.sync()
	write(t, a.path(".claude/skills/review.md/SKILL.md"), skill+"Edit.\n")
	a.sync()
	change := a.changes()[id]
	if !slices.Equal(change.LiveOn, []string{a.MachineID() + "/claude"}) || len(change.Reaches) != 0 || b.isLink(".codex/skills/review.md") {
		t.Fatalf("only Claude should read review.md: %+v", change)
	}
}

func TestDeletionReachesAToolReadingADraftInItsClone(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	b := w.machine("beta", map[string]string{".claude/x": ""})
	write(t, b.path(".claude/skills/review/SKILL.md"), skill+"Beta's draft.\n")
	b.sync()
	a.must(os.RemoveAll(a.libraryPath("skills/review")))
	a.sync()

	changes := a.changes()
	draft := changes[ChangeID(b.MachineID(), "skills/review")]
	if !slices.Equal(draft.LiveOn, []string{b.MachineID() + "/claude"}) {
		t.Fatalf("Claude should read beta's draft, got %+v", draft)
	}
	deletion := changes[ChangeID(a.MachineID(), "skills/review")]
	if !slices.Equal(deletion.Reaches, []string{b.MachineID()}) {
		t.Fatalf("beta will lose its link despite the draft, got %+v", deletion)
	}
}

func TestForeignSkillsFolderAllowsUpdatesThroughExistingLinksOnly(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.must(os.Mkdir(b.path("shared"), 0o755))
	b.must(os.Symlink(b.libraryPath("skills/review"), b.path("shared/alias")))
	b.must(os.Symlink(b.path("shared"), b.path(".codex/skills")))
	b.sync()

	write(t, a.libraryPath("skills/review/SKILL.md"), skill+"Edit.\n")
	write(t, a.libraryPath("skills/lint/SKILL.md"), "---\nname: lint\ndescription: Lint.\n---\n")
	a.sync()
	changes := a.changes()
	update := changes[ChangeID(a.MachineID(), "skills/review")]
	if !slices.Equal(update.Reaches, []string{b.MachineID()}) {
		t.Errorf("Codex reads review through its alias, got %+v", update)
	}
	addition := changes[ChangeID(a.MachineID(), "skills/lint")]
	if addition.Item == "" || len(addition.Reaches) != 0 {
		t.Errorf("Hangar can't link lint in the shared folder, got %+v", addition)
	}
}
