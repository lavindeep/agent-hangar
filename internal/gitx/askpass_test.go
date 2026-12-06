package gitx

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Editors such as VS Code name an askpass program in their terminals. A sync started
// there, or by the background program, must still never open a password window.
func TestGitNeverRunsTheOwnersAskpassProgram(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="hangar"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	dir := t.TempDir()
	called := filepath.Join(dir, "called")
	askpass := filepath.Join(dir, "askpass.sh")
	script := "#!/bin/sh\necho called > '" + filepath.ToSlash(called) + "'\nexit 1\n"
	if err := os.WriteFile(askpass, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ls := func(c Cmd, config ...string) bool {
		args := append([]string{"-c", "credential.helper="}, config...)
		Repo{}.RunWith(c, append(args, "ls-remote", server.URL+"/r.git")...)
		_, err := os.Stat(called)
		os.Remove(called)
		return err == nil
	}

	// Git runs the script when told to directly, so the check below means something here.
	if !ls(Cmd{Env: []string{"GIT_ASKPASS=" + askpass}}) {
		t.Fatal("git didn't run the askpass script even when told to")
	}
	t.Setenv("GIT_ASKPASS", askpass)
	t.Setenv("SSH_ASKPASS", askpass)
	if ls(Cmd{}, "-c", "core.askPass="+askpass) {
		t.Fatal("git ran the owner's askpass program")
	}
}
