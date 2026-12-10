package main

import (
	"testing"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// Rolling back an add takes the item off every machine, so the question says so first.
func TestLeavingNoteSaysWhatARollbackTakesOff(t *testing.T) {
	beta := "m_beta"
	names := map[string]string{beta: "beta"}
	files := func(status string, paths ...string) api.Diff {
		var diff api.Diff
		for _, path := range paths {
			diff.Files = append(diff.Files, api.DiffFile{Path: path, Status: status})
		}
		return diff
	}
	for _, tc := range []struct {
		items []string
		diff  api.Diff
		want  string
	}{
		{[]string{"skills/pdf"}, files("added", "skills/pdf/SKILL.md", "skills/pdf/run.sh"),
			"skills/pdf leaves every machine, beta too. Where a tool has it, the machine saves a copy to backup.zip first."},
		{[]string{"instructions/work.md", "hangar.toml"},
			api.Diff{Files: []api.DiffFile{{Path: "hangar.toml", Status: "modified"}, {Path: "instructions/work.md", Status: "added"}}},
			"instructions/work.md leaves every machine, beta too. Where a tool has it, the machine saves a copy to backup.zip first. The tools set to read it go back to what the library gave them before, which may be no instructions file."},
		{[]string{"skills/pdf"}, files("modified", "skills/pdf/SKILL.md"), ""},
		{[]string{"settings/claude.json"}, files("added", "settings/claude.json"), ""},
	} {
		entry := api.HistoryEntry{Items: tc.items, Machine: &beta}
		if got := leavingNote(entry, tc.diff, names); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.items, got, tc.want)
		}
	}
}
