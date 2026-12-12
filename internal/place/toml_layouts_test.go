package place

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTOMLKeepsLineEndingsAndCommentsOfMultiLineValues(t *testing.T) {
	p := placer(t)
	path := write(t, filepath.Join(p.Home, ".codex", "config.toml"),
		"model = \"a\"\r\napproval_policy = \"never\"\r\nroots = [\r\n  \"/tmp\",\r\n] # keep workspace restriction\r\n")
	s := Settings{Placer: p}
	s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("model = \"b\"\nroots = [\"/var\"]\n"), nil)
	want := "model = \"b\"\r\napproval_policy = \"never\"\r\nroots = [\"/var\"] # keep workspace restriction\r\n"
	if got := read(t, path); len(s.Problems) != 0 || got != want {
		t.Fatalf("got %v:\n%q\nwant:\n%q", s.Problems, got, want)
	}
}

func TestTOMLKeepsTheLineEndingsInsideMultiLineStrings(t *testing.T) {
	for name, file := range map[string]string{
		"CRLF":  "notes = \"\"\"\r\none\r\ntwo\"\"\"\r\nmodel = \"a\"\r\n",
		"mixed": "notes = \"\"\"\none\ntwo\"\"\"\r\nmodel = \"a\"\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := placer(t)
			path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), file)
			notes, _, _ := strings.Cut(file, "model")
			s := Settings{Placer: p}
			s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte(notes+"model = \"b\"\n"), nil)
			if got, want := read(t, path), strings.Replace(file, `"a"`, `"b"`, 1); len(s.Problems) != 0 || got != want {
				t.Fatalf("got %v:\n%q\nwant:\n%q", s.Problems, got, want)
			}
		})
	}
}

func TestTOMLAddsLinesWithTheFilesEndings(t *testing.T) {
	for file, want := range map[string]string{
		"x = 1\r\ny = 2": "x = 1\r\ny = 2\r\nz = 3\r\n\r\n[t]\r\nk = 4\r\n",
		"x = 1\r\n":      "x = 1\r\nz = 3\r\n\r\n[t]\r\nk = 4\r\n",
		"\r\n":           "z = 3\r\n[t]\r\nk = 4\r\n",
		"x = 1\r\n\r\n":  "x = 1\r\nz = 3\r\n\r\n[t]\r\nk = 4\r\n",
	} {
		p := placer(t)
		path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), file)
		s := Settings{Placer: p}
		s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("z = 3\n[t]\nk = 4\n"), nil)
		if got := read(t, path); len(s.Problems) != 0 || got != want {
			t.Fatalf("from %q got %v:\n%q\nwant:\n%q", file, s.Problems, got, want)
		}
	}
}

func TestTOMLKeepsAnLFLineInACRLFFile(t *testing.T) {
	for _, file := range []string{"model = \"old\"\r\n# footer\n", "model = \"old\"\r\n\n"} {
		p := placer(t)
		path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), file)
		s := Settings{Placer: p}
		s.Codex(filepath.Join(p.Home, ".codex", "hooks.json"), path, []byte("model = \"new\"\n"), nil)
		if got, want := read(t, path), strings.Replace(file, "old", "new", 1); len(s.Problems) != 0 || got != want {
			t.Fatalf("got %v:\n%q\nwant:\n%q", s.Problems, got, want)
		}
	}
}

func TestRemovingATOMLTableKeepsTheEndingsOfTheRest(t *testing.T) {
	trust := []string{"hooks", "state", "/h/hooks.json:session_start:0:0"}
	for text, want := range map[string]string{
		"[hooks.state.\"/h/hooks.json:session_start:0:0\"]\r\nenabled = true\r\n[projects.x]\r\ntrust_level = \"trusted\"\r\n\n": "[projects.x]\r\ntrust_level = \"trusted\"\r\n\n",
		"model = \"a\"\r\n\r\n[hooks.state.\"/h/hooks.json:session_start:0:0\"]\r\nenabled = true\r\n":                           "model = \"a\"\r\n",
	} {
		if got := dropTOML(text, trust); got != want {
			t.Errorf("from %q got %q, want %q", text, got, want)
		}
	}
}

func TestCodexAddsASettingBesideADottedKey(t *testing.T) {
	for _, header := range []string{"", "[profiles]\n"} {
		p := placer(t)
		prefix := "work."
		if header == "" {
			prefix = "profiles.work."
		}
		local := header + prefix + "model = \"local\" # keep\n"
		path := write(t, filepath.Join(p.Home, ".codex", "config.toml"), local+"[other]\nx = 1\n")
		s := Settings{Placer: p}
		s.Codex("", path, []byte("[profiles.work]\nmodel_reasoning_effort = \"high\"\n"), nil)
		want := local + prefix + "model_reasoning_effort = \"high\"\n[other]\nx = 1\n"
		if got := read(t, path); len(s.Problems) > 0 || got != want {
			t.Errorf("got %q with %v, want %q", got, s.Problems, want)
		}
	}
}
