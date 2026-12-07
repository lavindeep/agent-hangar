package hook

import (
	"strings"
	"testing"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

func TestASessionLeavesOutProblemsOnlyTheOwnerCanFix(t *testing.T) {
	report := hangar.Report{Problems: []string{"only the owner can fix this.", "an agent can help with this."}, OwnerOnly: []string{"only the owner can fix this."}}
	text := strings.Join(notice(report, nil), "\n")
	if strings.Contains(text, "only the owner") || !strings.Contains(text, "an agent can help") {
		t.Errorf("the notice should carry every problem but the quiet ones: %q", text)
	}
}
