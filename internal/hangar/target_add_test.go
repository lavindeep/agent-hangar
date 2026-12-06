package hangar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddTargetRefusesAToolFolderUnderAnotherCase(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	other := filepath.Join(a.home, ".CLAUDE")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this file system tells names apart by case")
	}
	if _, err := a.AddTarget("claude", other, "Same folder"); err == nil || !strings.Contains(err.Error(), `is already the target "Claude Code"`) {
		t.Fatalf("~/.CLAUDE is ~/.claude on this file system, so adding it should be refused as a duplicate, got %v", err)
	}
}
