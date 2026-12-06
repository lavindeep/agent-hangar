package hangar

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/lavindeep/agent-hangar/internal/checks"
	"github.com/lavindeep/agent-hangar/internal/gitx"
	"github.com/lavindeep/agent-hangar/internal/manifest"
	"github.com/lavindeep/agent-hangar/internal/place"
	"github.com/lavindeep/agent-hangar/internal/tools"
)

// sourceFile sits inside an imported skill and records where it came from and which
// commit it was copied at. A copy never updates on its own.
const sourceFile = ".hangar-source.json"

// editManifest commits one change to hangar.toml straight to the library. Only a person
// calls these, from the dashboard or a terminal, so the call is the review.
func (d *Hangar) editManifest(subject string, edit func(m *manifest.Manifest, lib accepted) error) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	err = d.publish(func(base string) (string, error) {
		lib, err := d.accepted(base)
		if err != nil {
			return "", err
		}
		m := lib.Manifest
		if err := edit(&m, lib); err != nil {
			return "", err
		}
		text := message(subject, map[string]string{"Kind": "assign"})
		return d.commitOn(base, text, d.owner(), func(ix *index) error {
			return ix.put(manifest.File, m.Encode(), false)
		})
	})
	if err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

// AssignInstructions sets which instructions file a scope reads. scope is default, tool,
// machine or target, and an empty file clears the assignment.
func (d *Hangar) AssignInstructions(scope, key, file string) error {
	subject := fmt.Sprintf("Set instructions for %s to %s", d.label(scope, key), file)
	switch {
	case scope == "default":
		subject = "Set the default instructions to " + file
	case file == "":
		subject = fmt.Sprintf("Clear the instructions set for %s", d.label(scope, key))
	}
	return d.editManifest(subject, func(m *manifest.Manifest, lib accepted) error {
		if file != "" && !lib.Instructions[file] {
			return fmt.Errorf("instructions/%s isn't in the library", file)
		}
		if scope == "default" && file == "" {
			return errors.New("the default can't be cleared. Pick another file as the default instead")
		}
		return m.SetInstructions(scope, key, file)
	})
}

// AssignOnly limits a skill or subagent to the targets matching any selector. An empty
// list sends it everywhere.
func (d *Hangar) AssignOnly(kind, name string, only []string) error {
	subject := fmt.Sprintf("Send %s everywhere", name)
	if len(only) > 0 {
		labels := make([]string, len(only))
		for i, selector := range only {
			scope, key, _ := strings.Cut(selector, ":")
			labels[i] = d.label(scope, key)
		}
		subject = fmt.Sprintf("Limit %s to %s", name, strings.Join(labels, ", "))
	}
	return d.editManifest(subject, func(m *manifest.Manifest, lib accepted) error {
		known := lib.Skills[name]
		if kind == "agent" {
			known = lib.Agents[name+".md"]
		}
		if !known {
			return fmt.Errorf("%s %s isn't in the library", kind, name)
		}
		return m.SetOnly(kind, name, only)
	})
}

// label names a tool, machine or target the way the owner knows it, for a history subject.
func (d *Hangar) label(scope, key string) string {
	switch scope {
	case "tool":
		if layout, known := tools.For(tools.Tool(key)); known {
			return layout.Label
		}
	case "machine", "target":
		machine, _, _ := strings.Cut(key, "/")
		state, known := d.readState(machine)
		if !known {
			break
		}
		if scope == "machine" {
			return state.Name
		}
		for _, target := range state.Targets {
			if target.ID == key {
				return target.Name + " on " + state.Name
			}
		}
	}
	return key
}

// SetMode switches between review, where a person accepts every change, and auto.
func (d *Hangar) SetMode(mode string) error {
	if mode != manifest.ModeReview && mode != manifest.ModeAuto {
		return fmt.Errorf("%q isn't a mode. Use review or auto", mode)
	}
	return d.editManifest("Switch to "+mode+" mode", func(m *manifest.Manifest, _ accepted) error {
		m.Mode = mode
		return nil
	})
}

// Rollback undoes one accepted commit with a new commit, so later changes to other lines
// and other files stay.
func (d *Hangar) Rollback(commit string) error {
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	err = d.publish(func(base string) (string, error) {
		full := d.rev(commit + "^{commit}")
		if full == "" {
			return "", fmt.Errorf("%s isn't a commit in the library", commit)
		}
		if _, err := d.repo.Run("merge-base", "--is-ancestor", full, base); err != nil {
			return "", fmt.Errorf("%s isn't part of the accepted history", short(full))
		}
		parent := d.rev(full + "^")
		if parent == "" {
			return "", errors.New("the first commit of the library can't be rolled back")
		}
		tree, err := d.repo.Run("merge-tree", "--write-tree", "--merge-base="+full, base, parent)
		if gitx.Code(err) == 1 {
			return "", errors.New("a later change touched the same lines, so this can't be rolled back cleanly. Roll back the later change first")
		}
		if err != nil {
			return "", err
		}
		tree, _, _ = strings.Cut(tree, "\n")
		if tree == d.rev(base+"^{tree}") {
			return "", errors.New("there is nothing left to roll back. A later change already undid it")
		}
		subject, _ := d.repo.Run("log", "-1", "--format=%s", full)
		text := message("Roll back: "+subject, map[string]string{"Kind": "rollback", "Rollback": full})
		return d.commitTree(tree, []string{base}, text, d.owner())
	})
	if err != nil {
		return err
	}
	_, err = d.sync()
	return err
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ImportFiles writes dropped files into this machine's clone as a new library item. It
// then waits like any other change, so the owner sees what it holds before it spreads.
// kind is skill, instructions or agent. files maps a path inside the item to its content.
func (d *Hangar) ImportFiles(kind, name string, files map[string][]byte) error {
	if len(files) == 0 {
		return errors.New("nothing was dropped")
	}
	name = strings.TrimSuffix(strings.TrimSpace(name), ".md")
	if !safeName.MatchString(name) {
		return fmt.Errorf("%q can't be a name. Use letters, digits, dots, dashes and underscores", name)
	}
	release, err := d.lock()
	if err != nil {
		return err
	}
	defer release()
	var item string
	out := map[string][]byte{}
	switch kind {
	case "skill":
		item = "skills/" + name
		// A dropped folder arrives as "name/SKILL.md". Take the folder's own name off.
		prefix := commonFolder(files)
		for rel, content := range files {
			rel = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
			rel = strings.TrimPrefix(rel, prefix)
			if rel == "" || hasIgnoredPart(rel) {
				continue
			}
			out[item+"/"+rel] = content
		}
		if _, has := out[item+"/SKILL.md"]; !has {
			return errors.New("a skill needs a SKILL.md at its top level, and what was dropped has none")
		}
	case "instructions", "agent":
		if len(files) != 1 {
			return fmt.Errorf("drop one Markdown file for %s", kind)
		}
		item = map[string]string{"instructions": "instructions/", "agent": "agents/"}[kind] + name + ".md"
		for _, content := range files {
			out[item] = content
		}
	default:
		return fmt.Errorf("%q isn't skill, instructions or agent", kind)
	}
	if err := d.mustBeNew(item); err != nil {
		return err
	}
	for rel, content := range out {
		full := d.libraryPath(rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			return err
		}
	}
	_, err = d.sync()
	return err
}

func (d *Hangar) mustBeNew(item string) error {
	if d.rev(d.head()+":"+item) != "" {
		return fmt.Errorf("%s is already in the library. Edit it in place, and the edit will wait here for you", item)
	}
	if _, err := os.Lstat(d.libraryPath(item)); err == nil {
		return fmt.Errorf("%s is already waiting for your review on this machine", item)
	}
	// An import writes files. The folder they go in must be the clone's own, not a link
	// that leads out of it.
	parent := filepath.Dir(d.libraryPath(item))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(parent)
	root, rootErr := filepath.EvalSymlinks(d.repo.Dir)
	if err != nil || rootErr != nil || !within(resolved, root) {
		return fmt.Errorf("%s isn't a plain folder inside the library, so nothing was written", parent)
	}
	return nil
}

// commonFolder returns "folder/" when every path starts with the same first folder.
func commonFolder(files map[string][]byte) string {
	first := ""
	for rel := range files {
		rel = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(rel)), "/")
		folder, _, nested := strings.Cut(rel, "/")
		if !nested || (first != "" && folder != first) {
			return ""
		}
		first = folder
	}
	if first == "" {
		return ""
	}
	return first + "/"
}

// ImportLink copies one skill out of someone else's git repository into this machine's
// clone, records the commit it was copied at, and leaves it waiting for review. link is a
// repository address, optionally a GitHub page address that points at a folder in it.
func (d *Hangar) ImportLink(link string) (string, error) {
	repoURL, ref, folder, err := parseLink(link)
	if err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp("", "hangar-import-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	args := []string{"clone", "--quiet", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	if _, err := (gitx.Repo{}).Run(append(args, "--", repoURL, temp)...); err != nil {
		return "", fmt.Errorf("couldn't fetch %s: %w", repoURL, err)
	}
	commit, _ := gitx.Repo{Dir: temp}.Run("rev-parse", "HEAD")
	source := filepath.Join(temp, filepath.FromSlash(folder))
	if !within(source, temp) {
		return "", fmt.Errorf("%q points outside the repository", folder)
	}
	skillFile, err := os.ReadFile(filepath.Join(source, "SKILL.md"))
	if err != nil {
		var inside []string
		matches, _ := filepath.Glob(filepath.Join(source, "*", "SKILL.md"))
		for _, match := range matches {
			inside = append(inside, filepath.Base(filepath.Dir(match)))
		}
		if len(inside) > 0 {
			return "", fmt.Errorf("that folder holds %d skills: %s. Paste a link to one of them", len(inside), strings.Join(inside, ", "))
		}
		return "", errors.New("there is no SKILL.md at that link, so it isn't a skill")
	}
	name := filepath.Base(source)
	if folder == "" || !safeName.MatchString(name) {
		name = checks.Frontmatter(skillFile)["name"]
	}
	if !safeName.MatchString(name) {
		return "", fmt.Errorf("couldn't work out the skill's name from %s", link)
	}
	release, err := d.lock()
	if err != nil {
		return "", err
	}
	defer release()
	item := "skills/" + name
	if err := d.mustBeNew(item); err != nil {
		return "", err
	}
	dest := d.libraryPath(item)
	err = filepath.WalkDir(source, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if place.Ignored(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(source, file)
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(dest, rel), 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil // a link could point anywhere on this machine
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		info, _ := entry.Info()
		mode := os.FileMode(0o644)
		if info != nil && info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		return os.WriteFile(filepath.Join(dest, rel), content, mode)
	})
	if err != nil {
		os.RemoveAll(dest)
		return "", err
	}
	record, _ := json.MarshalIndent(map[string]string{"url": cleanURL(repoURL), "path": folder, "commit": commit}, "", "  ")
	if err := os.WriteFile(filepath.Join(dest, sourceFile), append(record, '\n'), 0o644); err != nil {
		return "", err
	}
	_, err = d.sync()
	return name, err
}

func within(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// parseLink splits a link into a repository address, a branch or tag, and a folder.
// It understands GitHub page addresses like github.com/owner/repo/tree/main/skills/pdf,
// and "address#folder" for any other git host.
func parseLink(link string) (repoURL, ref, folder string, err error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", "", "", errors.New("paste a link to a skill in a git repository")
	}
	if strings.HasPrefix(link, "-") {
		return "", "", "", fmt.Errorf("%q isn't a repository address", link)
	}
	link, folder, _ = strings.Cut(link, "#")
	parsed, parseErr := url.Parse(link)
	if parseErr == nil && parsed.Host == "github.com" {
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) < 2 {
			return "", "", "", fmt.Errorf("%s doesn't name a repository", link)
		}
		repoURL = "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
		if len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
			ref = parts[3]
			rest := parts[4:]
			if parts[2] == "blob" && len(rest) > 0 {
				rest = rest[:len(rest)-1] // a link to SKILL.md itself
			}
			if folder == "" {
				folder = strings.Join(rest, "/")
			}
		}
		return repoURL, ref, strings.Trim(folder, "/"), nil
	}
	return link, "", strings.Trim(folder, "/"), nil
}
