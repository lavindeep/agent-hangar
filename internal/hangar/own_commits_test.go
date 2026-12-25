package hangar

import (
	"testing"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

// The owner can run git commit in the library folder out of habit. Nothing accepted the
// commit, so its files wait for review like any other edit.
func TestCommitsMadeByHandWaitForReview(t *testing.T) {
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "same library", true: "newer library"}[moved], func(t *testing.T) {
			a, b := newWorld(t).pair()
			a.sync()
			a.stage(defaultRules, "First.\n")
			a.commitStaged("First")
			a.stage(defaultRules, "By hand.\n")
			a.stage("skills/notes/SKILL.md", "---\nname: notes\ndescription: Test.\n---\n")
			a.commitStaged("Second")
			if moved {
				b.edit(reviewEntry, skill+"From beta.\n")
				b.syncAndAccept(reviewDir)
			}
			a.cleanSync()
			testutil.Equal(t, a.read(claudeRules), "By hand.\n")
			a.expectPending(a.changeID(defaultRules), true)
			a.expectPending(a.changeID("skills/notes"), true)
			testutil.Equal(t, a.head(), a.rev(originRef))
			a.accept(a.changeID(defaultRules), a.changeID("skills/notes"))
			b.sync()
			testutil.Equal(t, b.read(claudeRules), "By hand.\n")
		})
	}
}

// Someone can rewrite main to remove a secret. A clone that still holds it must not offer it.
func TestARewrittenMainIsNotOfferedAgain(t *testing.T) {
	w := newWorld(t)
	a, b := w.pair()
	before := a.head()
	a.edit(defaultRules, "Removed later.\n")
	a.syncAndAccept(defaultRules)
	b.sync()
	w.git("update-ref", "refs/heads/main", before)
	b.cleanSync()
	b.expectPending(b.changeID(defaultRules), false)
	testutil.Equal(t, b.read(claudeRules), "Be brief.\n")
}
