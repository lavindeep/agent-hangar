package main

import (
	"strings"
	"testing"
)

func TestUninstallRefusalNamesOnlyTheTerminal(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	err := ownerOnly("uninstall")
	if err == nil || strings.Contains(err.Error(), "dashboard") || !strings.Contains(err.Error(), "at a terminal") {
		t.Fatalf("the dashboard has no uninstall, so the refusal shouldn't send the owner there: %v", err)
	}
	if !strings.Contains(usage, "Each tool keeps its files.\n                              Needs a person at a terminal.") {
		t.Fatal("hangar help doesn't say uninstall needs a person")
	}
}
