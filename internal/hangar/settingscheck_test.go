package hangar

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestASharedSettingsFileNoMachineCanReadShowsWhy(t *testing.T) {
	w := newWorld(t)
	a := w.library()
	for file, content := range map[string]string{"claude.json": `{"theme": "dark"`, "codex.toml": "model = \n"} {
		write(t, filepath.Join(a.repo.Dir, "settings", file), content)
	}
	a.sync()
	for _, file := range []string{"claude.json", "codex.toml"} {
		change := a.changes()[ChangeID(a.MachineID(), "settings/"+file)]
		var detail string
		for _, check := range change.Checks {
			if check.Name == "settings-format" {
				detail = check.Detail
			}
		}
		if !strings.Contains(detail, "settings/"+file+" isn't") || !strings.Contains(detail, "no machine can apply it") {
			t.Errorf("the settings check should say settings/%s can't be read, got %q", file, detail)
		}
	}
}
