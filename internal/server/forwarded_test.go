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
func TestARequestThroughAProxyNeedsAnAllowedName(t *testing.T) {
	var allowed []string
	dashboard := httptest.NewServer(New(nil, nil, func() []string { return allowed }).Handler())
	defer dashboard.Close()
	target, _ := url.Parse(dashboard.URL)
	proxy := httptest.NewServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
		r.Out.Header.Set("X-Forwarded-Host", r.In.Host)
		r.Out.Header.Set("X-Forwarded-For", "100.64.0.7")
	}})
	defer proxy.Close()
	refused := func(server, host string) bool {
		r, _ := http.NewRequest("GET", server+"/api/missing", nil)
		r.Host = host
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusForbidden
	}
	for _, host := range []string{"127.0.0.1", "localhost:4747", "[::1]:4747", "box.tail1234.ts.net"} {
		if !refused(proxy.URL, host) {
			t.Errorf("a forwarded request for %s should need an allowed name", host)
		}
	}
	allowed = []string{"box.tail1234.ts.net"}
	if refused(proxy.URL, "box.tail1234.ts.net") {
		t.Error("a forwarded request for an allowed name should pass")
	}
	if !refused(proxy.URL, "127.0.0.1") {
		t.Error("a forwarded request for 127.0.0.1 should still need the allowed name")
	}
	allowed = nil
	if !refused(proxy.URL, "box.tail1234.ts.net") {
		t.Error("hangar disallow should cut off a forwarded request")
	}
	for _, host := range []string{"127.0.0.1:4747", "localhost:4747"} {
		if refused(dashboard.URL, host) {
			t.Errorf("a request on this machine for %s should pass", host)
		}
	}
}

func TestAnyForwardingHeaderMarksARequestAsFromAnotherDevice(t *testing.T) {
	handler := New(nil, nil, func() []string { return nil }).Handler()
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = "127.0.0.1:4747"
		r.Header.Set(header, "")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("a request with %s should need an allowed name, got %d", header, w.Code)
		}
		if body := w.Body.String(); strings.Contains(body, "hangar allow") || !strings.Contains(body, "another device") {
			t.Errorf("the refusal with %s should say the request came from another device and suggest no command: %s", header, body)
		}
	}
}
