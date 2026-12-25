package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lavindeep/agent-hangar/internal/testutil"
)

func TestOnlyDataScriptsAndStylesAreCompressed(t *testing.T) {
	d, _, _ := testLibrary(t)
	assets := fstest.MapFS{
		"index.html":             {Data: []byte("<html><head></head></html>")},
		"assets/app-1a2b.js":     {Data: []byte(strings.Repeat("export const app = 1;\n", 200))},
		"assets/app-1a2b.css":    {Data: []byte(strings.Repeat("body { color: red }\n", 200))},
		"assets/font-1a2b.woff2": {Data: []byte("wOF2font")},
	}
	// A real server, because it drops a HEAD body and guesses a missing Content-Type.
	dashboard := httptest.NewServer(New(d, assets, nil, nil).Handler())
	defer dashboard.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	request := func(method, path, accept, span string) (*http.Response, []byte) {
		t.Helper()
		r, err := http.NewRequest(method, dashboard.URL+path, nil)
		testutil.NoError(t, err)
		if accept != "" {
			r.Header.Set("Accept-Encoding", accept)
		}
		if span != "" {
			r.Header.Set("Range", span)
		}
		resp, err := client.Do(r)
		testutil.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		testutil.NoError(t, err)
		return resp, body
	}

	const immutable = "public, max-age=31536000, immutable"
	for _, file := range []struct {
		path, kind, cache string
		zipped            bool
	}{
		{"/api/overview", "application/json", "no-store", true},
		{"/assets/app-1a2b.js", "text/javascript; charset=utf-8", immutable, true},
		{"/assets/app-1a2b.css", "text/css; charset=utf-8", immutable, true},
		{"/assets/font-1a2b.woff2", "font/woff2", immutable, false},
		{"/", "text/html; charset=utf-8", "no-store", false},
	} {
		_, plain := request("GET", file.path, "", "")
		for _, c := range []struct {
			method, accept string
			takes          bool
		}{
			{"GET", "", false},
			{"GET", "gzip;q=0", false},
			{"GET", "br, GZIP ; Q=0.000", false},
			{"GET", "br, x-gzip2", false},
			{"GET", "gzip, deflate, br, zstd", true},
			{"GET", "br;q=1.0, gzip;q=0.5", true},
			{"HEAD", "gzip", true},
			{"HEAD", "", false},
		} {
			name := c.method + " " + file.path + " with Accept-Encoding " + c.accept
			resp, body := request(c.method, file.path, c.accept, "")
			encoding, vary := "", ""
			if file.zipped {
				vary = "Accept-Encoding"
				if c.takes {
					encoding = "gzip"
				}
			}
			headers := map[string]string{"Cache-Control": file.cache, "Content-Encoding": encoding, "Vary": vary}
			if c.takes {
				// For a plain file, Go asks the operating system for the type.
				headers["Content-Type"] = file.kind
			}
			for header, want := range headers {
				got := resp.Header.Get(header)
				testutil.Check(t, got == want, "%s: got %s %q, want %q", name, header, got, want)
			}
			testutil.Check(t, resp.StatusCode == 200, "%s: got %d", name, resp.StatusCode)
			if encoding == "gzip" && c.method == "GET" {
				zip, err := gzip.NewReader(bytes.NewReader(body))
				testutil.NoError(t, err)
				body, err = io.ReadAll(zip)
				testutil.NoError(t, err)
			}
			want := plain
			if c.method == "HEAD" {
				want = nil
			}
			testutil.Check(t, bytes.Equal(body, want), "%s: the body differs from the plain one", name)
		}
	}

	resp, body := request("GET", "/assets/app-1a2b.js", "gzip", "bytes=0-5")
	testutil.Check(t, resp.StatusCode == 206 && string(body) == "export" && resp.Header.Get("Content-Encoding") == "",
		"a range should be a plain 206, got %d %q %q", resp.StatusCode, resp.Header.Get("Content-Encoding"), body)
	testutil.CheckEqual(t, resp.Header.Get("Vary"), "Accept-Encoding")
}
