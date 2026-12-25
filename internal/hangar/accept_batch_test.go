package hangar

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// The first machine has different instructions in Claude Code and Codex. Accepting every
// change at once adds all of them, and each tool keeps reading its own text.
func TestAddAllOnAFirstMachineWithTwoToolsAddsEveryFile(t *testing.T) {
	w := newWorld(t)
	claude, codex := "# My rules\nPrefer small diffs.\n", "# Codex rules\nKeep changes small.\n"
	a := w.machine("linuxbox", map[string]string{
		claudeRules: claude,
		claudeEntry: skill,
		codexRules:  codex,
	})
	b := w.machine("beta", map[string]string{".claude/placeholder": ""})
	a.sync()
	var ids []string
	for id, change := range a.changes() {
		ids = append(ids, id)
		toBeta := slices.Contains(change.Reaches, b.MachineID())
		testutil.Require(t, change.Item != "instructions/linuxbox-codex.md" || !toBeta, "the Codex file stays with Codex, so it doesn't reach beta")
		testutil.Require(t, change.Item != defaultRules || toBeta, "default.md becomes the default, so it reaches beta")
	}
	testutil.Require(t, len(ids) == 3, "want three changes, got %v", ids)
	a.must(a.Accept(ids, nil))
	a.sync()

	a.noChanges()
	testutil.Equal(t, a.read(claudeRules), claude)
	testutil.Equal(t, a.read(codexRules), codex)
	if !a.isLink(".claude/skills/review") || !a.isLink(codexRules) {
		t.Fatal("the skill and the Codex file should come from the library now")
	}
}

// Two machines edited the same skill. Accepting both at once would put one over the other
// unseen, so nothing is accepted.
func TestABatchWithTwoChangesToOneItemAcceptsNothing(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", nil)
	c := w.machine("gamma", nil)
	b.write(claudeEntry, skill+"From beta.\n")
	c.write(claudeEntry, skill+"From gamma.\n")
	b.sync()
	c.sync()
	a.sync()
	before := w.git("rev-parse", "main")

	err := a.Accept([]string{b.changeID(reviewDir), c.changeID(reviewDir)}, nil)
	testutil.ErrorContains(t, err, reviewDir)
	testutil.Equal(t, w.git("rev-parse", "main"), before)
}

func TestSharingRulesNeedTheirOwnReview(t *testing.T) {
	a := newWorld(t).library()
	a.edit(reviewEntry, skill+"Draft.\n")
	m, err := a.readManifest(a.head())
	a.must(err)
	a.must(m.SetOnly("skill", "review", []string{"tool:claude"}))
	a.edit(manifest.File, string(m.Encode()))
	a.sync()
	head := a.head()
	var ids []string
	versions := map[string]string{}
	for id, change := range a.changes() {
		ids = append(ids, id)
		versions[id] = change.Version
	}
	if err := a.AcceptAt(head, ids, versions, false); err == nil || !strings.Contains(err.Error(), manifest.File) || a.head() != head {
		t.Fatalf("the rule can change the skill's recipients, expected the whole batch to be refused, got %v", err)
	}
}

// A manifest edit and a new instructions file can both assign a tool, so a selection with
// both is refused whole, in either order.
func TestAManifestEditAndANewInstructionsFileAreRefusedTogether(t *testing.T) {
	for _, manifestFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("manifest first ", manifestFirst), func(t *testing.T) { refusedTogether(t, manifestFirst) })
	}
}

func refusedTogether(t *testing.T, manifestFirst bool) {
	w := newWorld(t)
	a := w.machine("linuxbox", map[string]string{claudeRules: "# My rules\n"})
	path := filepath.Join(a.Folder(), manifest.File)
	current, err := os.ReadFile(path)
	testutil.NoError(t, err)
	write(t, path, string(current)+"\n[skills.review]\nonly = [\"tool:claude\"]\n")
	a.sync()
	before := w.git("rev-parse", "main")
	edit, found := ChangeID(a.MachineID(), manifest.File), ChangeID(a.MachineID(), defaultRules)
	ids := []string{found, edit}
	if manifestFirst {
		ids = []string{edit, found}
	}
	testutil.ErrorContains(t, a.Accept(ids, nil), "Nothing in this selection was accepted")
	testutil.Equal(t, w.git("rev-parse", "main"), before)
}

// Two machines' own versions of one instructions file each become a separate file.
func TestTwoMachinesOwnInstructionsCanBothBeAddedAsSeparateFiles(t *testing.T) {
	w, a := testLibrary(t)
	b := w.machine("beta", map[string]string{claudeRules: "Beta's rules.\n"})
	c := w.machine("gamma", map[string]string{claudeRules: "Gamma's rules.\n"})
	a.sync()
	fromBeta, fromGamma := b.changeID(defaultRules), c.changeID(defaultRules)
	a.must(a.AcceptSeparate([]string{fromBeta, fromGamma, fromBeta}, nil))
	files := w.git("ls-tree", "--name-only", "main", "instructions/")
	if files != "instructions/beta-claude.md\ninstructions/default.md\ninstructions/gamma-claude.md" {
		t.Fatalf("both machines' files should be in the library:\n%s", files)
	}
}

// Each push needs a fetch and a checkout of its own, so auto mode publishes the edits that
// are due in one push. Each keeps its own commit, so the owner can roll one back alone.
func TestAutoModePublishesDueEditsInOnePush(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	a.edit(defaultRules, "Draft.\n")
	a.edit(reviewEntry, skill+"Draft.\n")
	before := a.head()
	w.git("config", "core.logAllRefUpdates", "true")
	a.cleanSync()
	testutil.Equal(t, w.git("rev-list", "--walk-reflogs", "--count", "main"), "1")
	testutil.Equal(t, w.git("log", "--reverse", "--format=%an: %s", before+"..main"),
		"Agent Hangar (auto): Accept instructions/default.md from alpha\nAgent Hangar (auto): Accept skills/review from alpha")
	a.noChanges()
}
