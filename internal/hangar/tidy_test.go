package hangar

import (
	"crypto/sha1"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// Unreachable objects pile up as reports replace each other. A sync packs them before Git's
// own cleanup would start at every fetch, and deletes none that Git would still keep.
func TestSyncPacksWhatOldReportsLeave(t *testing.T) {
	_, a := testLibrary(t)
	// Without this, Git 2.54 packs them during the fetch.
	a.git("config", "maintenance.strategy", "gc")
	var leftovers, files []string
	source := t.TempDir()
	for i := 0; len(leftovers) < 24; i++ {
		content := fmt.Sprintf("report %d\n", i)
		id := fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content)))
		if strings.HasPrefix(id, "17") {
			path := filepath.Join(source, id)
			write(t, path, content)
			leftovers, files = append(leftovers, id), append(files, path)
		}
	}
	a.git(append([]string{"hash-object", "-w", "--no-filters"}, files...)...)
	folder := a.libraryPath(".git/objects/17")
	old := time.Now().Add(-13 * 24 * time.Hour)
	for _, id := range leftovers {
		testutil.NoError(t, os.Chtimes(filepath.Join(folder, id[2:]), old, old))
	}
	loose := func() int {
		entries, _ := os.ReadDir(folder)
		return len(entries)
	}

	a.git("config", "gc.auto", "0")
	a.cleanSync()
	testutil.Require(t, loose() >= len(leftovers), "the sync overrode the owner's gc.auto")

	a.git("config", "--unset", "gc.auto")
	_, err := a.SyncSession(time.Minute)
	a.must(err)
	testutil.Require(t, loose() >= len(leftovers), "a session start waited for the cleanup")

	a.cleanSync()
	testutil.Require(t, loose() == 0, "%d loose objects are left", loose())
	for _, id := range leftovers {
		a.git("cat-file", "-e", id)
	}
}
