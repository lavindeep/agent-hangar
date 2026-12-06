package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTheServerAnswersMethodsAndFilesPlainly(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":         {Data: []byte("<html><head></head></html>")},
		"assets/app-1a2b.js": {Data: []byte("app")},
		"placeholder.txt":    {Data: []byte("x")},
	}
	handler := New(nil, assets, func() []string { return nil }).Handler()
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:4747"+path, nil))
		return w
	}
	if w := request("POST", "/api/overview"); w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Errorf("POST to a GET route should get 405 with Allow: GET, got %d %q", w.Code, w.Header().Get("Allow"))
	}
	if w := request("GET", "/api/sync"); w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Errorf("GET to a POST route should get 405 with Allow: POST, got %d %q", w.Code, w.Header().Get("Allow"))
	}
	if w := request("GET", "/api/nothing"); w.Code != 404 {
		t.Errorf("an unknown address should get 404, got %d", w.Code)
	}
	for _, folder := range []string{"/assets/", "/assets"} {
		if w := request("GET", folder); strings.Contains(w.Body.String(), "app-1a2b.js") || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s should not list its files or be cached for good: %q %s", folder, w.Header().Get("Cache-Control"), w.Body)
		}
	}
	if got := request("GET", "/assets/app-1a2b.js").Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("a hashed asset should be cached for good, got %q", got)
	}
	if got := request("GET", "/placeholder.txt").Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("a file without a hash in its name must not be cached for good, got %q", got)
	}
}
