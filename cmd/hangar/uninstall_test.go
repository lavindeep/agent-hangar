package main

import (
	"os"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

func TestUninstallLeavesNoCommandLineFileBehind(t *testing.T) {
	env := hangar.Env{Dir: t.TempDir()}
	for _, path := range []string{configPath(env), lockPath(env), configPath(env) + ".tmp", servePortPath(env), listedPath(env)} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removeOwnFiles(env)
	if left, _ := os.ReadDir(env.Dir); len(left) > 0 {
		t.Errorf("Agent Hangar's folder still holds %s, so uninstall can't remove it", left[0].Name())
	}
}
