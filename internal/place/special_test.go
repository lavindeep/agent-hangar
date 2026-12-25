//go:build darwin || linux

package place

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAPipeStopsReplacementBeforeTheSkillOrBackupChanges(t *testing.T) {
	p := placer(t)
	testutil.NoError(t, p.Save(write(t, filepath.Join(p.Home, "notes.md"), "earlier backup")))
	before := read(t, p.Backup)
	source := filepath.Join(p.Library, "skills", "review")
	write(t, filepath.Join(source, "SKILL.md"), "library")
	dest := filepath.Join(p.Home, ".claude", "skills", "review")
	mine := write(t, filepath.Join(dest, "SKILL.md"), "mine")
	pipe := filepath.Join(dest, "events")
	testutil.NoError(t, syscall.Mkfifo(pipe, 0o600))

	done := make(chan error, 1)
	go func() { done <- p.Replace(dest, source) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "events") || !strings.Contains(err.Error(), "Move") {
			t.Fatalf("expected advice about the pipe, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("backup waited for a writer on the pipe")
	}
	if IsLink(dest) || read(t, mine) != "mine" || read(t, p.Backup) != before {
		t.Fatal("the failed replacement changed the skill or the earlier backup")
	}
	if info, err := os.Lstat(pipe); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("the pipe is gone")
	}
}

// The system refuses to grow a file past the limit, as on a full disk. The limit holds for
// the whole process, so the test runs itself again with it.
func TestAWriteThatFailsMidwayLeavesTheOldArchive(t *testing.T) {
	if os.Getenv("HANGAR_TEST_FILE_LIMIT") == "" {
		again := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		again.Env = append(os.Environ(), "HANGAR_TEST_FILE_LIMIT=1")
		if out, err := again.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	p := placer(t)
	var links []string
	for i := range 4 {
		source := filepath.Join(p.Library, "skills", fmt.Sprint(i))
		write(t, filepath.Join(source, "SKILL.md"), "skill")
		write(t, filepath.Join(source, "data"), string(randomBytes(100_000)))
		link := filepath.Join(p.Home, fmt.Sprint(i))
		testutil.NoError(t, os.Symlink(source, link))
		links = append(links, link)
	}
	testutil.NoError(t, p.Save(write(t, filepath.Join(p.Home, "notes.md"), "earlier backup")))
	before := read(t, p.Backup)
	signal.Ignore(syscall.SIGXFSZ)
	var limit syscall.Rlimit
	testutil.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit))
	limit.Cur = 250_000
	testutil.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit))

	testutil.Require(t, !p.saveTogether(links), "the write passed the limit")
	testutil.Require(t, read(t, p.Backup) == before, "the failed write changed the old archive")
	_, err := os.Lstat(p.Backup + ".tmp")
	testutil.Require(t, os.IsNotExist(err), "the failed write left its file: %v", err)
	failed, err := p.SaveLinked(links)
	testutil.Require(t, err != nil && failed == links[2], "expected the third link to fail, got %q: %v", failed, err)
	for _, link := range links {
		read(t, filepath.Join(link, "SKILL.md"))
		read(t, filepath.Join(link, "data"))
	}
}

func randomBytes(size int) []byte {
	data := make([]byte, size)
	rand.Read(data)
	return data
}
