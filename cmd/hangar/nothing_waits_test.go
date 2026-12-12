package main

import (
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
)

func TestChangesNamesWhatStillNeedsTheOwner(t *testing.T) {
	now := time.Now()
	overview := api.Overview{CheckedAt: &now, Machines: []api.Machine{{Name: "alpha", Self: true}}}
	if got := changeSummary(overview); got != "The saved reports show no changes." {
		t.Errorf("empty list: %q", got)
	}
	overview.Machines = append(overview.Machines,
		api.Machine{Name: "beta", Behind: true},
		api.Machine{Name: "gamma", Behind: true, Problems: []string{"couldn't write settings.json."}},
	)
	for _, changes := range [][]api.Change{nil, {{Item: "skills/review"}}} {
		overview.Changes = changes
		got := changeSummary(overview)
		for _, want := range []string{"gamma needs you", "1 machine hasn't caught up", "hangar status", "hangar sync"} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in %q", want, got)
			}
		}
		if strings.Contains(got, "no changes") != (len(changes) == 0) {
			t.Errorf("wrong summary for %d changes: %q", len(changes), got)
		}
	}
}

func TestMissingOrOldSyncDoesNotGiveTheAllClear(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	self := []api.Machine{{Self: true}}
	for _, overview := range []api.Overview{{}, {Machines: self}, {Machines: self, CheckedAt: &old}} {
		if got := changeSummary(overview); !strings.Contains(got, "hangar sync") || strings.Contains(got, "No changes were waiting") {
			t.Errorf("missing warning: %q", got)
		}
	}
}
