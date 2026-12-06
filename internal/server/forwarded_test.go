package server

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
)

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
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s for Host %s: got %d, want %d", server, host, resp.StatusCode, want)
		}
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
