package manifest

import (
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

func TestInstructionsForPicksTheMostSpecificChoice(t *testing.T) {
	m := New()
	m.Instructions.Default = "default.md"
	m.Instructions.Tool = map[string]string{"antigravity": "google.md"}
	m.Instructions.Machine = map[string]string{"m_work": "work.md"}
	m.Instructions.Target = map[string]string{"m_home/claude.open": "open.md"}

	cases := []struct {
		target Target
		want   string
	}{
		{Target{ID: "m_home/claude", Machine: "m_home", Tool: tools.Claude}, "default.md"},
		{Target{ID: "m_home/antigravity", Machine: "m_home", Tool: tools.Antigravity}, "google.md"},
		{Target{ID: "m_work/claude", Machine: "m_work", Tool: tools.Claude}, "work.md"},
		{Target{ID: "m_home/claude.open", Machine: "m_home", Tool: tools.Claude}, "open.md"},
	}
	for _, c := range cases {
		if got, err := m.InstructionsFor(c.target); err != nil || got != c.want {
			t.Errorf("%s reads %q (%v), want %q", c.target.ID, got, err, c.want)
		}
	}

	// A tool's choice and a machine's choice rank the same, so the owner picks.
	clash := Target{ID: "m_work/antigravity", Machine: "m_work", Tool: tools.Antigravity}
	if _, err := m.InstructionsFor(clash); err == nil {
		t.Error("a tool choice and a machine choice that differ should need the owner")
	}
	m.Instructions.Target[clash.ID] = "work.md"
	if got, err := m.InstructionsFor(clash); err != nil || got != "work.md" {
		t.Errorf("a choice for the target itself should settle it, got %q (%v)", got, err)
	}
}

func TestLimitsSurviveEncodingAndMatchAnySelector(t *testing.T) {
	m := New()
	testutil.NoError(t, m.SetOnly("skill", "deploy", []string{"tool:codex", "target:m_home/claude.open"}))
	if err := m.SetOnly("skill", "deploy", []string{"tool:cursor"}); err == nil {
		t.Fatal("a selector for a tool Agent Hangar doesn't know should be refused")
	}
	parsed, err := Parse(m.Encode())
	testutil.NoError(t, err)
	only := parsed.Skills["deploy"].Only
	for id, want := range map[string]bool{"m_home/codex": true, "m_home/claude.open": true, "m_home/claude": false} {
		tool, _, _ := strings.Cut(strings.SplitN(id, "/", 2)[1], ".")
		if got := Matches(only, Target{ID: id, Machine: "m_home", Tool: tools.Tool(tool)}); got != want {
			t.Errorf("%s gets the skill: %v, want %v", id, got, want)
		}
	}
	testutil.Check(t, Matches(nil, Target{ID: "m_x/claude", Machine: "m_x", Tool: tools.Claude}), "a skill with no limit goes everywhere")
	if _, err := Parse([]byte("version = 2\n")); err == nil {
		t.Error("a manifest from a newer Agent Hangar should be refused, not half read")
	}
}
