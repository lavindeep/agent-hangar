package hangar

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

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

// Several edits are due. The owner sees a reason for each refused one, and the others
// go in. A disk that ignores case can't hold the second skill whose name clashes.
func TestAutoModeGivesEachRefusedEditItsOwnReason(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	a.installHook("pre-push", `#!/bin/sh
while read -r _ new ref old; do
	test "$ref" = refs/heads/main || continue
	! git diff --name-only "$old" "$new" | grep -q ^skills/review/ || { echo 'error: private text' >&2; exit 1; }
done
`)
	a.edit(defaultRules, "Newer.\n")
	a.edit(reviewEntry, skill+"Newer.\n")
	a.edit("skills/zip/SKILL.md", "---\nname: zip\ndescription: Zip.\n---\n")
	want := []string{"Auto mode couldn't accept skills/review: Git couldn't update the repository. Accept it yourself to see why."}
	if !diskFoldsCase(t) {
		a.edit("skills/Review/SKILL.md", "---\nname: Review\ndescription: Twin.\n---\n")
		want = append([]string{"Auto mode couldn't accept skills/Review: skills/Review differs from skills/review only in letter case, which macOS and Windows read as the same name. Pick another name."}, want...)
	}
	before := a.head()
	testutil.Slice(t, a.sync().Problems, want)
	testutil.Equal(t, w.git("log", "--reverse", "--format=%s", before+"..main"),
		"Accept instructions/default.md from alpha\nAccept skills/zip from alpha")
	a.expectPending(a.changeID(reviewDir), true)
}

// The connection drops after the sync's own fetch. Auto mode stops trying, and still says why
// each edit waits.
func TestAutoModeExplainsEveryEditWhenTheConnectionDrops(t *testing.T) {
	w, a := testLibrary(t)
	a.must(a.SetMode("auto"))
	now := a.env.Now
	a.env.Now = func() time.Time {
		if pc, _, _, _ := runtime.Caller(1); strings.HasSuffix(runtime.FuncForPC(pc).Name(), ".autoAccept") {
			_ = os.Rename(w.remote, w.remote+".gone")
		}
		return now()
	}
	a.edit(defaultRules, "Newer.\n")
	a.edit(reviewEntry, skill+"Newer.\n")
	problems := strings.Join(a.sync().Problems, "\n")
	for _, item := range []string{defaultRules, reviewDir} {
		testutil.CheckContains(t, problems, "Auto mode couldn't accept "+item+": Git couldn't update the repository.")
	}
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
