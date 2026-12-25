package hangar

import (
	"runtime"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// The names come from Git's text, which the owner's Git settings and the names themselves change.
func TestADiffNamesEveryFile(t *testing.T) {
	a := newWorld(t).library()
	names := []string{"plain.md", "with a space.md", "a b/c b/d.md", "café.md"}
	if runtime.GOOS != "windows" {
		// Git on Windows refuses these names.
		names = append(names, `say "hi".md`, "tab\there.md")
	}
	base, err := a.commitOn(a.head(), "Add", a.owner(), func(ix *index) error {
		for _, name := range names {
			a.must(ix.put(name, []byte("text\n"), false))
			a.must(ix.put("empty "+name, nil, false))
			a.must(ix.put("binary "+name, []byte("\x00"), false))
		}
		return nil
	})
	a.must(err)
	for _, setting := range []string{"diff.mnemonicPrefix", "diff.noprefix"} {
		a.git("config", setting, "true")
		for _, change := range [][2]string{{a.head(), base}, {base, a.head()}} {
			diff, err := a.diff(change[0], change[1], "")
			a.must(err)
			got := map[string]bool{}
			for _, file := range diff.Files {
				got[file.Path] = true
			}
			testutil.CheckEqual(t, len(diff.Files), 3*len(names))
			for _, name := range names {
				testutil.Check(t, got[name] && got["empty "+name] && got["binary "+name], "%s: %q is missing from %v", setting, name, got)
			}
		}
	}
}
