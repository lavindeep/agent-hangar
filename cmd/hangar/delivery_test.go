package main

import (
	"testing"

	"github.com/lavindeep/agent-hangar/internal/api"
)

func TestDeliveryNoteNamesOnlyReceivingTools(t *testing.T) {
	overview := api.Overview{Machines: []api.Machine{
		{ID: "a", Name: "alpha", Targets: []api.Target{{ID: "a/codex", Name: "Codex"}}},
		{ID: "b", Name: "beta", Targets: []api.Target{
			{ID: "b/claude", Name: "Claude Code"},
			{ID: "b/codex", Name: "Codex"},
		}},
		{ID: "g", Name: "gamma", Targets: []api.Target{{ID: "g/antigravity", Name: "Antigravity"}}},
	}}
	change := api.Change{Machine: "a", Reaches: []string{"b", "g"}, LocalTargets: []string{"a/codex"}}
	for _, tc := range []struct {
		targets []string
		want    string
	}{
		{[]string{"b/claude", "g/antigravity"}, "This also goes to gamma, plus Claude Code on beta and Codex on alpha."},
		{[]string{"b/codex", "g/antigravity"}, "This also goes to gamma, plus Codex on beta and Codex on alpha."},
		{nil, "This also goes to beta and gamma, plus Codex on alpha."},
	} {
		change.ReceivingTargets = tc.targets
		if got := deliveryNote(overview, change); got != tc.want {
			t.Errorf("targets %v: got %q, want %q", tc.targets, got, tc.want)
		}
	}
}
