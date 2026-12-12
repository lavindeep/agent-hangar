// Package testutil keeps common test checks short and reports their caller.
package testutil

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func NoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ErrorContains(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("expected an error containing %q, got %v", text, err)
	}
}

func Equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func Require(t *testing.T, ok bool, message string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(message, args...)
	}
}

func Check(t *testing.T, ok bool, message string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(message, args...)
	}
}

func Missing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be absent, got %v", path, err)
	}
}

func Contains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Fatalf("expected %q in %q", want, text)
	}
}

func CheckEqual[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func InitRemote(t *testing.T, path string) {
	t.Helper()
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", path).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
}

func File(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	NoError(t, err)
	if string(data) != want {
		t.Fatalf("%s contains %q, want %q", path, data, want)
	}
}

func Slice[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func CheckContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("expected %q in %q", want, text)
	}
}

func CheckError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("expected an error containing %q, got %v", want, err)
	}
}
