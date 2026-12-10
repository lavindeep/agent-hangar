package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpChangesNothingAndAnUnknownCommandSaysSo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HANGAR_DIR", filepath.Join(home, "hangar"))
	for _, args := range [][]string{{"init", "--help"}, {"share", "--help"}, {"unpair", "--help"}, {"uninstall", "-h"}, {"target", "add", "--help"}} {
		if err := run(args); err != nil {
			t.Errorf("hangar %s: %v", strings.Join(args, " "), err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "hangar")); err == nil {
		t.Error("asking for help wrote to Agent Hangar's folder")
	}
	for _, args := range [][]string{{"bogus"}, {"bogus", "--help"}} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), `"bogus" isn't a hangar command`) {
			t.Errorf("hangar %s: %v", strings.Join(args, " "), err)
		}
	}
}
