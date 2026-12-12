package place

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Settings edits the files agent tools rewrite while they run. It sets its own keys and
// leaves the rest, and it reports what it could not do as sentences for the owner.
type Settings struct {
	Placer   Placer
	Changed  []string
	Problems []string
}

func (s *Settings) problem(format string, args ...any) {
	if message := fmt.Sprintf(format, args...); !slices.Contains(s.Problems, message) {
		s.Problems = append(s.Problems, message)
	}
}

func (s *Settings) write(path string, content []byte, existed bool) bool {
	if existed {
		if err := s.Placer.Save(path); err != nil {
			s.problem("couldn't back up %s, so Agent Hangar left it alone: %v.", s.Placer.Show(path), err)
			return false
		}
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.problem("couldn't create %s: %v.", s.Placer.Show(filepath.Dir(path)), err)
		return false
	}
	temporary := path + ".hangar-tmp"
	if err := os.WriteFile(temporary, content, mode); err != nil {
		s.problem("couldn't write %s: %v.", s.Placer.Show(path), err)
		return false
	}
	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)
		s.problem("couldn't write %s: %v.", s.Placer.Show(path), err)
		return false
	}
	s.Changed = append(s.Changed, s.Placer.Show(path))
	return true
}

// read returns a settings file's content and whether it exists. A file that exists but
// can't be read is reported, and ok is false.
func (s *Settings) read(path string) (content []byte, existed, ok bool) {
	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.problem("couldn't read %s, so Agent Hangar left it alone: %v.", s.Placer.Show(path), err)
		return nil, false, false
	}
	return content, err == nil, true
}

// JSON applies edit to the object in a JSON file and writes it back when the edit changed it.
// It reports whether the file now holds the edit.
func (s *Settings) JSON(path string, edit func(root *Object)) bool {
	if IsLink(path) {
		s.problem("%s is a link, so Agent Hangar won't write through it.", s.Placer.Show(path))
		return false
	}
	original, existed, ok := s.read(path)
	if !ok {
		return false
	}
	root := NewObject()
	if existed && len(bytes.TrimSpace(original)) > 0 {
		decoded, err := Decode(original)
		if err != nil {
			s.problem("%s isn't valid JSON, so Agent Hangar left it alone. Fix it by hand.", s.Placer.Show(path))
			return false
		}
		object, isObject := decoded.(*Object)
		if !isObject {
			s.problem("%s isn't a JSON object, so Agent Hangar left it alone.", s.Placer.Show(path))
			return false
		}
		root = object
	}
	before, _ := marshal(root)
	edit(root)
	after, err := marshal(root)
	if err != nil {
		return false
	}
	if bytes.Equal(before, after) {
		return true
	}
	content, err := indent(after)
	if err != nil {
		return false
	}
	return s.write(path, content, existed)
}

// TOMLEntry is one `key = value` under a table. An empty Table means the top of the file.
type TOMLEntry struct {
	Table []string
	Key   string
	Value any
}

func (e TOMLEntry) name() string {
	return strings.Join(append(append([]string(nil), e.Table...), e.Key), ".")
}

// FlattenTOML turns parsed TOML into entries, one per plain value.
func FlattenTOML(data map[string]any) []TOMLEntry {
	var entries []TOMLEntry
	var walk func(table []string, values map[string]any)
	walk = func(table []string, values map[string]any) {
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if nested, isTable := values[key].(map[string]any); isTable {
				walk(append(append([]string(nil), table...), key), nested)
				continue
			}
			entries = append(entries, TOMLEntry{Table: table, Key: key, Value: values[key]})
		}
	}
	walk(nil, data)
	return entries
}

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func tomlPart(part string) string {
	if bareKey.MatchString(part) {
		return part
	}
	quoted, _ := marshal(part)
	return string(quoted)
}

// tomlValue writes a value as it goes after `key = ` on one line. A list that holds tables
// can't be written that way.
func tomlValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		out, _ := marshal(typed) // a JSON string is a TOML basic string, once DEL is escaped
		return strings.ReplaceAll(string(out), "\x7f", `\u007F`), true
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			part, plain := tomlValue(item)
			if !plain {
				return "", false
			}
			parts = append(parts, part)
		}
		return "[" + strings.Join(parts, ", ") + "]", true
	case map[string]any:
		return "", false
	}
	// Numbers, booleans, dates and times, written so 1.0 stays a float.
	out, err := toml.Marshal(map[string]any{"v": value})
	line, found := strings.CutPrefix(strings.TrimSuffix(string(out), "\n"), "v = ")
	if err != nil || !found || strings.Contains(line, "\n") {
		return "", false
	}
	return line, true
}

func sameEntries(a, b []TOMLEntry) bool {
	return slices.EqualFunc(a, b, func(x, y TOMLEntry) bool {
		return slices.Equal(x.Table, y.Table) && x.Key == y.Key && sameTOML(x.Value, y.Value)
	})
}

// sameTOML compares two parsed values as TOML writes them, so 1 and 1.0 differ and nan
// equals nan.
func sameTOML(a, b any) bool {
	switch typedA := a.(type) {
	case []any:
		typedB, isList := b.([]any)
		return isList && slices.EqualFunc(typedA, typedB, sameTOML)
	case map[string]any:
		typedB, isTable := b.(map[string]any)
		if !isTable || len(typedA) != len(typedB) {
			return false
		}
		for key, value := range typedA {
			if other, found := typedB[key]; !found || !sameTOML(value, other) {
				return false
			}
		}
		return true
	}
	textA, plainA := tomlValue(a)
	textB, plainB := tomlValue(b)
	if plainA && plainB {
		return textA == textB
	}
	return reflect.DeepEqual(a, b)
}

// tomlKey reads a dotted key from the start of text, each part bare, "basic" or 'literal',
// and returns its parts and the text after it.
func tomlKey(text string) ([]string, string, bool) {
	var parts []string
	rest := strings.TrimLeft(text, " \t")
	for {
		switch {
		case strings.HasPrefix(rest, `"`):
			end := 1
			for end < len(rest) && rest[end] != '"' {
				if rest[end] == '\\' {
					end++
				}
				end++
			}
			decoded := map[string]string{}
			if end >= len(rest) || toml.Unmarshal([]byte("k = "+rest[:end+1]), &decoded) != nil {
				return nil, "", false
			}
			parts, rest = append(parts, decoded["k"]), rest[end+1:]
		case strings.HasPrefix(rest, "'"):
			end := strings.IndexByte(rest[1:], '\'')
			if end == -1 {
				return nil, "", false
			}
			parts, rest = append(parts, rest[1:end+1]), rest[end+2:]
		default:
			end := 0
			for end < len(rest) && bareKey.MatchString(rest[end:end+1]) {
				end++
			}
			if end == 0 {
				return nil, "", false
			}
			parts, rest = append(parts, rest[:end]), rest[end:]
		}
		rest = strings.TrimLeft(rest, " \t")
		if !strings.HasPrefix(rest, ".") {
			return parts, rest, true
		}
		rest = strings.TrimLeft(rest[1:], " \t")
	}
}

// tomlStatement is one statement in a TOML file's lines: a [table] header, a key and its
// value, which can run over several lines, or a blank or comment line.
type tomlStatement struct {
	start, end int
	header     bool
	table      []string // a header's table; nil for [[table]] and headers this can't read
	key        []string // a key's parts
}

func scanTOML(lines []string) []tomlStatement {
	var out []tomlStatement
	for start := 0; start < len(lines); {
		line := strings.TrimSpace(lines[start])
		statement := tomlStatement{start: start, end: start + 1}
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "["):
			statement.header = true
			if parts, rest, ok := tomlKey(line[1:]); ok && strings.HasPrefix(rest, "]") {
				statement.table = parts
			}
		default:
			if parts, rest, ok := tomlKey(line); ok && strings.HasPrefix(rest, "=") {
				statement.key = parts
				for statement.end < len(lines) && toml.Unmarshal([]byte(strings.Join(lines[start:statement.end], "\n")+"\n"), &map[string]any{}) != nil {
					statement.end++
				}
			}
		}
		out = append(out, statement)
		start = statement.end
	}
	return out
}

// tomlLines splits text at each \n. A line of a file that uses \r\n keeps its \r, so each
// existing ending survives, inside multi-line strings too. eol is "\r" when the first line
// ends in \r\n. A last line with no newline gets eol, because the file will end with one.
func tomlLines(text string) (lines []string, eol string) {
	if first, _, found := strings.Cut(text, "\n"); found && strings.HasSuffix(first, "\r") {
		eol = "\r"
	}
	if strings.TrimSpace(text) == "" {
		return nil, eol
	}
	lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if !strings.HasSuffix(text, "\n") {
		lines[len(lines)-1] += eol
	}
	return lines, eol
}

// setTOML sets `key = value` under [table], adding the table or key when missing. It edits
// text so the owner's comments and layout survive. A key can be found under its [table]
// header or as a dotted key, and its value can run over several lines.
func setTOML(text string, entry TOMLEntry, value string) string {
	lines, eol := tomlLines(text)
	want := append(slices.Clone(entry.Table), entry.Key)
	var table []string
	opaque := false // inside [[table]], or below a header this can't read
	inTable := len(entry.Table) == 0
	found := inTable
	insert, firstHeader := -1, -1
	keyName := tomlPart(entry.Key)
	for _, statement := range scanTOML(lines) {
		if statement.header {
			if firstHeader == -1 {
				firstHeader = statement.start
			}
			table, opaque = statement.table, statement.table == nil
			inTable = !opaque && len(entry.Table) > 0 && slices.Equal(table, entry.Table)
			if inTable {
				found, insert = true, statement.end
			}
			continue
		}
		if statement.key == nil || opaque {
			continue
		}
		path := append(slices.Clone(table), statement.key...)
		if slices.Equal(path, want) {
			first := lines[statement.start]
			_, rest, _ := tomlKey(first)
			key := strings.TrimRight(first[:len(first)-len(rest)], " \t")
			old := slices.Clone(lines[statement.start:statement.end])
			last := strings.TrimSuffix(old[len(old)-1], "\r")
			ending := old[len(old)-1][len(last):]
			old[len(old)-1] = last
			lines = slices.Replace(lines, statement.start, statement.end, key+" = "+value+tomlComment(old)+ending)
			return strings.Join(lines, "\n") + "\n"
		}
		if inTable {
			insert = statement.end
		} else if !found && len(statement.key) > 1 && slices.Equal(path[:len(path)-1], entry.Table) {
			// Dotted keys already define this table. A new header would redefine it.
			found, insert = true, statement.end
			for i := len(statement.key) - 2; i >= 0; i-- {
				keyName = tomlPart(statement.key[i]) + "." + keyName
			}
		}
	}
	line := keyName + " = " + value + eol
	if !found {
		names := make([]string, len(entry.Table))
		for index, part := range entry.Table {
			names[index] = tomlPart(part)
		}
		body := strings.Join(lines, "\n")
		if body != "" {
			body += "\n"
			if strings.TrimSpace(lines[len(lines)-1]) != "" {
				body += eol + "\n"
			}
		}
		return body + "[" + strings.Join(names, ".") + "]" + eol + "\n" + line + "\n"
	}
	if insert == -1 {
		insert = len(lines)
		if firstHeader != -1 {
			insert = firstHeader
		}
		for insert > 0 && strings.TrimSpace(lines[insert-1]) == "" {
			insert--
		}
	}
	lines = slices.Insert(lines, insert, line)
	return strings.Join(lines, "\n") + "\n"
}

// tomlComment returns the comment at the end of a `key = value` statement's last line, with
// the space before it, or "" when there is none.
func tomlComment(statement []string) string {
	last := statement[len(statement)-1]
	head := strings.Join(statement[:len(statement)-1], "\n")
	for at := 0; ; at++ {
		next := strings.IndexByte(last[at:], '#')
		if next == -1 {
			return ""
		}
		at += next
		value := strings.TrimRight(last[:at], " \t")
		candidate := value
		if head != "" {
			candidate = head + "\n" + value
		}
		if toml.Unmarshal([]byte(candidate), &map[string]any{}) == nil {
			return last[len(value):]
		}
	}
}

// dropTOML removes [table] and its keys. Comments after its last key stay, because they
// usually belong to the table below.
func dropTOML(text string, table []string) string {
	lines, _ := tomlLines(text)
	statements := scanTOML(lines)
	for at, statement := range statements {
		if !statement.header || statement.table == nil || !slices.Equal(statement.table, table) {
			continue
		}
		end := len(lines)
		for _, next := range statements[at+1:] {
			if next.header {
				end = next.start
				break
			}
		}
		for end > statement.start+1 {
			if line := strings.TrimSpace(lines[end-1]); line != "" && !strings.HasPrefix(line, "#") {
				break
			}
			end--
		}
		followed := slices.ContainsFunc(lines[end:], func(line string) bool { return strings.TrimSpace(line) != "" })
		rest := slices.Delete(lines, statement.start, end)
		for !followed && len(rest) > 0 && strings.TrimSpace(rest[len(rest)-1]) == "" {
			rest = rest[:len(rest)-1] // the table was last, so the blank lines before it go too
		}
		return strings.Join(rest, "\n") + "\n"
	}
	return text
}

func tomlLookup(data map[string]any, entry TOMLEntry) (any, bool) {
	current := data
	for _, part := range entry.Table {
		next, isTable := current[part].(map[string]any)
		if !isTable {
			return nil, false
		}
		current = next
	}
	value, found := current[entry.Key]
	return value, found
}

// TOMLEdit is a change to a TOML file that applies whole or not at all: tables to remove,
// then entries to set. Name says in a problem what the change is.
type TOMLEdit struct {
	Name string
	Drop [][]string
	Set  []TOMLEntry
}

// TOML makes each edit to a TOML file and writes it once. An edit with a step that would
// break the file, such as a key the owner keeps in an inline table, is reported and left out.
// It returns false when it reported a problem, so a caller can stop even when the problem
// repeats one already reported.
func (s *Settings) TOML(path string, edits ...TOMLEdit) bool {
	if IsLink(path) {
		s.problem("%s is a link, so Agent Hangar won't write through it.", s.Placer.Show(path))
		return false
	}
	original, existed, ok := s.read(path)
	if !ok {
		return false
	}
	// Windows editors can start a file with a byte order mark, which TOML doesn't allow.
	// It is set aside while editing and put back on write.
	body, marked := bytes.CutPrefix(original, []byte("\xef\xbb\xbf"))
	current := map[string]any{}
	if err := toml.Unmarshal(body, &current); err != nil {
		s.problem("%s isn't valid TOML, so Agent Hangar left it alone. Fix it by hand.", s.Placer.Show(path))
		return false
	}
	text := string(body)
	var done []TOMLEntry
	ok = true
	for _, edit := range edits {
		next, after, held, unwritable, failed := editTOML(text, current, done, edit)
		if len(unwritable) > 0 {
			s.problem("Agent Hangar can't write %s in %s, because it holds tables inside a list, so it applied none of %s to %s.",
				strings.Join(unwritable, ", "), edit.Name, edit.Name, s.Placer.Show(path))
		}
		if len(failed) > 0 {
			s.problem("couldn't change %s in %s without breaking it, so Agent Hangar applied none of %s. Check how those keys are written there, then run hangar sync.",
				strings.Join(failed, ", "), s.Placer.Show(path), edit.Name)
		}
		if len(unwritable) > 0 || len(failed) > 0 {
			ok = false
			continue
		}
		text, current, done = next, after, held
	}
	if text != string(body) {
		if marked {
			text = "\xef\xbb\xbf" + text
		}
		ok = s.write(path, []byte(text), existed) && ok
	}
	return ok
}

// editTOML makes one edit to text, whose parsed form is current. Every step is checked by
// parsing the result, and the entries in done, set by earlier edits, must keep their values.
// It returns the keys whose values it can't write and the keys it couldn't change.
func editTOML(text string, current map[string]any, done []TOMLEntry, edit TOMLEdit) (string, map[string]any, []TOMLEntry, []string, []string) {
	var unwritable, failed []string
	holds := func(data map[string]any, entries []TOMLEntry) bool {
		for _, entry := range entries {
			if value, found := tomlLookup(data, entry); !found || !sameTOML(value, entry.Value) {
				return false
			}
		}
		return true
	}
	for _, table := range edit.Drop {
		self := TOMLEntry{Table: table[:len(table)-1], Key: table[len(table)-1]}
		if _, found := tomlLookup(current, self); !found {
			continue
		}
		var rest []TOMLEntry
		for _, entry := range FlattenTOML(current) {
			if len(entry.Table) < len(table) || !slices.Equal(entry.Table[:len(table)], table) {
				rest = append(rest, entry)
			}
		}
		attempt := dropTOML(text, table)
		result := map[string]any{}
		if toml.Unmarshal([]byte(attempt), &result) == nil && sameEntries(FlattenTOML(result), rest) {
			text, current = attempt, result
		} else {
			failed = append(failed, self.name())
		}
	}
	for _, entry := range edit.Set {
		if holds(current, []TOMLEntry{entry}) {
			done = append(done, entry)
			continue
		}
		value, plain := tomlValue(entry.Value)
		if !plain {
			unwritable = append(unwritable, entry.name())
			continue
		}
		attempt := setTOML(text, entry, value)
		result := map[string]any{}
		if toml.Unmarshal([]byte(attempt), &result) == nil && holds(result, append(done, entry)) {
			text, current, done = attempt, result, append(done, entry)
		} else {
			failed = append(failed, entry.name())
		}
	}
	return text, current, done, unwritable, failed
}

// ---------------------------------------------------------------- Agent Hangar's own hooks

// Hook is one command an agent tool runs at an event.
type Hook struct {
	Event   string
	Matcher string
	Command string
	Timeout int
}

// hangarHook matches the whole command Agent Hangar writes: the quoted binary, the hook and
// the tool, and on Windows the wrapper Codex needs. The binary can have any name, and its path
// can hold the characters a POSIX shell needs escaped, such as \" and \$.
var hangarHook = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)+" hook (?:session-start|guard) --tool (?:claude|codex)|& "[^"]+" hook (?:session-start|guard) --tool codex; exit \$LASTEXITCODE)$`)

func isHangarHandler(handler any) bool {
	object, isObject := handler.(*Object)
	if !isObject {
		return false
	}
	command, _ := object.Get("command")
	text, _ := command.(string)
	return hangarHook.MatchString(text)
}

func handlerObject(hook Hook) *Object {
	handler := NewObject()
	handler.Set("type", "command")
	handler.Set("command", hook.Command)
	handler.Set("timeout", hook.Timeout)
	return handler
}

func groupObject(hook Hook) *Object {
	group := NewObject()
	if hook.Matcher != "" {
		group.Set("matcher", hook.Matcher)
	}
	group.Set("hooks", []any{handlerObject(hook)})
	return group
}

// withHooks returns the hooks object with Agent Hangar's groups in it and the position of each.
// Agent Hangar's group is set where it already is, so the trust keys Codex derives from
// positions don't move. A new one goes last. Entries that aren't lists of groups stay as they
// are. It reports false when current is set to something other than an object or null, or an
// event it needs isn't a list.
func withHooks(current any, hooks []Hook) (*Object, map[string]int, bool) {
	out, isObject := current.(*Object)
	if current == nil {
		out = NewObject()
	} else if !isObject {
		return nil, nil, false
	}
	positions := map[string]int{}
	wanted := map[string]Hook{}
	for _, hook := range hooks {
		wanted[hook.Event] = hook
		if value, found := out.Get(hook.Event); found {
			if _, isList := value.([]any); !isList {
				return nil, nil, false
			}
		}
	}
	events := out.Keys()
	for _, hook := range hooks {
		if _, found := out.Get(hook.Event); !found {
			events = append(events, hook.Event)
		}
	}
	for _, event := range events {
		value, found := out.Get(event)
		existing, isList := value.([]any)
		hook, ours := wanted[event]
		if found && !isList {
			continue
		}
		var groups []any
		placed := false
		for _, item := range existing {
			group, isGroup := item.(*Object)
			var handlers []any
			if isGroup {
				raw, _ := group.Get("hooks")
				handlers, _ = raw.([]any)
			}
			var rest []any
			for _, handler := range handlers {
				if !isHangarHandler(handler) {
					rest = append(rest, handler)
				}
			}
			if len(rest) == len(handlers) {
				groups = append(groups, item)
				continue
			}
			if ours && !placed && len(rest) == 0 {
				positions[event] = len(groups)
				groups = append(groups, groupObject(hook))
				placed = true
				continue
			}
			// Claude Code's /hooks can add the owner's hook to the group that holds Agent Hangar's.
			if len(rest) > 0 {
				group.Set("hooks", rest)
				groups = append(groups, group)
			}
		}
		if ours && !placed {
			positions[event] = len(groups)
			groups = append(groups, groupObject(hook))
		}
		if len(groups) > 0 {
			out.Set(event, groups)
		} else if len(existing) > 0 {
			out.Delete(event)
		}
	}
	return out, positions, true
}

func (s *Settings) hooksProblem(path string) {
	s.problem("the hooks in %s aren't laid out as an object of lists, so Agent Hangar didn't add its own. Fix them by hand, then run hangar sync.", s.Placer.Show(path))
}

// Claude sets the library's shared keys, when shared isn't nil, and Agent Hangar's hooks in a
// Claude Code settings.json. Both land in one write, so the backup holds the owner's file.
func (s *Settings) Claude(path string, shared []byte, hooks []Hook) {
	var wanted *Object
	if shared != nil {
		if decoded, err := Decode(shared); err == nil {
			wanted, _ = decoded.(*Object)
		}
		if wanted == nil {
			s.problem("settings/claude.json in the library isn't a JSON object, so Agent Hangar didn't apply it.")
		}
	}
	if wanted == nil && hooks == nil {
		return
	}
	s.JSON(path, func(root *Object) {
		if wanted != nil {
			Merge(root, wanted)
		}
		if hooks != nil {
			current, _ := root.Get("hooks")
			if merged, _, ok := withHooks(current, hooks); ok {
				root.Set("hooks", merged)
			} else {
				s.hooksProblem(path)
			}
		}
	})
}

// RemoveHooks takes Agent Hangar's hooks out of a Claude Code settings.json and leaves the
// owner's. Agent Hangar never writes through a link, so a linked file holds none of its hooks.
func (s *Settings) RemoveHooks(path string) {
	if !realFile(path) {
		return
	}
	s.JSON(path, func(root *Object) {
		current, found := root.Get("hooks")
		if !found {
			return
		}
		if rest, _, ok := withHooks(current, nil); !ok {
			return
		} else if len(rest.Keys()) > 0 {
			root.Set("hooks", rest)
		} else {
			root.Delete("hooks")
		}
	})
}

// RemoveCodexHooks takes Agent Hangar's hooks and their trust records out of Codex's files.
// Codex keys each trust record by the hook's position, so an owner's hook that moves up takes
// its record along. The records change first: until hooks.json changes, the old ones still match.
func (s *Settings) RemoveCodexHooks(hooksPath, configPath string) {
	if !realFile(hooksPath) {
		return
	}
	data, err := os.ReadFile(hooksPath)
	if err != nil {
		s.problem("couldn't read %s: %v.", s.Placer.Show(hooksPath), err)
		return
	}
	moved := map[string]string{}
	var drop [][]string
	decoded, _ := Decode(data)
	root, _ := decoded.(*Object)
	if root != nil {
		current, _ := root.Get("hooks")
		hooks, _ := current.(*Object)
		if hooks != nil {
			for _, event := range hooks.Keys() {
				value, _ := hooks.Get(event)
				groups, _ := value.([]any)
				prefix := hooksPath + ":" + eventLabel(event) + ":"
				kept := 0
				for index, item := range groups {
					var handlers []any
					if group, isGroup := item.(*Object); isGroup {
						raw, _ := group.Get("hooks")
						handlers, _ = raw.([]any)
					}
					ours, theirs := false, 0
					for position, handler := range handlers {
						if isHangarHandler(handler) {
							ours = true
							drop = append(drop, []string{"hooks", "state", fmt.Sprintf("%s%d:%d", prefix, index, position)})
							continue
						}
						moved[fmt.Sprintf("%s%d:%d", prefix, index, position)] = fmt.Sprintf("%s%d:%d", prefix, kept, theirs)
						theirs++
					}
					if !ours || theirs > 0 {
						kept++
					}
				}
			}
		}
	}
	config := map[string]any{}
	if realFile(configPath) {
		original, _, ok := s.read(configPath)
		if !ok {
			return
		}
		if err := toml.Unmarshal(bytes.TrimPrefix(original, []byte("\xef\xbb\xbf")), &config); err != nil {
			s.problem("%s isn't valid TOML, so Agent Hangar left it and %s alone. Fix it by hand, then run hangar uninstall again.", s.Placer.Show(configPath), s.Placer.Show(hooksPath))
			return
		}
		records, _ := tomlLookup(config, TOMLEntry{Table: []string{"hooks"}, Key: "state"})
		state, _ := records.(map[string]any)
		var carried []TOMLEntry
		for _, from := range sortedKeys(moved) {
			record, found := state[from].(map[string]any)
			if to := moved[from]; found && to != from {
				for _, key := range []string{"trusted_hash", "enabled"} {
					if value, set := record[key]; set {
						carried = append(carried, TOMLEntry{Table: []string{"hooks", "state", to}, Key: key, Value: value})
					}
				}
			}
		}
		if !s.TOML(configPath, TOMLEdit{Name: "the trust records for its hooks", Drop: drop, Set: carried}) {
			return
		}
	}
	s.JSON(hooksPath, func(root *Object) {
		current, found := root.Get("hooks")
		if !found {
			return
		}
		if rest, _, ok := withHooks(current, nil); !ok {
			return
		} else if len(rest.Keys()) > 0 {
			root.Set("hooks", rest)
		} else {
			root.Delete("hooks")
		}
	})
}

// RemoveAntigravityHooks takes Agent Hangar's entry out of Antigravity's hooks.json.
func (s *Settings) RemoveAntigravityHooks(path string) {
	if !realFile(path) {
		return
	}
	s.JSON(path, func(root *Object) {
		if current, found := root.Get("hangar"); found && isAntigravityEntry(current) {
			root.Delete("hangar")
		}
	})
}

// antigravityHook matches the whole command AntigravityHooks writes. The quoted path can hold
// the characters a POSIX shell needs escaped, such as \" and \$.
var antigravityHook = regexp.MustCompile(`^(?:call )?"(?:[^"\\]|\\.)+" hook (?:session-start|guard) --tool antigravity \|\| exit 0$`)

// isAntigravityEntry reports whether an entry in Antigravity's hooks.json runs only Agent
// Hangar's hooks. The entry's name, hangar, could also be one the owner chose.
func isAntigravityEntry(entry any) bool {
	var commands []string
	var walk func(value any)
	walk = func(value any) {
		switch typed := value.(type) {
		case *Object:
			for _, key := range typed.Keys() {
				item, _ := typed.Get(key)
				if text, isText := item.(string); key == "command" && isText {
					commands = append(commands, text)
				}
				walk(item)
			}
		case []any:
			for _, item := range typed {
				walk(item)
			}
		}
	}
	walk(entry)
	for _, command := range commands {
		if !antigravityHook.MatchString(command) {
			return false
		}
	}
	return len(commands) > 0
}

func realFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var upperRe = regexp.MustCompile(`([A-Z])`)

// eventLabel turns SessionStart into session_start, the form Codex uses in trust keys.
func eventLabel(event string) string {
	return strings.ToLower(strings.TrimPrefix(upperRe.ReplaceAllString(event, "_$1"), "_"))
}

// Codex sets the library's shared keys, when shared isn't nil, in Codex's config.toml. It puts
// Agent Hangar's hooks in hooks.json and records them in config.toml as trusted and switched
// on, because Codex runs only hooks it trusts. config.toml changes in one write, so the backup
// holds the owner's file.
func (s *Settings) Codex(hooksPath, configPath string, shared []byte, hooks []Hook) {
	settings := TOMLEdit{Name: "settings/codex.toml"}
	if shared != nil {
		wanted := map[string]any{}
		if err := toml.Unmarshal(bytes.TrimPrefix(shared, []byte("\xef\xbb\xbf")), &wanted); err != nil {
			s.problem("settings/codex.toml in the library isn't valid TOML, so Agent Hangar didn't apply it.")
		} else {
			settings.Set = FlattenTOML(wanted)
		}
	}
	trust := TOMLEdit{Name: "the trust records for its hooks"}
	if hooks != nil {
		trust.Set = s.codexHooks(hooksPath, hooks)
	}
	if len(settings.Set) > 0 || len(trust.Set) > 0 {
		s.TOML(configPath, settings, trust)
	}
}

// codexHooks puts Agent Hangar's hooks in hooks.json and returns their trust records.
// The trust key and hash mirror hook_key and hook_hash in openai/codex codex-rs/hooks:
// sha256 of canonical JSON for the event, matcher and normalized handler.
func (s *Settings) codexHooks(hooksPath string, hooks []Hook) []TOMLEntry {
	if runtime.GOOS == "windows" {
		// Codex on Windows runs hooks through PowerShell, which needs & to start a program
		// from a quoted path and turns every failing exit code into 1.
		wrapped := make([]Hook, len(hooks))
		for index, hook := range hooks {
			hook.Command = "& " + hook.Command + "; exit $LASTEXITCODE"
			wrapped[index] = hook
		}
		hooks = wrapped
	}
	var positions map[string]int
	laidOut := true
	placed := s.JSON(hooksPath, func(root *Object) {
		current, _ := root.Get("hooks")
		var merged *Object
		if merged, positions, laidOut = withHooks(current, hooks); laidOut {
			root.Set("hooks", merged)
		}
	})
	if !laidOut {
		s.hooksProblem(hooksPath)
	}
	if !placed || !laidOut {
		return nil
	}
	var trust []TOMLEntry
	for _, hook := range hooks {
		label := eventLabel(hook.Event)
		identity := map[string]any{
			"event_name": label,
			"hooks": []any{map[string]any{
				"type": "command", "command": hook.Command, "timeout": max(1, hook.Timeout), "async": false,
			}},
		}
		if hook.Matcher != "" {
			identity["matcher"] = hook.Matcher
		}
		blob, _ := marshal(identity) // map keys come out sorted, with no spaces
		digest := sha256.Sum256(blob)
		table := []string{"hooks", "state", fmt.Sprintf("%s:%s:%d:0", hooksPath, label, positions[hook.Event])}
		trust = append(trust,
			TOMLEntry{Table: table, Key: "trusted_hash", Value: "sha256:" + hex.EncodeToString(digest[:])},
			TOMLEntry{Table: table, Key: "enabled", Value: true},
		)
	}
	return trust
}

// AntigravityHooks sets Agent Hangar's entry in Antigravity's hooks.json. Antigravity blocks the
// tool call when a hook exits non-zero, so each command ends with || exit 0. On Windows it
// runs hooks through cmd /c, which strips the first and last quote from a command that
// starts with one, so the command starts with call there.
func (s *Settings) AntigravityHooks(path string, hooks []Hook) {
	start := ""
	if runtime.GOOS == "windows" {
		start = "call "
	}
	entry := NewObject()
	entry.Set("enabled", true)
	for _, hook := range hooks {
		hook.Command = start + hook.Command + " || exit 0"
		if hook.Event == "PreToolUse" {
			hook.Matcher = "run_command"
			entry.Set(hook.Event, []any{groupObject(hook)})
			continue
		}
		entry.Set(hook.Event, []any{handlerObject(hook)})
	}
	theirs := false
	s.JSON(path, func(root *Object) {
		if current, found := root.Get("hangar"); found && !isAntigravityEntry(current) {
			theirs = true
			return
		}
		root.Set("hangar", entry)
	})
	if theirs {
		s.problem("%s already has an entry named hangar that Agent Hangar didn't write, so Agent Hangar left it alone. Rename that entry, then run hangar sync.", s.Placer.Show(path))
	}
}
