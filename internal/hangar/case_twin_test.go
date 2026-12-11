package hangar

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// On a disk that ignores case, the library's Notes and a machine's waiting notes are one
// folder. The waiting notes keeps its files until a person decides on it.

const (
	notesA = "---\nname: Notes\ndescription: alpha notes\n---\n\nAlpha text.\n"
	notesB = "---\nname: notes\ndescription: beta notes\n---\n\nBeta private steps.\n"
)

func foldsCase(t *testing.T) {
	probe := t.TempDir()
	write(t, filepath.Join(probe, "A"), "")
	if _, err := os.Stat(filepath.Join(probe, "a")); err != nil {
		t.Skip("this disk tells names apart by case")
	}
}

// backupHolds reports whether any file in m's backup.zip contains what.
func (m *machine) backupHolds(what string) bool {
	m.t.Helper()
	archive, err := zip.OpenReader(filepath.Join(m.env.Dir, "backup.zip"))
	if err != nil {
		return false
	}
	defer archive.Close()
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			m.t.Fatal(err)
		}
		data, _ := io.ReadAll(reader)
		reader.Close()
		if strings.Contains(string(data), what) {
			return true
		}
	}
	return false
}

func caseTwins(t *testing.T) (a, b *machine) {
	w := newWorld(t)
	a = w.library()
	b = w.machine("beta", map[string]string{".claude/x": "", ".codex/x": ""})
	write(t, filepath.Join(b.Folder(), "skills", "notes", "SKILL.md"), notesB)
	b.sync()
	write(t, filepath.Join(a.Folder(), "skills", "Notes", "SKILL.md"), notesA)
	a.sync()
	a.must(a.Accept([]string{ChangeID(a.MachineID(), "skills/Notes")}, nil))
	return a, b
}

// blocked checks that beta kept its waiting notes, still offers it, and says why it is behind.
func (m *machine) blocked(report Report) {
	m.t.Helper()
	if got, _ := os.ReadFile(filepath.Join(m.Folder(), "skills", "notes", "SKILL.md")); string(got) != notesB {
		m.t.Fatalf("beta's waiting notes was written over: %q", got)
	}
	if change, waiting := m.changes()[ChangeID(m.MachineID(), "skills/notes")]; !waiting || change.Origin != "edit" {
		m.t.Fatalf("beta's notes should still wait, got %+v", m.changes())
	}
	says := func(problems []string) bool {
		return slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "differs only by case") })
	}
	var shown []string
	for _, machine := range m.Overview().Machines {
		if machine.Self {
			shown = machine.Problems
		}
	}
	if !says(report.Problems) || !says(shown) {
		m.t.Fatalf("sync and the dashboard should say why beta is behind, got %v and %v", report.Problems, shown)
	}
	m.mustNotRead("Beta private", ".claude/skills/Notes/SKILL.md", ".codex/skills/Notes/SKILL.md")
}

func TestAWaitingSkillIsNotWrittenOverByOneInAnotherCase(t *testing.T) {
	foldsCase(t)
	for _, by := range []string{"beta", "alpha"} {
		t.Run("discarded on "+by, func(t *testing.T) {
			a, b := caseTwins(t)
			b.blocked(b.sync())
			b.blocked(b.sync())
			id := ChangeID(b.MachineID(), "skills/notes")
			if by == "beta" {
				b.must(b.Discard([]string{id}, nil))
			} else {
				a.must(a.Discard([]string{id}, nil))
				b.sync()
			}
			if !b.backupHolds("Beta private steps.") {
				t.Fatal("discarding beta's notes should save it to backup.zip")
			}
			if report := b.sync(); len(report.Problems) != 0 {
				t.Fatalf("beta should take the library's Notes once its own is discarded, got %v", report.Problems)
			}
			if got := b.read(".claude/skills/Notes/SKILL.md"); got != notesA {
				t.Fatalf("beta should read the library's Notes, got %q", got)
			}
		})
	}
}

func TestARenamedWaitingSkillLetsTheOneInAnotherCaseIn(t *testing.T) {
	foldsCase(t)
	_, b := caseTwins(t)
	b.blocked(b.sync())
	skills := filepath.Join(b.Folder(), "skills")
	b.must(os.Rename(filepath.Join(skills, "notes"), filepath.Join(skills, "my-notes")))
	if report := b.sync(); len(report.Problems) != 0 {
		t.Fatalf("beta should take the library's Notes once its own is renamed, got %v", report.Problems)
	}
	if got := b.read(".claude/skills/Notes/SKILL.md"); got != notesA {
		t.Fatalf("beta should read the library's Notes, got %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(skills, "my-notes", "SKILL.md")); string(got) != notesB {
		t.Fatalf("beta's renamed notes should keep its text, got %q", got)
	}
	if _, waiting := b.changes()[ChangeID(b.MachineID(), "skills/my-notes")]; !waiting {
		t.Fatalf("beta's renamed notes should wait, got %+v", b.changes())
	}
}
