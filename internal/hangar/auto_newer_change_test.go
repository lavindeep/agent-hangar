package hangar

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// While alpha accepts one edit in auto mode, beta's change to another file is accepted and
// alpha's owner edits their older copy of it. Alpha must hold that edit, not put it over beta's.
func TestAutoModeHoldsAnEditOfAFileAcceptedMeanwhile(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	a.must(a.SetMode("auto"))
	b.sync()
	a.edit(reviewEntry, skill+"From alpha.\n")
	// Auto mode reads the clock after alpha looked at its files and before it fetches.
	now, done := a.env.Now, false
	a.env.Now = func() time.Time {
		if pc, _, _, _ := runtime.Caller(1); !done && strings.HasSuffix(runtime.FuncForPC(pc).Name(), ".autoAccept") {
			done = true
			b.edit(defaultRules, "From beta.\n")
			b.sync()
			a.edit(defaultRules, "Older copy.\n")
		}
		return now()
	}
	a.sync()
	testutil.Require(t, done, "beta's change should land during alpha's sync")
	a.sync()
	testutil.Equal(t, w.git("show", "main:"+defaultRules), "From beta.")
	a.expectPending(a.changeID(defaultRules), true)
}
