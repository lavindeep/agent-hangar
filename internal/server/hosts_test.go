package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheNameTheRefusalSuggestsIsTheNameThatWorks(t *testing.T) {
	var allowed []string
	handler := New(nil, nil, func() []string { return allowed }).Handler()
	get := func() string {
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = "Box1.tailnet.ts.net:4832"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Body.String()
	}
	refusal := get()
	_, suggested, found := strings.Cut(refusal, "hangar allow ")
	if !found {
		t.Fatalf("the refusal should suggest hangar allow: %s", refusal)
	}
	allowed = []string{strings.Trim(suggested, "\"}\n")}
	if allowed[0] != "box1.tailnet.ts.net" {
		t.Fatalf("the refusal should suggest the name without its port, got %q", allowed[0])
	}
	if got := get(); strings.Contains(got, "doesn't answer") {
		t.Fatalf("allowing %q didn't let the request in: %s", allowed[0], got)
	}
	for _, saved := range []string{"box1.tailnet.ts.net:4832", "https://box1.tailnet.ts.net/"} {
		allowed = []string{saved}
		if got := get(); strings.Contains(got, "doesn't answer") {
			t.Errorf("a name saved as %q should match: %s", saved, got)
		}
	}
}

func TestASavedNameAllowsOnlyAHostItNamesPlainly(t *testing.T) {
	refused := func(saved, host string) bool {
		handler := New(nil, nil, func() []string { return []string{saved} }).Handler()
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = host
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return strings.Contains(w.Body.String(), "doesn't answer")
	}
	for _, saved := range []string{"box1.tailnet.ts.net", " Box1.tailnet.ts.net:4832 ", "https://box1.tailnet.ts.net/"} {
		if refused(saved, "box1.tailnet.ts.net") {
			t.Errorf("%q should allow box1.tailnet.ts.net", saved)
		}
	}
	if refused("http://[fd7a::1]:4747/", "[fd7a::1]:4747") {
		t.Error("a bracketed IPv6 address should allow itself")
	}
	// A browser and a hand-written parser can disagree on any of these, so they allow nothing.
	for _, saved := range []string{
		"https://build.example:pass@box1.tailnet.ts.net/",
		"https://box1.tailnet.ts.net?next=a@build.example",
		"https://box1.tailnet.ts.net#a@build.example",
		"box1.tailnet.ts.net?next=https://build.example",
		`https://box1.tailnet.ts.net\@build.example`,
		"https://box1.tailnet.ts.net/path",
		"https://",
	} {
		for _, host := range []string{"box1.tailnet.ts.net", "build.example", ""} {
			if !refused(saved, host) {
				t.Errorf("%q should allow nothing, but let in %q", saved, host)
			}
		}
	}
}
