// Package manifest reads and writes hangar.toml, the file in the library that says
// which target reads which instructions file and where each skill goes.
package manifest

import (
	"fmt"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/lavindeep/agent-hangar/internal/tools"
)

const (
	File       = "hangar.toml"
	ModeReview = "review"
	ModeAuto   = "auto"
)

type Manifest struct {
	Version      int              `toml:"version"`
	Mode         string           `toml:"mode"`
	Instructions Instructions     `toml:"instructions"`
	Skills       map[string]Limit `toml:"skills,omitempty"`
	Agents       map[string]Limit `toml:"agents,omitempty"`
}

// Instructions names one file under instructions/ per scope. The most specific scope wins.
type Instructions struct {
	Default string            `toml:"default"`
	Tool    map[string]string `toml:"tool,omitempty"`
	Machine map[string]string `toml:"machine,omitempty"`
	Target  map[string]string `toml:"target,omitempty"`
}

// Limit restricts a skill or subagent to the targets that match any selector in Only.
type Limit struct {
	Only []string `toml:"only,omitempty"`
}

// Target is what a selector is matched against.
type Target struct {
	ID      string
	Machine string
	Tool    tools.Tool
}

func New() Manifest {
	return Manifest{Version: 1, Mode: ModeReview}
}

func Parse(data []byte) (Manifest, error) {
	m := New()
	m.Version = 0
	if err := toml.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s isn't valid: %w", File, err)
	}
	if m.Version == 0 {
		return Manifest{}, fmt.Errorf("%s has no version, so Agent Hangar didn't write it", File)
	}
	if m.Version != 1 {
		return Manifest{}, fmt.Errorf("%s has version %d, and this Agent Hangar reads version 1. Update Agent Hangar on this machine", File, m.Version)
	}
	if m.Mode != ModeReview && m.Mode != ModeAuto {
		return Manifest{}, fmt.Errorf("%s has mode %q. It must be %q or %q", File, m.Mode, ModeReview, ModeAuto)
	}
	for kind, limits := range map[string]map[string]Limit{"skill": m.Skills, "subagent": m.Agents} {
		for name, limit := range limits {
			for _, selector := range limit.Only {
				if err := ValidSelector(selector); err != nil {
					return Manifest{}, fmt.Errorf("%s limits %s %q with %w", File, kind, name, err)
				}
			}
		}
	}
	return m, nil
}

func (m Manifest) Encode() []byte {
	data, err := toml.Marshal(m)
	if err != nil {
		panic(err) // every field is a string, a list or a map of them
	}
	return data
}

// ValidSelector accepts "tool:<tool>", "machine:<id>" and "target:<id>".
func ValidSelector(selector string) error {
	scope, value, found := strings.Cut(selector, ":")
	if !found || value == "" {
		return fmt.Errorf("%q, which isn't tool:, machine: or target: followed by a name", selector)
	}
	switch scope {
	case "tool":
		if _, known := tools.For(tools.Tool(value)); !known {
			return fmt.Errorf("%q, which names a tool Agent Hangar doesn't know", selector)
		}
	case "machine", "target":
	default:
		return fmt.Errorf("%q, which isn't tool:, machine: or target: followed by a name", selector)
	}
	return nil
}

// Matches reports whether a skill or subagent limited to only goes to t. No limit means everywhere.
func Matches(only []string, t Target) bool {
	if len(only) == 0 {
		return true
	}
	for _, selector := range only {
		scope, value, _ := strings.Cut(selector, ":")
		switch scope {
		case "tool":
			if value == string(t.Tool) {
				return true
			}
		case "machine":
			if value == t.Machine {
				return true
			}
		case "target":
			if value == t.ID {
				return true
			}
		}
	}
	return false
}

// InstructionsFor returns the file t reads, or "" when none is assigned. A choice for the
// target itself wins. A tool's choice and a machine's choice rank the same, so when both
// exist and differ the owner has to pick one for this target.
func (m Manifest) InstructionsFor(t Target) (string, error) {
	if file := m.Instructions.Target[t.ID]; file != "" {
		return file, nil
	}
	byTool, byMachine := m.Instructions.Tool[string(t.Tool)], m.Instructions.Machine[t.Machine]
	switch {
	case byTool != "" && byMachine != "" && byTool != byMachine:
		return "", fmt.Errorf("its tool is set to %s and its machine is set to %s. On the Library page of the dashboard, add an exception for this tool on the machine that reports it", byTool, byMachine)
	case byTool != "":
		return byTool, nil
	case byMachine != "":
		return byMachine, nil
	}
	return m.Instructions.Default, nil
}

// SetInstructions assigns file at one scope. An empty file clears the assignment.
func (m *Manifest) SetInstructions(scope, key, file string) error {
	set := func(assigned *map[string]string) {
		if file == "" {
			delete(*assigned, key)
			return
		}
		if *assigned == nil {
			*assigned = map[string]string{}
		}
		(*assigned)[key] = file
	}
	switch scope {
	case "default":
		m.Instructions.Default = file
	case "tool":
		if _, known := tools.For(tools.Tool(key)); !known {
			return fmt.Errorf("%q isn't a tool Agent Hangar knows", key)
		}
		set(&m.Instructions.Tool)
	case "machine":
		set(&m.Instructions.Machine)
	case "target":
		set(&m.Instructions.Target)
	default:
		return fmt.Errorf("%q isn't default, tool, machine or target", scope)
	}
	return nil
}

// SetOnly limits a skill or subagent. An empty list sends it everywhere again.
func (m *Manifest) SetOnly(kind, name string, only []string) error {
	for _, selector := range only {
		if err := ValidSelector(selector); err != nil {
			return fmt.Errorf("can't limit %s to %w", name, err)
		}
	}
	var limits *map[string]Limit
	switch kind {
	case "skill":
		limits = &m.Skills
	case "agent":
		limits = &m.Agents
	default:
		return fmt.Errorf("%q isn't skill or agent", kind)
	}
	if len(only) == 0 {
		delete(*limits, name)
		return nil
	}
	if *limits == nil {
		*limits = map[string]Limit{}
	}
	sorted := append([]string(nil), only...)
	sort.Strings(sorted)
	(*limits)[name] = Limit{Only: sorted}
	return nil
}
