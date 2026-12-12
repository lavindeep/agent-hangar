package hangar

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/place"
)

var windowsDevice = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|COM[0-9¹²³]|LPT[0-9¹²³]) *(\.|$)`)
var windowsInvalid = regexp.MustCompile(`[<>:"\\|?*\x00-\x1f]|[. ]$`)

// importPath reports whether to copy a file. Ignore rules and a source record from
// the skill itself are left out on purpose. An invalid name stops the whole import.
func importPath(rel string) (problem string, copied bool) {
	if strings.EqualFold(rel, sourceFile) {
		return "", false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if place.Ignored(part) || strings.EqualFold(part, ".git") || strings.EqualFold(part, ".gitignore") {
			return "", false
		}
		if windowsDevice.MatchString(part) || windowsInvalid.MatchString(part) || strings.EqualFold(part, "git~1") {
			return fmt.Sprintf("%q contains a name Windows can't use. Rename %q and import the skill again", rel, part), false
		}
	}
	if _, err := filepath.Localize(rel); err != nil {
		return fmt.Sprintf("%q isn't a valid path. Rename it and import the skill again", rel), false
	}
	return "", true
}

type importPart struct{ dir, folded string }

// Use the same case groups as strings.EqualFold, including both lowercase forms of Σ.
func foldImportName(name string) string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, name)
}

// Each file and folder points to the first path that used its name. Docs/one and
// docs/two would merge on a case-insensitive disk.
type importPaths map[importPart]string

func (paths importPaths) add(rel string) (bool, error) {
	if problem, copied := importPath(rel); !copied {
		if problem != "" {
			return false, errors.New(problem)
		}
		return false, nil
	}
	for name := rel; name != ""; {
		dir, base := path.Split(name)
		key := importPart{dir, foldImportName(base)}
		if other, found := paths[key]; found {
			folder := strings.HasPrefix(other, name+"/")
			if name != rel && folder {
				break
			}
			if other == name || folder {
				return false, fmt.Errorf("%q names more than one entry. Rename one of them and import the skill again", name)
			}
			return false, fmt.Errorf("%q and %q use names that differ only in letter case. Rename one of them and import the skill again", rel, other)
		}
		paths[key] = rel
		name = strings.TrimSuffix(dir, "/")
	}
	return true, nil
}

const lfsHash = `sha256:[0-9a-f]{64}[ \t]*\r?\n`

var lfsPointer = regexp.MustCompile(
	`^version https://(?:git-lfs|hawser)\.github\.com/spec/v1[ \t]*\r?\n` +
		`((?:ext-[0-9]-\w[^ \t\r\n]* ` + lfsHash + `)*)` +
		`oid ` + lfsHash + `size ([+-]?[0-9]+)$`)

func checkLFS(rel string, content []byte) error {
	match := lfsPointer.FindSubmatch(bytes.TrimSpace(content))
	if match == nil {
		return nil
	}
	size, err := strconv.ParseInt(string(match[2]), 10, 64)
	if err != nil || size < 0 {
		return nil
	}
	// Each extension has a distinct single-digit priority after "ext-".
	var seen [10]bool
	for ext := range bytes.Lines(match[1]) {
		priority := ext[4] - '0'
		if seen[priority] {
			return nil
		}
		seen[priority] = true
	}
	return fmt.Errorf("%q is a Git LFS pointer. Drop a copy of the skill folder with the actual file in it", rel)
}

func missingSubmodule(rel string) error {
	return fmt.Errorf("%q is a Git submodule. Drop a copy of the skill folder with the submodule's files in it", rel)
}

// A drop has no Git tree. Only the selected root can declare submodules.
func (paths importPaths) checkSubmodules(content []byte) error {
	list, err := (gitx.Repo{}).RunWith(gitx.Cmd{Stdin: content}, "config", "--no-includes", "--file", "-", "-z", "--get-regexp", `^submodule\..*\.path$`)
	if err != nil && gitx.Code(err) != 1 { // 1 means no matching keys.
		return errors.New("couldn't read .gitmodules. Check its submodule paths and drop the folder again")
	}
	for entry := range strings.SplitSeq(list, "\x00") {
		_, value, found := strings.Cut(entry, "\n")
		if !found {
			continue
		}
		name := path.Clean(value)
		dir, base := path.Split(name)
		first := paths[importPart{dir, foldImportName(base)}]
		if !strings.HasPrefix(first, name+"/") {
			return missingSubmodule(name)
		}
	}
	return nil
}
