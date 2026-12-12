package place

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (p Placer) replacements() string {
	return filepath.Join(filepath.Dir(p.Backup), "replaced")
}

// A tool can still write through an open file after its name becomes a
// link. Keep the original on the tool's disk through the next Hangar run.
// The extra directory keeps a parked SKILL.md out of the tool's skill list.
func (p Placer) replaceFound(dest, source string, backup SavedEdit) error {
	if !backup.Matches(dest) {
		// Two tools can share the same physical folder.
		if LinkTarget(dest) == source {
			return nil
		}
		return fmt.Errorf("%s changed after it was backed up. Look at it again, then decide", p.Show(dest))
	}
	dir, err := os.MkdirTemp(filepath.Dir(dest), ".hangar-replaced-")
	if err != nil {
		return err
	}
	defer os.Remove(dir) // only while empty
	if err := os.MkdirAll(p.replacements(), 0700); err != nil {
		return err
	}
	record := filepath.Join(p.replacements(), filepath.Base(dir))
	if err := os.WriteFile(record+".tmp", []byte(dest), 0600); err != nil {
		return err
	}
	if err := os.Rename(record+".tmp", record); err != nil {
		return err
	}
	old := filepath.Join(dir, "copy")
	if err := os.Rename(dest, old); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("couldn't move %s. Close any files open there and try again: %w", p.Show(dest), err)
		}
		return err
	}
	if !backup.Matches(old) {
		err = fmt.Errorf("%s changed after it was backed up. Look at it again, then decide", p.Show(dest))
	} else {
		// Creating a link won't overwrite a save that took the old name.
		err = symlink(source, dest)
	}
	if err != nil {
		if _, stat := os.Lstat(dest); errors.Is(stat, fs.ErrNotExist) {
			return errors.Join(err, os.Rename(old, dest))
		}
	}
	return err
}

// SettleReplacements archives any late save under the tool's original path.
// An unchanged copy reuses its backup. On error both the file and record stay.
func (p Placer) SettleReplacements() error {
	records, err := os.ReadDir(p.replacements())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range records {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		record := filepath.Join(p.replacements(), entry.Name())
		data, err := ReadRegularFile(record)
		if err != nil {
			return err
		}
		dest := string(data)
		if !filepath.IsAbs(dest) || !strings.HasPrefix(entry.Name(), ".hangar-replaced-") {
			return fmt.Errorf("check the unexpected replacement record at %s", record)
		}
		dir := filepath.Join(filepath.Dir(dest), entry.Name())
		info, err := os.Lstat(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if info != nil && (!info.IsDir() || isLink(info)) {
			return fmt.Errorf("check the unexpected replacement folder at %s", dir)
		}
		old := filepath.Join(dir, "copy")
		if _, err := os.Lstat(old); err == nil {
			saved, err := p.SaveEdit(old, p.backupName(dest), nil)
			if err != nil {
				return err
			}
			if !saved.Matches(old) {
				return fmt.Errorf("%s changed during backup. Run hangar sync to try again", p.Show(dest))
			}
			if err := os.RemoveAll(old); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Remove(record); err != nil {
			return err
		}
	}
	return nil
}
