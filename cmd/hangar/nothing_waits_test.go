package main

import (
	"testing"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// An empty change list says every machine matches the library only when that is true.
func TestNothingWaitsNamesWhatStillNeedsTheOwner(t *testing.T) {
	ok := api.Machine{Name: "alpha"}
	behind := api.Machine{Name: "beta", Behind: true}
	troubled := api.Machine{Name: "gamma", Behind: true, Problems: []string{"couldn't write settings.json."}}
	delta, eta := troubled, troubled
	delta.Name, eta.Name = "delta", "eta"
	for _, tc := range []struct {
		machines []api.Machine
		want     string
	}{
		{[]api.Machine{ok}, "Nothing waits. Every machine that has reported matches the library."},
		{[]api.Machine{ok, behind}, "Nothing waits, but 1 machine hasn't caught up with the library yet. hangar status shows where each machine is."},
		{[]api.Machine{ok, troubled}, "Nothing waits, but gamma needs you. hangar status shows where each machine is."},
		{[]api.Machine{troubled, behind}, "Nothing waits, but gamma needs you, and 1 machine hasn't caught up with the library yet. hangar status shows where each machine is."},
		{[]api.Machine{troubled, delta, eta}, "Nothing waits, but gamma, delta and eta need you. hangar status shows where each machine is."},
	} {
		if got := nothingWaits(tc.machines); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
