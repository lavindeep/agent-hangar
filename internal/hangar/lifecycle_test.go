package hangar

import (
	"os"
	"strings"
	"testing"
)

func TestAnUnreachableRepositoryIsNamedInTheReport(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	if err := os.RemoveAll(w.remote); err != nil {
		t.Fatal(err)
	}
	report := a.sync()
	if report.Online || len(report.Problems) == 0 || !strings.Contains(report.Problems[0], "does not appear to be a git repository") {
		t.Fatalf("the report should say the repository is gone, got %+v", report)
	}
}
