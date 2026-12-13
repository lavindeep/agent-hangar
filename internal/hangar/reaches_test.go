package hangar

import (
	"os"
	"slices"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// Only a machine's own instructions file becomes the default when it is accepted, so an
// edit that adds instructions/default.md reaches no other machine.
func TestAnEditThatAddsTheDefaultInstructionsReachesNoMachine(t *testing.T) {
	w := newWorld(t)
	a := w.claude("alpha")
	b := w.claude("beta")
	a.edit(defaultRules, "Be brief.\n")
	a.sync()
	id := a.changeID(defaultRules)
	change, waiting := a.changes()[id]
	testutil.Require(t, waiting && change.Origin == "edit" && len(change.Reaches) == 0, "the edit should reach no machine, got %+v", change)
	a.accept(id)
	b.sync()
	testutil.Missing(t, b.path(claudeRules))
}

// A shared settings file reaches only the machines with the tool that reads it.
func TestSharedSettingsReachOnlyMachinesWithTheirTool(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".gemini/config/x": ""})
	g := w.claude("gamma")
	a.edit("settings/claude.json", "{\"model\": \"opus\"}\n")
	a.edit("settings/codex.toml", "model = \"o3\"\n")
	a.sync()
	changes := a.changes()
	if got := changes[a.changeID("settings/claude.json")].Reaches; !slices.Equal(got, []string{g.MachineID()}) {
		t.Fatalf("claude.json should reach gamma only, not %s, got %v", b.MachineID(), got)
	}
	if got := changes[a.changeID("settings/codex.toml")].Reaches; len(got) != 0 {
		t.Fatalf("no other machine has Codex, got %v", got)
	}
}

func TestReachSkipsCompetingCopiesButCountsOtherTools(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{
		claudeRules: "Shared rules.\n", claudeEntry: skill, ".codex/x": "",
	})
	b := w.machine("beta", map[string]string{
		claudeRules: "Local rules.\n", claudeEntry: skill + "Local.\n",
	})
	g := w.machine("gamma", map[string]string{
		claudeRules: "Local rules.\n", claudeEntry: skill + "Local.\n", ".codex/x": "",
	})
	a.sync()
	rules := a.changeID(defaultRules)
	review := a.changeID(reviewDir)
	changes := a.changes()
	for _, id := range []string{rules, review} {
		if got := changes[id].LocalTargets; !slices.Equal(got, []string{a.MachineID() + "/codex"}) {
			t.Errorf("%s should reach Codex on the original machine, got %v", id, got)
		}
		if got := changes[id].Reaches; !slices.Equal(got, []string{g.MachineID()}) {
			t.Errorf("%s should reach gamma's Codex but neither machine's Claude, got %v", id, got)
		}
	}
	a.accept(rules, review)
	b.sync()
	g.sync()
	for file, want := range map[string]string{
		a.path(codexRules):                      "Shared rules.\n",
		b.path(claudeRules):                     "Local rules.\n",
		g.path(claudeEntry):                     skill + "Local.\n",
		g.path(codexRules):                      "Shared rules.\n",
		g.path(".codex/skills/review/SKILL.md"): skill,
	} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v, want %q", file, got, err, want)
		}
	}
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.sync()
	if deletion := a.changes()[review]; len(deletion.LocalTargets) > 0 || !slices.Equal(deletion.Reaches, []string{g.MachineID()}) {
		t.Errorf("deletion already happened on the source machine, got %+v", deletion)
	}
}

func TestReachHonoursAnAssignmentWhenAFileReturns(t *testing.T) {
	w := newWorld(t)
	a := w.claude("alpha")
	b := w.claude("beta")
	path := a.libraryPath("instructions/work.md")
	id := a.changeID("instructions/work.md")
	write(t, path, "First version.\n")
	a.sync()
	a.accept(id)
	a.must(a.AssignInstructions("machine", b.MachineID(), "work.md"))
	b.sync()
	a.must(os.Remove(path))
	a.sync()
	if deletion := a.changes()[id]; len(deletion.LocalTargets) > 0 || !slices.Equal(deletion.Reaches, []string{b.MachineID()}) {
		t.Errorf("only beta should lose its copy, got %+v", deletion)
	}
	a.accept(id)
	b.sync()
	write(t, path, "Second version.\n")
	a.sync()
	if got := a.changes()[id].Reaches; !slices.Equal(got, []string{b.MachineID()}) {
		t.Errorf("the machine rule should still point to work.md, got %v", got)
	}
	a.accept(id)
	b.sync()
	if data, err := os.ReadFile(b.path(claudeRules)); err != nil || string(data) != "Second version.\n" {
		t.Errorf("beta should read the file again, got %q, %v", data, err)
	}
}

func TestSharedSettingsReachToolsWithDrafts(t *testing.T) {
	a, b := newWorld(t).pair()
	const item = "settings/claude.json"
	id := a.changeID(item)
	a.edit(item, "{\"model\":\"first\"}\n")
	a.sync()
	a.accept(id)
	b.sync()
	b.edit(item, "{\"model\":\"draft\"}\n")
	b.sync()
	a.edit(item, "{\"model\":\"second\"}\n")
	a.sync()
	if !slices.Contains(a.changes()[id].ReceivingTargets, b.MachineID()+"/claude") {
		t.Fatal("the tool applies accepted settings even with a draft in its library clone")
	}
}

func TestLinkedSettingsFilesBlockOnlyTheirOwnTools(t *testing.T) {
	w, a := testLibrary(t)
	b := w.claudeAndCodex("beta")
	b.must(os.Symlink(b.path("local.json"), b.path(".claude/settings.json")))
	b.must(os.Symlink(b.path("local.toml"), b.path(".codex/config.toml")))
	b.sync()
	a.edit("settings/claude.json", "{\"model\":\"shared\"}\n")
	a.edit("settings/codex.toml", "model = \"shared\"\n")
	a.sync()
	changes := a.changes()
	for _, item := range []string{"settings/claude.json", "settings/codex.toml"} {
		if c := changes[a.changeID(item)]; c.ID == "" || len(c.Reaches) != 0 {
			t.Errorf("beta's settings link should block %s: %+v", item, c)
		}
	}
}

func TestSkillEditReachesToolsWithDraftsInOtherFiles(t *testing.T) {
	w := newWorld(t)
	a := w.skillWithNotes()
	b := w.machine("beta", map[string]string{".codex/x": ""})
	g := w.machine("gamma", map[string]string{".codex/x": ""})
	b.edit(reviewDir+"/notes.md", "Beta's draft.\n")
	write(t, g.libraryPath(reviewEntry), skill+"Gamma's draft.\n")
	b.sync()
	g.sync()
	a.edit(reviewEntry, skill+"Accepted.\n")
	a.sync()
	id := a.changeID(reviewDir)
	c := a.changes()[id]
	testutil.Require(t, slices.Equal(c.ReceivingTargets, []string{b.MachineID() + "/codex"}), "only beta can take the new SKILL.md: %+v", c)
	a.must(a.AcceptAt(a.head(), []string{id}, map[string]string{id: c.Version}, false))
	b.sync()
	g.sync()
	if b.read(".codex/skills/review/SKILL.md") != skill+"Accepted.\n" ||
		b.read(".codex/skills/review/notes.md") != "Beta's draft.\n" ||
		g.read(".codex/skills/review/SKILL.md") != skill+"Gamma's draft.\n" {
		t.Fatal("delivery differed from the preview")
	}
}

func TestDeliveryIgnoresAManagedLinkOutsideTheNewRule(t *testing.T) {
	a, b := newWorld(t).pair()
	b.must(os.Symlink(b.path(".claude/skills/review"), b.path(".claude/skills/alias")))
	b.sync()
	a.must(a.AssignOnly("skill", "review", []string{"machine:" + a.MachineID()}))
	a.edit(reviewEntry, skill+"Revised.\n")
	a.sync()
	c := a.changes()[a.changeID(reviewDir)]
	testutil.Require(t, c.ID != "" && !slices.Contains(c.Reaches, b.MachineID()), "beta's old link will be removed at sync: %+v", c)
	b.sync()
	if _, err := os.Stat(b.path(".claude/skills/alias/SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("the alias should stop working with its managed link: %v", err)
	}
}

func TestLegacyMachineKeepBlocksDelivery(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{claudeEntry: skill})
	b := w.machine("beta", map[string]string{".codex/skills/review/SKILL.md": skill + "Local.\n"})
	b.keep(b.changeID(reviewDir))
	var old machineState
	b.must(readJSON(b.statePath(), &old))
	old.Targets[0].Own, old.Targets[0].Kept = nil, nil
	b.must(writeJSON(b.statePath(), old))
	change := b.changes()[a.changeID(reviewDir)]
	testutil.Require(t, change.Item != "" && len(change.Reaches) == 0, "beta's only tool keeps its own copy: %+v", change)
}

func TestBlankInstructionsBlockTheFirstDefaultWithoutAnOffer(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{claudeRules: "Be brief.\n"})
	b := w.machine("beta", map[string]string{codexRules: ""})
	a.sync()
	id := a.changeID(defaultRules)
	changes := a.changes()
	if len(changes) != 1 || changes[id].Item == "" || len(changes[id].Reaches) != 0 {
		t.Fatalf("beta should neither offer nor receive instructions: %+v", changes)
	}
	a.accept(id)
	b.sync()
	testutil.Require(t, !b.isLink(codexRules) && b.read(codexRules) == "", "the blank instructions should stay on beta")
}

func TestSkillNameEndingInMarkdownExtensionKeepsItsLimit(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{".claude/skills/review.md/SKILL.md": skill})
	b := w.machine("beta", map[string]string{".codex/x": ""})
	id := a.changeID("skills/review.md")
	a.accept(id)
	a.must(a.AssignOnly("skill", "review.md", []string{"tool:claude"}))
	b.sync()
	a.write(".claude/skills/review.md/SKILL.md", skill+"Edit.\n")
	a.sync()
	change := a.changes()[id]
	if !slices.Equal(change.LiveOn, []string{a.MachineID() + "/claude"}) || len(change.Reaches) != 0 || b.isLink(".codex/skills/review.md") {
		t.Fatalf("only Claude should read review.md: %+v", change)
	}
}

func TestDeletionReachesAToolReadingADraftInItsClone(t *testing.T) {
	a, b := newWorld(t).pair()
	b.write(claudeEntry, skill+"Beta's draft.\n")
	b.sync()
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.sync()

	changes := a.changes()
	draft := changes[b.changeID(reviewDir)]
	testutil.Require(t, slices.Equal(draft.LiveOn, []string{b.MachineID() + "/claude"}), "Claude should read beta's draft, got %+v", draft)
	deletion := changes[a.changeID(reviewDir)]
	testutil.Require(t, slices.Equal(deletion.Reaches, []string{b.MachineID()}), "beta will lose its link despite the draft, got %+v", deletion)
}

func TestReviewIncludesEachToolOnAReceivingMachine(t *testing.T) {
	a, b := newWorld(t).pair()
	id := a.changeID(reviewDir)
	a.edit(reviewEntry, skill+"Edit.\n")
	a.sync()
	before := a.changes()[id]
	b.write(".codex/x", "")
	b.sync()
	if err := a.AcceptAt(a.head(), []string{id}, map[string]string{id: before.Version}, false); err == nil {
		t.Fatal("accepted without reviewing beta's new Codex target")
	}
	after := a.changes()[id]
	if before.Version == after.Version || !slices.Equal(before.Reaches, []string{b.MachineID()}) || !slices.Equal(after.Reaches, before.Reaches) {
		t.Fatalf("both reviews should name beta once and cover different tools: %+v, %+v", before, after)
	}
}

func TestFilesInPlaceOfToolFoldersBlockDelivery(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{
		".claude/skills": "file", ".claude/agents": "file", ".codex/skills": "file", ".gemini/config": "file",
	})
	a.edit(reviewEntry, skill+"Edit.\n")
	a.edit("agents/reviewer.md", "Review the diff.\n")
	a.sync()
	changes := a.changes()
	for _, item := range []string{reviewDir, "agents/reviewer.md"} {
		if c := changes[a.changeID(item)]; c.Item == "" || slices.Contains(c.Reaches, b.MachineID()) {
			t.Errorf("beta has no folder for %s: %+v", item, c)
		}
	}
}

func TestDanglingLinksBlockOnlyTheirDestinations(t *testing.T) {
	w := newWorld(t)
	a := w.machine("alpha", map[string]string{claudeRules: "Shared rules.\n"})
	b := w.machine("beta", map[string]string{".claude/skills/x": "", ".claude/agents/x": ""})
	for _, path := range []string{".claude/skills/review", ".claude/agents/reader.md", claudeRules} {
		b.must(os.Symlink(b.path("missing"), b.path(path)))
	}
	b.sync()
	a.edit(reviewEntry, skill)
	a.edit("skills/lint/SKILL.md", "---\nname: lint\ndescription: Lint.\n---\n")
	a.edit("agents/reader.md", "Read the diff.\n")
	a.sync()
	changes := a.changes()
	for _, item := range []string{reviewDir, "agents/reader.md", defaultRules} {
		if c := changes[a.changeID(item)]; c.Item == "" || len(c.Reaches) != 0 {
			t.Errorf("beta's link blocks %s: %+v", item, c)
		}
	}
	if c := changes[a.changeID("skills/lint")]; !slices.Equal(c.Reaches, []string{b.MachineID()}) {
		t.Errorf("beta can still receive lint: %+v", c)
	}
}

func TestIndirectSkillLinkKeepsReadingADraftAfterDeletion(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.must(os.Symlink(b.libraryPath(reviewDir), b.path("bridge")))
	b.must(os.Symlink(b.path("bridge"), b.path(".codex/skills/alias")))
	b.sync()
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.sync()
	state, _ := a.readState(b.MachineID())
	if len(state.Targets) != 1 || !slices.Equal(state.Targets[0].BlockedItems, []string{"skills/alias", reviewDir}) {
		t.Fatalf("the alias reserves its name and keeps review linked: %+v", state.Targets)
	}
	id := a.changeID(reviewDir)
	if c := a.changes()[id]; !slices.Equal(c.Reaches, []string{b.MachineID()}) {
		t.Fatalf("without a draft, beta loses the skill: %+v", c)
	}
	b.edit(reviewEntry, skill+"Local draft.\n")
	b.sync()
	a.sync()
	if c := a.changes()[id]; c.Item == "" || len(c.Reaches) != 0 {
		t.Fatalf("beta will keep reading its draft: %+v", c)
	}
}

func TestForeignSkillsFolderAllowsUpdatesThroughExistingLinksOnly(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.AssignOnly("skill", "review", []string{"tool:claude"}))
	b := w.machine("beta", map[string]string{".codex/x": ""})
	b.must(os.Mkdir(b.path("shared"), 0o755))
	b.must(os.Symlink(b.libraryPath(reviewDir), b.path("shared/alias")))
	b.must(os.Symlink(b.path("shared"), b.path(".codex/skills")))
	b.sync()

	a.edit(reviewEntry, skill+"Edit.\n")
	a.edit("skills/lint/SKILL.md", "---\nname: lint\ndescription: Lint.\n---\n")
	a.sync()
	changes := a.changes()
	update := changes[a.changeID(reviewDir)]
	testutil.Check(t, slices.Equal(update.Reaches, []string{b.MachineID()}), "Codex reads review through its alias, got %+v", update)
	addition := changes[a.changeID("skills/lint")]
	testutil.Check(t, addition.Item != "" && len(addition.Reaches) == 0, "Hangar can't link lint in the shared folder, got %+v", addition)

	b.edit(reviewEntry, skill+"Beta's draft.\n")
	b.sync()
	a.must(os.RemoveAll(a.libraryPath(reviewDir)))
	a.sync()
	deletion := a.changes()[update.ID]
	testutil.Require(t, deletion.Item != "" && len(deletion.Reaches) == 0, "Codex will keep reading its draft through the alias: %+v", deletion)
}

func TestReviewAgainLeavesAKeptForeignLinkAlone(t *testing.T) {
	w, a := testLibrary(t)
	const item, dir = reviewDir, ".claude/skills/review"
	b := w.machine("beta", map[string]string{dir + "/SKILL.md": skill + "Local.\n"})
	b.keep(b.changeID(item))
	a.must(a.OfferAgain(b.MachineID(), item))
	relink(t, b, b.path("dotfiles"), dir)
	testutil.Require(t, b.OfferAgain(b.MachineID(), item) != nil, "offered a link that replaced the kept folder since the last sync")
	b.sync()
	state, _ := b.readState(b.MachineID())
	if !slices.Contains(state.Kept, item) || canOffer(state, item) || !b.isLink(dir) || b.read(dir+"/SKILL.md") != skill+"Local.\n" {
		t.Fatalf("the queued request should leave the link kept and unavailable for review: %+v", state)
	}
	testutil.Require(t, a.OfferAgain(b.MachineID(), item) != nil, "sent a request after beta reported the foreign link")
}
