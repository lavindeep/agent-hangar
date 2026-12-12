package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestSavingStateWaitsForAReaderToLetGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	testutil.NoError(t, writeJSON(path, map[string]int{"old": 1}))
	reader, err := os.Open(path)
	testutil.NoError(t, err)
	synctest.Test(t, func(t *testing.T) {
		done := make(chan error, 1)
		go func() { done <- writeJSON(path, map[string]int{"new": 1}) }()
		synctest.Wait()
		testutil.Check(t, len(done) <= 0, "a write finished while the file was still open")
		reader.Close()
		testutil.NoError(t, <-done)
	})
	var got map[string]int
	if err := readJSON(path, &got); err != nil || got["new"] != 1 {
		t.Fatalf("got %v %v", got, err)
	}
}
