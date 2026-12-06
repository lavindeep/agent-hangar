package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheNameTheRefusalSuggestsIsTheNameThatWorks(t *testing.T) {
	var allowed []string
	handler := New(nil, nil, func() []string { return allowed }).Handler()
	get := func(host string) string {
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = host
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Body.String()
	}
	for host, want := range map[string]string{"Box1.tailnet.ts.net:4832": "box1.tailnet.ts.net", "[FD7A:0::1]:4747": "fd7a::1", "build_box.home:4747": "build_box.home"} {
		allowed = nil
		refusal := get(host)
		_, suggested, found := strings.Cut(refusal, "hangar allow ")
		if !found {
			t.Fatalf("the refusal should suggest hangar allow: %s", refusal)
		}
		allowed = []string{strings.Trim(suggested, "\"}\n")}
		if allowed[0] != want {
			t.Fatalf("the refusal to %s should suggest %s, got %q", host, want, allowed[0])
		}
		if got := get(host); strings.Contains(got, "doesn't answer") {
			t.Fatalf("allowing %q didn't let %s in: %s", allowed[0], host, got)
		}
	}
	allowed = nil
	for _, host := range []string{"box!1.home", "[build_box.home:4747]"} {
		if refusal := get(host); strings.Contains(refusal, "hangar allow") {
			t.Errorf("the refusal to %s should suggest hangar allow only for a name that would let it in: %s", host, refusal)
		}
	}
	for _, saved := range []string{"box1.tailnet.ts.net:4832", "https://box1.tailnet.ts.net/"} {
		allowed = []string{saved}
		if got := get("Box1.tailnet.ts.net:4832"); strings.Contains(got, "doesn't answer") {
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
	for _, saved := range []string{"http://[fd7a::1]:4747/", "[FD7A:0::1]", "fd7a::1"} {
		if refused(saved, "[fd7a::1]:4747") {
			t.Errorf("%q should allow the IPv6 address fd7a::1", saved)
		}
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
		"[abc]",
		"[fe80::1%eth0]",
		"[1.2.3.4]",
	} {
		for _, host := range []string{"box1.tailnet.ts.net", "build.example", "abc", "1.2.3.4", ""} {
			if !refused(saved, host) {
				t.Errorf("%q should allow nothing, but let in %q", saved, host)
			}
		}
	}
}
