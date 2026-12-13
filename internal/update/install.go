package update

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// On Windows a path-based Stat can look up the replacement's identity during
// SameFile. Take it from an open file instead.
func Identity(path string) (os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

// Profiles using the same executable share its lock and upgrade receipts.
func Dir(exe string) string {
	return filepath.Join(filepath.Dir(exe), "."+filepath.Base(exe)+".updates")
}

func checksum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// At startup the installed file may already be newer than the running image.
// After that, only hash it when its identity changes.
func Replaced(exe, running string, original os.FileInfo) bool {
	if original != nil {
		if info, err := os.Stat(exe); err != nil || os.SameFile(original, info) {
			return false
		}
	}
	if _, err := os.Stat(Dir(exe)); err != nil {
		return false
	}
	version, err := os.ReadFile(filepath.Join(Dir(exe), checksum(exe)))
	return err == nil && Newer(string(version), running)
}

// The caller holds the executable lock. Publish a receipt per digest so an
// interrupted second update can't hide the first one from a running dashboard.
func (r Release) Install(exe, staged string, original os.FileInfo, authorize func() error) error {
	current, err := Identity(exe)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return errors.New("Agent Hangar changed while downloading. Run hangar update again")
	}
	sum := checksum(staged)
	if "sha256:"+sum != r.digest {
		return errors.New("the download changed before installation. Run hangar update again")
	}
	tmp, err := os.CreateTemp(Dir(exe), "receipt-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(r.Version)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(Dir(exe), sum)); err != nil {
		return err
	}
	if err := syncDir(Dir(exe)); err != nil {
		return err
	}
	if err := authorize(); err != nil {
		return err
	}
	if err := replace(staged, exe); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(exe)); err != nil {
		log.Printf("Installed Agent Hangar %s, but couldn't sync the folder to disk: %v", r.Version, err)
	}
	return nil
}
