package server

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestNoOtherSiteCanFrameTheDashboard(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}}
	handler := New(nil, assets, func() []string { return nil }).Handler()
	for _, path := range []string{"/", "/api/missing"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4747"+path, nil))
		if got := w.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
			t.Errorf("%s answered with Content-Security-Policy %q", path, got)
		}
	}
}
