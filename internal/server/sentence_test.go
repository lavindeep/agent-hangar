package server

import "testing"

func TestAnErrorKeepsTheCaseOfAPathItStartsWith(t *testing.T) {
	for text, want := range map[string]string{
		"über isn't a library file":                                    "Über isn't a library file.",
		"skills/up is already waiting for your review on this machine": "skills/up is already waiting for your review on this machine.",
		"default.md is too big":                                        "default.md is too big.",
		"there is no SKILL.md at that link, so it isn't a skill":       "There is no SKILL.md at that link, so it isn't a skill.",
	} {
		if got := sentence(text); got != want {
			t.Errorf("sentence(%q) = %q, want %q", text, got, want)
		}
	}
}
