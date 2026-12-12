package server

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/hangar"
)

func uploadServer(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	remote := filepath.Join(root, "remote.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	env := hangar.Env{Home: filepath.Join(root, "home"), Dir: filepath.Join(root, "hangar"), Host: "alpha.example.net",
		OS: runtime.GOOS, Version: "test", Now: time.Now}
	d, err := hangar.Init(env, remote, "")
	if err != nil {
		t.Fatal(err)
	}
	return New(d, fstest.MapFS{}, nil, nil)
}

func TestADroppedFileOverTheLimitIsRefusedWhole(t *testing.T) {
	s := uploadServer(t)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("kind", "skill")
	form.WriteField("name", "big")
	form.WriteField("paths", `["big/SKILL.md","big/data.txt"]`)
	part, _ := form.CreateFormFile("files", "big/SKILL.md")
	part.Write([]byte("---\nname: big\ndescription: Big.\n---\n"))
	part, _ = form.CreateFormFile("files", "big/data.txt")
	part.Write([]byte(strings.Repeat("x", 8<<20+1)))
	response := postUpload(s, form, &body)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "big/data.txt is larger than 8 MiB") {
		t.Fatalf("a file over the limit should be refused, got %d %s", response.Code, response.Body)
	}
	if _, err := os.Lstat(filepath.Join(s.d.Folder(), "skills", "big")); !os.IsNotExist(err) {
		t.Fatalf("part of the drop reached the library clone: %v", err)
	}
}

func postUpload(s *Server, form *multipart.Writer, body *bytes.Buffer) *httptest.ResponseRecorder {
	form.Close()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import/files", body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("X-Hangar-Token", s.token)
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, request)
	return response
}

type checkingWriter struct {
	*httptest.ResponseRecorder
	check func()
}

func (w checkingWriter) Write(p []byte) (int, error) {
	w.check()
	return w.ResponseRecorder.Write(p)
}

func TestSyncCanRunWhileSendingAnUploadReply(t *testing.T) {
	s := New(nil, nil, nil, nil)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/import/files", nil)
	request.Header.Set("X-Hangar-Token", s.token)
	reply := checkingWriter{httptest.NewRecorder(), func() {
		if !s.mu.TryLock() {
			t.Fatal("sending an upload reply still holds up sync")
		}
		s.mu.Unlock()
	}}
	s.Handler().ServeHTTP(reply, request)
	if reply.Code != http.StatusBadRequest || reply.Body.Len() == 0 {
		t.Fatal("expected a reply refusing the empty upload")
	}
}

func TestDroppedPathsSurviveBrowserEscaping(t *testing.T) {
	s := uploadServer(t)
	for _, tc := range []struct{ paths, want string }{
		{"", "Reload"},
		{`["SKILL.md"]`, "Reload"},
		{`["SKILL.md","has%22quote.txt","has%22quote.txt"]`, "more than once"},
		{`["SKILL.md","has\"quote.txt","has%22quote.txt"]`, "Windows"},
		{`["SKILL.md","has%22quote.txt","docs/note.txt"]`, ""},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		form.WriteField("kind", "skill")
		form.WriteField("name", "tool")
		if tc.paths != "" {
			form.WriteField("paths", tc.paths)
		}
		for _, file := range []struct{ name, content string }{
			{"SKILL.md", "---\nname: tool\ndescription: Tool.\n---\n"},
			{"has%22quote.txt", "percent"},
			{"has%22quote.txt", "note"},
		} {
			part, _ := form.CreateFormFile("files", file.name)
			part.Write([]byte(file.content))
		}
		reply := postUpload(s, form, &body)
		if tc.want != "" {
			if reply.Code != http.StatusBadRequest || !strings.Contains(reply.Body.String(), tc.want) {
				t.Fatalf("paths %q: got %d %s, want %s", tc.paths, reply.Code, reply.Body, tc.want)
			}
			continue
		}
		if reply.Code != http.StatusOK {
			t.Fatalf("got %d %s", reply.Code, reply.Body)
		}
		for path, want := range map[string]string{"has%22quote.txt": "percent", "docs/note.txt": "note"} {
			data, err := os.ReadFile(filepath.Join(s.d.Folder(), "skills", "tool", path))
			if err != nil || string(data) != want {
				t.Errorf("%s: got %q, %v", path, data, err)
			}
		}
	}
}
