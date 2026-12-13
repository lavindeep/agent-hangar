package server

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestNoOtherSiteCanFrameTheDashboard(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}}
	handler := New(nil, assets, nil, nil).Handler()
	for _, path := range []string{"/", "/api/missing"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4747"+path, nil))
		if got := w.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
			t.Errorf("%s answered with Content-Security-Policy %q", path, got)
		}
	}
}

// A request through tailscale serve keeps the Host its client sent and gains the proxy's
// forwarding headers, as Tailscale's proxy sets them.
func TestARequestThroughAProxyNeedsAPairedDevice(t *testing.T) {
	d := newSharedDashboard(nil)
	dashboard := httptest.NewServer(d.handler)
	defer dashboard.Close()
	target, _ := url.Parse(dashboard.URL)
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
		r.Out.Header.Set("X-Forwarded-Host", r.In.Host)
		r.Out.Header.Set("X-Forwarded-For", "100.64.0.7")
	}})
	defer proxy.Close()
	// /api/missing answers 404 once a request gets past the check.
	expect := func(server, host string, want int, cookies ...*http.Cookie) {
		t.Helper()
		r, _ := http.NewRequest("GET", server+"/api/missing", nil)
		r.Host = host
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		resp, err := http.DefaultClient.Do(r)
		testutil.NoError(t, err)
		resp.Body.Close()
		testutil.Check(t, resp.StatusCode == want, "%s for Host %s: got %d, want %d", server, host, resp.StatusCode, want)
	}
	hosts := []string{"127.0.0.1", "localhost:4747", "[::1]:4747", "box.tail1234.ts.net"}
	for _, host := range hosts {
		expect(proxy.URL, host, http.StatusForbidden)
	}
	d.pairing = &Pairing{}
	for _, host := range hosts {
		expect(proxy.URL, host, http.StatusUnauthorized)
	}
	cookie := d.pairWith(d.code()).Result().Cookies()[0]
	expect(proxy.URL, "box.tail1234.ts.net", http.StatusNotFound, cookie)
	for _, host := range []string{"127.0.0.1:4747", "localhost:4747"} {
		expect(dashboard.URL, host, http.StatusNotFound)
	}
}

func TestAnyForwardingHeaderMarksARequestAsFromAnotherDevice(t *testing.T) {
	handler := newSharedDashboard(nil).handler
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = "127.0.0.1:4747"
		r.Header.Set(header, "")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "another device") {
			t.Errorf("a request with %s came from another device, got %d %s", header, w.Code, w.Body)
		}
	}
}

func TestTheServerAnswersMethodsAndFilesPlainly(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":         {Data: []byte("<html><head></head></html>")},
		"assets/app-1a2b.js": {Data: []byte("app")},
		"placeholder.txt":    {Data: []byte("x")},
	}
	handler := New(nil, assets, nil, nil).Handler()
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:4747"+path, nil))
		return w
	}
	if w := request("POST", "/api/overview"); w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST to a GET route should get 405 with Allow: GET, HEAD, got %d %q", w.Code, w.Header().Get("Allow"))
	}
	if w := request("GET", "/api/sync"); w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Errorf("GET to a POST route should get 405 with Allow: POST, got %d %q", w.Code, w.Header().Get("Allow"))
	}
	testutil.CheckEqual(t, request("GET", "/api/nothing").Code, 404)
	for _, folder := range []string{"/assets/", "/assets"} {
		if w := request("GET", folder); w.Code != 302 || w.Header().Get("Location") != "/" {
			t.Errorf("%s should send the browser to the dashboard at /, got %d %q %s", folder, w.Code, w.Header().Get("Location"), w.Body)
		}
	}
	testutil.CheckContains(t, request("GET", "/assets/app-1a2b.js").Header().Get("Cache-Control"), "immutable")
	if got := request("GET", "/placeholder.txt").Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("a file without a hash in its name must not be cached for good, got %q", got)
	}
}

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
