// Package api holds the JSON the hangar binary serves under /api.
// web/src/api/types.ts is the TypeScript side of this contract. Change both together.
package api

import "time"

type Overview struct {
	Self      string         `json:"self"`
	Repo      string         `json:"repo"`
	Mode      string         `json:"mode"`
	Head      string         `json:"head"`
	CheckedAt *time.Time     `json:"checkedAt"`
	Machines  []Machine      `json:"machines"`
	Changes   []Change       `json:"changes"`
	Library   Library        `json:"library"`
	History   []HistoryEntry `json:"history"`
}

// LinkImport identifies the skill even when a sync finds several new skills at once.
type LinkImport struct {
	Overview
	ImportedSkill string `json:"importedSkill"`
}

type Machine struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	OS       string    `json:"os"`
	Self     bool      `json:"self"`
	SeenAt   time.Time `json:"seenAt"`
	Head     string    `json:"head"`
	Behind   bool      `json:"behind"`
	Version  string    `json:"version"`
	Targets  []Target  `json:"targets"`
	Problems []string  `json:"problems"`
	// Kept lists library paths of files this machine keeps to itself.
	Kept []string `json:"kept"`
	// LeftAlone names files a tool reads through a link to a folder outside Agent Hangar.
	LeftAlone []string `json:"leftAlone"`
	// Offered lists the kept files awaiting another review at the machine's next sync.
	Offered []string `json:"offered"`
}

type Target struct {
	ID           string   `json:"id"`
	Tool         string   `json:"tool"`
	Name         string   `json:"name"`
	Dir          string   `json:"dir"`
	Standard     bool     `json:"standard"`
	Instructions *string  `json:"instructions"`
	Skills       []string `json:"skills"`
	Agents       []string `json:"agents"`
	// BlockedDirs lists library folders where Hangar can't change any links for this target.
	BlockedDirs []string `json:"blockedDirs,omitempty"`
	// BlockedItems lists paths where Hangar can't replace the tool's file or link.
	BlockedItems []string `json:"blockedItems,omitempty"`
	// Own lists library paths of the items this target reads a copy of its own of: one that
	// waits for a decision, one kept on this machine, or one that matches what the library has.
	// Null in a report from an older version. Kept lists those this machine keeps.
	Own  []string `json:"own"`
	Kept []string `json:"kept"`
	// Offerable lists kept copies that would appear in Changes if the owner asked.
	Offerable []string `json:"offerable,omitempty"`
}

type FileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

type Change struct {
	ID        string       `json:"id"`
	Machine   string       `json:"machine"`
	Item      string       `json:"item"`
	Kind      string       `json:"kind"`
	Name      string       `json:"name"`
	Origin    string       `json:"origin"`
	InLibrary bool         `json:"inLibrary"`
	Files     []FileChange `json:"files"`
	Since     time.Time    `json:"since"`
	Stale     bool         `json:"stale"`
	Held      bool         `json:"held"`
	Checks    []Check      `json:"checks"`
	LiveOn    []string     `json:"liveOn"`
	// Next lists the targets on the same machine that hold other versions of the item.
	// Each comes back as a change of its own once this one is decided.
	Next []string `json:"next"`
	// Reaches names other machines and ReceivingTargets names affected tools
	// there. LocalTargets names additional tools on the originating machine.
	Reaches          []string `json:"reaches"`
	ReceivingTargets []string `json:"receivingTargets,omitempty"`
	RemovesSkill     bool     `json:"removesSkill,omitempty"`
	LocalTargets     []string `json:"localTargets"`
	Request          *string  `json:"request"`
	// Version identifies the content this change holds right now and the library's copy it
	// is compared with. Sending it back with a decision makes sure the decision lands on
	// what the owner looked at. Its first part is "deleted" when the machine removed the item.
	Version string `json:"version"`
	// Comparison groups matching local copies for display. Never use it for a decision.
	Comparison string `json:"comparison,omitempty"`
	// Incomplete means the uploaded copy omits files needed to compare local copies.
	Incomplete bool `json:"incomplete,omitempty"`
	// Unverified means an older report could not confirm that the folder was complete.
	Unverified bool `json:"unverified,omitempty"`
	// Unassigned lists tools that would lose their own copy without getting the library's.
	Unassigned []string `json:"unassigned,omitempty"`
}

type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type Library struct {
	Instructions []InstructionFile `json:"instructions"`
	Skills       []Skill           `json:"skills"`
	Agents       []AgentFile       `json:"agents"`
	Settings     []SettingsFile    `json:"settings"`
	Assignment   Assignment        `json:"assignment"`
}

type Assignment struct {
	Default string            `json:"default"`
	Tool    map[string]string `json:"tool"`
	Machine map[string]string `json:"machine"`
	Target  map[string]string `json:"target"`
}

type InstructionFile struct {
	File   string   `json:"file"`
	Bytes  int      `json:"bytes"`
	UsedBy []string `json:"usedBy"`
}

type Source struct {
	URL    string `json:"url"`
	Path   string `json:"path"`
	Commit string `json:"commit"`
}

type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Only        []string `json:"only"`
	Recipients  []string `json:"recipients"`
	Source      *Source  `json:"source"`
}

type AgentFile struct {
	Name       string   `json:"name"`
	Only       []string `json:"only"`
	Recipients []string `json:"recipients"`
}

type SettingsFile struct {
	File string `json:"file"`
	Tool string `json:"tool"`
}

type HistoryEntry struct {
	Commit     string    `json:"commit"`
	Subject    string    `json:"subject"`
	At         time.Time `json:"at"`
	By         string    `json:"by"` // "you", or "auto mode" for an edit auto mode accepted
	Machine    *string   `json:"machine"`
	Items      []string  `json:"items"`
	Kind       string    `json:"kind"`
	RollbackOf string    `json:"rollbackOf,omitempty"`
	RolledBack bool      `json:"rolledBack"`
	// First is the commit that started the library. It can't be rolled back.
	First bool `json:"first"`
}

type Diff struct {
	Instructions    *RuleChange  `json:"instructions,omitempty"`
	AdditionalRules []RuleChange `json:"additionalRules,omitempty"`
	Files           []DiffFile   `json:"files"`
}

// RuleChange describes one explicit rule. A nil file means the rule was absent.
type RuleChange struct {
	Target string  `json:"target"`
	Before *string `json:"before"`
	After  *string `json:"after"`
	// The file a target inherited on the side without an explicit rule. Empty means no file.
	Inherited *string `json:"inherited,omitempty"`
}

type DiffFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Binary bool   `json:"binary"`
	Patch  string `json:"patch"`
	Mode   string `json:"mode"` // "+x" when the file becomes executable, "-x" when it stops, or ""
	// ExistingFolder marks a SKILL.md added to a folder already in the parent commit.
	ExistingFolder bool `json:"existingFolder,omitempty"`
}

type FileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Binary  bool   `json:"binary"`
}

type Error struct {
	Error string `json:"error"`
}

// Self names the machine whose dashboard answers. The command line asks for it to tell this
// machine's dashboard from another program on the port, which the overview takes seconds
// to do on Windows. The dashboard doesn't use it.
type Self struct {
	Self string `json:"self"`
}

// Dashboard describes the serving machine only. It never includes pairing credentials.
type Dashboard struct {
	LibraryDir string         `json:"libraryDir"`
	Backup     string         `json:"backup"`
	BackedUpAt *time.Time     `json:"backedUpAt"`
	Shared     bool           `json:"shared"`
	Devices    []PairedDevice `json:"devices"`
}

type PairedDevice struct {
	Current bool      `json:"current"`
	Name    string    `json:"name"`
	Paired  time.Time `json:"paired"`
}
