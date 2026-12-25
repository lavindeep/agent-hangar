package server

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// zipped gives the type of each kind of file under assets/ that is sent compressed. Go would
// guess the type from the compressed bytes, and a browser refuses a script with a wrong one.
var zipped = map[string]string{
	".js":  "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8",
}

// gzipWriter compresses an answer's body. Never use it for index.html: that page holds the
// token, and the size of a compressed page can give away what is in it.
type gzipWriter struct {
	http.ResponseWriter
	zip *gzip.Writer // nil for HEAD, which has no body
}

func newGzipWriter(w http.ResponseWriter, r *http.Request) gzipWriter {
	w.Header().Set("Content-Encoding", "gzip")
	if r.Method == http.MethodHead {
		return gzipWriter{w, nil}
	}
	return gzipWriter{w, gzip.NewWriter(w)}
}

func (w gzipWriter) Write(p []byte) (int, error) {
	if w.zip == nil {
		return len(p), nil
	}
	return w.zip.Write(p)
}

func (w gzipWriter) Close() error {
	if w.zip == nil {
		return nil
	}
	return w.zip.Close()
}

// takesGzip decides whether to compress the answer to r, and marks the answer as one that
// depends on Accept-Encoding. A range counts bytes of the plain file, so it stays plain.
func takesGzip(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Header.Get("Range") != "" {
		return false
	}
	for _, coding := range strings.Split(strings.Join(r.Header.Values("Accept-Encoding"), ","), ",") {
		name, weight, weighted := strings.Cut(strings.ToLower(coding), ";")
		if strings.TrimSpace(name) != "gzip" {
			continue
		}
		if !weighted {
			return true
		}
		value, found := strings.CutPrefix(strings.TrimSpace(weight), "q=")
		q, err := strconv.ParseFloat(value, 64)
		return found && err == nil && q > 0
	}
	return false
}
