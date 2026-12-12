// The JSON the hangar binary serves under /api. internal/api/types.go is the Go side of
// this contract. Change both together.

export type Mode = "review" | "auto";
export type Tool = "claude" | "codex" | "antigravity";
export type OS = "linux" | "darwin" | "windows";
export type ItemKind = "instructions" | "skill" | "agent" | "settings" | "manifest";
export type FileStatus = "added" | "modified" | "deleted";

/** Everything the dashboard shows, from GET /api/overview. */
export interface Overview {
  /** Id of the machine serving this page. */
  self: string;
  /** The private repository that holds the library, without credentials. */
  repo: string;
  mode: Mode;
  /** Short id of the newest accepted commit. */
  head: string;
  /** When this machine last reached the repository. Null before the first sync. */
  checkedAt: string | null;
  machines: Machine[];
  changes: Change[];
  library: Library;
  history: HistoryEntry[];
}

export interface LinkImport extends Overview {
  importedSkill: string;
}

/** Local backup and access details, fetched only while Settings is open. */
export interface Dashboard {
  libraryDir: string;
  backup: string;
  backedUpAt: string | null;
  shared: boolean;
  devices: { name: string; paired: string; current: boolean }[];
}

export interface Machine {
  id: string;
  name: string;
  os: OS;
  self: boolean;
  /** When this machine last reported. A machine that is off or asleep stops reporting. */
  seenAt: string;
  /** Short id of the accepted commit this machine has applied. */
  head: string;
  /** True when the machine has not applied the newest accepted commit yet. */
  behind: boolean;
  version: string;
  targets: Target[];
  /** Things on this machine that need the owner, in plain sentences. */
  problems: string[];
  /** Library paths of files this machine keeps to itself, such as "skills/review". */
  kept: string[];
  /** Files a tool reads through a link to a folder outside Agent Hangar, such as "~/.claude/skills/review links to ~/dotfiles/review". */
  leftAlone: string[];
  /** Kept files awaiting another review at the machine's next sync. */
  offered: string[];
}

/** One agent tool's config folder on one machine. */
export interface Target {
  /** "<machine id>/<tool>" or "<machine id>/<tool>.<slug>" for an extra instance. */
  id: string;
  tool: Tool;
  name: string;
  /** Config folder, shown relative to home, like "~/.claude". */
  dir: string;
  /** False for an extra instance the owner added by folder. */
  standard: boolean;
  /** Instructions file this target reads, a name under instructions/. Null when none is assigned. */
  instructions: string | null;
  skills: string[];
  agents: string[];
  /** Library folders where Hangar can't change any links for this target. */
  blockedDirs?: ("instructions" | "skills" | "agents")[];
  /** Paths where Hangar can't replace the tool's file or link. */
  blockedItems?: string[];
  /**
   * Library paths of the items this target reads a copy of its own of: one that waits for a
   * decision, one kept on this machine, or one that matches the library. Null in a report from an
   * older version.
   */
  own: string[] | null;
  /** The items in own that this machine keeps. */
  kept: string[];
  /** Kept copies that would appear in Changes if the owner asked. */
  offerable?: string[];
}

/** A difference between one machine and the library that waits for a decision. */
export interface Change {
  /** "<machine id>:<item>", like "m_4k2p9xqa:skills/review". */
  id: string;
  machine: string;
  /** Path of the item in the library, like "skills/review" or "instructions/default.md". */
  item: string;
  kind: ItemKind;
  name: string;
  /**
   * "edit": a library item was changed in place on the machine.
   * "found": the machine has its own file that did not come from the library.
   */
  origin: "edit" | "found";
  /** For a found item, whether the library already has something at this path. */
  inLibrary: boolean;
  files: { path: string; status: FileStatus }[];
  /** When the machine first noticed it. */
  since: string;
  /** The library has a newer version than the one this edit was made to. Accepting replaces it, or deletes it for a deletion. */
  stale: boolean;
  /** Not uploaded because it looks like it holds a secret. There is no diff to show. */
  held: boolean;
  checks: Check[];
  /** Target ids that already read this content. An edit is live where it was made. */
  liveOn: string[];
  /**
   * Target ids on the same machine that hold other versions of the item. Each comes back as a
   * change of its own once this one is decided.
   */
  next: string[];
  /** Machine ids that get this content once it is accepted. */
  reaches: string[];
  /** Receiving tools on the machines named in reaches. */
  receivingTargets?: string[];
  /** Accepting the edit removes SKILL.md but keeps the rest of its folder. */
  removesSkill?: boolean;
  /** Other tools on the originating machine that receive the accepted copy. */
  localTargets: string[];
  /** A decision already sent to the machine that it has not carried out yet. */
  request: "discard" | "keep-local" | null;
  /**
   * Identifies the content this change holds right now and the library's copy it is compared
   * with. Send it back with a decision, as `versions: {[id]: version}`, so the decision lands
   * on what the owner looked at. Its first part is "deleted" when the machine removed the item.
   */
  version: string;
  /** Display only. Found copies with the same text can have different exact versions. */
  comparison?: string;
  /** The snapshot left out files that matter for matching local copies. */
  incomplete?: boolean;
  /** An older machine reported files without checking for skipped entries. */
  unverified?: boolean;
  /** Tools where removing the local copy leaves no library copy. */
  unassigned?: string[];
}

interface Check {
  name: "secrets" | "skill-format" | "stale" | "settings" | "settings-format" | "import" | "manifest";
  ok: boolean;
  /** One plain sentence. */
  detail: string;
}

interface Library {
  instructions: InstructionFile[];
  skills: Skill[];
  agents: AgentFile[];
  settings: SettingsFile[];
  assignment: Assignment;
}

/** Which instructions file a target reads. A target entry wins; a tool and a machine that disagree leave the target without a library file. */
interface Assignment {
  default: string;
  tool: Partial<Record<Tool, string>>;
  /** Machine id to file. */
  machine: Record<string, string>;
  /** Target id to file. */
  target: Record<string, string>;
}

interface InstructionFile {
  file: string;
  bytes: number;
  /** Target ids that read this file. */
  usedBy: string[];
}

/**
 * A selector limits where a skill or subagent goes: "tool:claude", "machine:<id>" or
 * "target:<id>". A list means any of them. Null means everywhere.
 */
export type Selector = string;

export interface Skill {
  name: string;
  description: string;
  only: Selector[] | null;
  /** Target ids that have it now. */
  recipients: string[];
  /** Set for a skill imported from someone else's repository, pinned to one commit. */
  source: { url: string; path: string; commit: string } | null;
}

interface AgentFile {
  name: string;
  only: Selector[] | null;
  recipients: string[];
}

interface SettingsFile {
  file: string;
  tool: Tool;
}

export interface HistoryEntry {
  commit: string;
  subject: string;
  at: string;
  /** "you", or "auto mode" for an edit auto mode accepted. */
  by: string;
  /** Machine the change came from, when it came from one. */
  machine: string | null;
  items: string[];
  kind: "accept" | "rollback" | "assign" | "other";
  /** The change this entry undoes, even if a later entry redid it. */
  rollbackOf?: string;
  /** True once a later entry rolled this one back. */
  rolledBack: boolean;
  /** The commit that started the library. It can't be rolled back. */
  first: boolean;
}

/** A null file means there was no explicit rule for this scope. */
export interface RuleChange {
  target: string;
  before: string | null;
  after: string | null;
  /** File inherited on the side without a target rule. Empty means no file. */
  inherited?: string;
}

/** From GET /api/changes/diff and GET /api/history/diff. */
export interface Diff {
  instructions?: RuleChange;
  additionalRules?: RuleChange[];
  files: DiffFile[];
}

export interface DiffFile {
  /** SKILL.md was added to a folder that already contained other files. */
  existingFolder?: boolean;
  path: string;
  status: FileStatus;
  binary: boolean;
  /** Unified diff hunks, starting at the first "@@" line. Empty for a binary file. */
  patch: string;
  /** "+x" when the file becomes executable, "-x" when it stops, or "" for no change. */
  mode: "" | "+x" | "-x";
}

/** Body of a failed request. */
export interface ApiError {
  error: string;
}
