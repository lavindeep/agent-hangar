package hangar

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSavingStateWaitsForAReaderToLetGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := writeJSON(path, map[string]int{"old": 1}); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		reader.Close()
	}()
	if err := writeJSON(path, map[string]int{"new": 1}); err != nil {
		t.Fatalf("saving while the dashboard reads the file should wait for it, got %v", err)
	}
	var got map[string]int
	if err := readJSON(path, &got); err != nil || got["new"] != 1 {
		t.Fatalf("got %v %v", got, err)
	}
}
