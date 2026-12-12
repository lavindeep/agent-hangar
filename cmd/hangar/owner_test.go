package main

import (
	"strings"
	"testing"
)

func TestUninstallRefusalNamesOnlyTheTerminal(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	for _, args := range [][]string{{"update"}, {"update", "--all"}} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), "person at a terminal") {
			t.Errorf("%v must be an owner decision, got %v", args, err)
		}
	}
	err := ownerOnly("uninstall")
	if err == nil || strings.Contains(err.Error(), "dashboard") || !strings.Contains(err.Error(), "at a terminal") {
		t.Fatalf("the dashboard has no uninstall, so the refusal shouldn't send the owner there: %v", err)
	}
	if !strings.Contains(usage, "keeps its files.\n                              Needs a person at a terminal.") {
		t.Fatal("hangar help doesn't say uninstall needs a person")
	}
}
