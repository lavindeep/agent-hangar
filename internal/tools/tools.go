// Package tools knows where each agent tool keeps its global files.
package tools

import "path/filepath"

type Tool string

const (
	Claude      Tool = "claude"
	Codex       Tool = "codex"
	Antigravity Tool = "antigravity"
)

// Layout is one tool's config folder. Paths are relative to that folder, with forward slashes.
type Layout struct {
	Tool  Tool
	Label string
	// Folder under the home directory for the standard install.
	HomeDir      string
	Instructions string
	Skills       string
	// Empty when the tool has no subagent files.
	Agents string
	// The tool file and its counterpart in the library. Both are empty without shared settings.
	Settings, SharedSettings string
}

var layouts = []Layout{
	{Tool: Claude, Label: "Claude Code", HomeDir: ".claude", Instructions: "CLAUDE.md", Skills: "skills", Agents: "agents", Settings: "settings.json", SharedSettings: "claude.json"},
	{Tool: Codex, Label: "Codex", HomeDir: ".codex", Instructions: "AGENTS.md", Skills: "skills", Settings: "config.toml", SharedSettings: "codex.toml"},
	{Tool: Antigravity, Label: "Antigravity", HomeDir: ".gemini", Instructions: "GEMINI.md", Skills: "config/skills"},
}

func All() []Layout { return layouts }

func For(tool Tool) (Layout, bool) {
	for _, layout := range layouts {
		if layout.Tool == tool {
			return layout, true
		}
	}
	return Layout{}, false
}

func SettingsTool(file string) Tool {
	for _, layout := range layouts {
		if layout.SharedSettings != "" && layout.SharedSettings == file {
			return layout.Tool
		}
	}
	return ""
}

func (l Layout) InstructionsPath(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(l.Instructions))
}

func (l Layout) SkillsPath(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(l.Skills))
}

// AgentsPath is empty for a tool without subagent files.
func (l Layout) AgentsPath(dir string) string {
	if l.Agents == "" {
		return ""
	}
	return filepath.Join(dir, filepath.FromSlash(l.Agents))
}
