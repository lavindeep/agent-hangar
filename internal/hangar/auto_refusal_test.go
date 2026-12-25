package hangar

import (
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestAutoModeSaysWhyItCannotAcceptAnEdit(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	a.must(a.SetMode("auto"))
	a.installHook("pre-push", "#!/bin/sh\n! grep -q refs/heads/main || { echo 'error: private text' >&2; exit 1; }\n")
	a.edit(defaultRules, "Newer.\n")
	report := a.sync()
	problems := strings.Join(report.Problems, " ")
	testutil.CheckContains(t, problems, "Auto mode couldn't accept "+defaultRules)
	testutil.Check(t, !strings.Contains(problems, "private text"), "a local hook's text left this machine: %s", problems)
}

// Beta's change reaches the repository after alpha fetched and before alpha pushes.
func TestAcceptTriesAgainAfterAnotherMachinePushedFirst(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	b.edit(reviewEntry, skill+"From beta.\n")
	b.sync()
	l, err := a.loadLocal()
	a.must(err)
	tries := 0
	a.must(a.publish(&l, func(base string) (string, error) {
		if tries++; tries == 1 {
			b.accept(b.changeID(reviewDir))
		}
		return a.commitOn(base, "From alpha", a.owner(), func(ix *index) error {
			return ix.put(defaultRules, []byte("From alpha.\n"), false)
		})
	}))
	testutil.Equal(t, tries, 2)
	testutil.Equal(t, w.git("show", "main:"+defaultRules), "From alpha.")
	testutil.CheckContains(t, w.git("show", "main:"+reviewEntry), "From beta.")
}
