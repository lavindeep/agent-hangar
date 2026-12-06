package main

import (
	"io"
	"strings"
	"testing"
)

func TestAskAcceptsOnlyYesEndedWithEnter(t *testing.T) {
	for _, c := range []struct{ typed, refusal string }{
		{"yes\n", ""},
		{"YES\r\n", ""},
		{"yes", `uninstall canceled. Expected "yes", received "yes" with no Enter`},
		{"\x1b[?997;1nyes\n", `uninstall canceled. Expected "yes", received "\x1b[?997;1nyes"`},
		{strings.Repeat("n", 50) + "\n", `uninstall canceled. Expected "yes", received "` + strings.Repeat("n", 40) + `..."`},
	} {
		err := ask(strings.NewReader(c.typed), io.Discard, "uninstall", "Go?")
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.refusal {
			t.Errorf("typing %q: got %q, want %q", c.typed, got, c.refusal)
		}
	}
}
