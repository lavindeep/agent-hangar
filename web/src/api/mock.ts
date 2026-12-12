// A pretend hangar binary, so the dashboard can be built and clicked through without one.
// POSTs change the state held here. Nothing leaves the page.

import { type Api, type Decided, type LibraryFile, planInstructions, unpaired } from "./client";
import type { Change, Diff, DiffFile, HistoryEntry, Machine, Overview, RuleChange, Skill, Target, Tool } from "./types";
import { isRemoval, parseSelector } from "../lib/words";

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

const LINUXBOX = "m_4k2p9xqa";
const STUDIO = "m_7hd3w0ze";
const GAMING = "m_q81nfy5c";
const THINKPAD = "m_c6t2rm9b";
const WORK_TARGET = `${LINUXBOX}/claude.work`;

const toolTargets: Record<Tool, { name: string; dir: string }> = {
  claude: { name: "Claude Code", dir: "~/.claude" },
  codex: { name: "Codex", dir: "~/.codex" },
  antigravity: { name: "Antigravity", dir: "~/.gemini" },
};

// Reads a link as the engine does: a GitHub or GitLab page address names its own folder,
// and any other address takes the folder after #. The ref is left out.
function readLink(url: string) {
  // Only the first # counts, so a folder can hold one.
  const [address = "", fragment = ""] = url.trim().split(/#(.*)/s);
  if (!address || /\s/.test(address) || !/[:/@]/.test(address)) return null;
  // A page address's ?query, such as GitLab's ?ref_type=heads, isn't part of the folder. The
  // engine reads the path with its escapes decoded, so c%23sharp is c#sharp.
  let [pagePath = ""] = address.split("?");
  try {
    pagePath = decodeURIComponent(pagePath);
  } catch {
    // A broken escape stays as it is.
  }
  // A host name's letter case doesn't matter, and a folder can hold any character.
  pagePath = pagePath.replace(/^[^/]*\/\/[^/]*/, (host) => host.toLowerCase());
  const page =
    /^https?:\/\/(?:[^/@]+@)?(?:www\.)?(github\.com\/[^/]+\/[^/]+?)(?:\.git)?(?:\/(tree|blob)\/[^/]+(?:\/(.*))?)?\/?$/s.exec(pagePath) ??
    /^https?:\/\/([^/]+\/.+?)\/-\/(tree|blob)\/[^/]+(?:\/(.*))?$/s.exec(pagePath);
  const parts = (page?.[3] ?? "").split("/").filter(Boolean);
  const inPage = (page?.[2] === "blob" ? parts.slice(0, -1) : parts).join("/");
  // A page address names its own folder, even the top. "." is the top too.
  const named = page?.[2] ? inPage : fragment;
  const folder: string[] = [];
  for (const part of named.split("/")) {
    if (part === ".." && !folder.pop()) throw new Error(`${named} is outside the repository. Name a folder inside it, like #skills/pdf.`);
    if (part && part !== "." && part !== "..") folder.push(part);
  }
  // A GitHub page's repository is always https://github.com/owner/repo. A GitLab page keeps its
  // scheme. The login before @ isn't shown, as the engine shows a source.
  const pageRepo = page?.[1]?.replace(/^[^/]*@/, "");
  const scheme = pageRepo?.startsWith("github.com/") ? "https" : pagePath.split(":")[0];
  return {
    repo: pageRepo ?? address.replace(/^[a-z+]+:\/\/|^[^@/]+@/, "").replace(/\.git$/, ""),
    url: pageRepo ? `${scheme}://${pageRepo}` : address.replace(/^([a-z+]+:\/\/)[^/]*@/, "$1"),
    path: folder.join("/"),
  };
}

// Instructions, skills and agents are filled in by settle().
const target = (machine: string, tool: Tool): Target => ({
  id: `${machine}/${tool}`,
  tool,
  ...toolTargets[tool],
  standard: true,
  instructions: null,
  skills: [],
  agents: [],
  own: [],
  kept: [],
});

function file(path: string, status: DiffFile["status"], patch: string): DiffFile {
  return { path, status, binary: false, patch: patch.trim(), mode: "" };
}

function addition(path: string, content: string): DiffFile {
  const added = file(path, "added", "");
  if (content.includes("\0")) return { ...added, binary: true };
  if (!content) return added;
  const lines = content.replace(/\n$/, "").split("\n");
  added.patch = `@@ -0,0 +1,${lines.length} @@\n+${lines.join("\n+")}`;
  if (!content.endsWith("\n")) added.patch += "\n\\ No newline at end of file";
  return added;
}

function initialState(now: number) {
  const at = (msAgo: number) => new Date(now - msAgo).toISOString();

  const machines: Machine[] = [
    {
      id: LINUXBOX,
      name: "linuxbox",
      os: "linux",
      self: true,
      seenAt: at(12_000),
      head: "c41f9e2",
      behind: false,
      version: "0.1.0",
      targets: [
        target(LINUXBOX, "claude"),
        target(LINUXBOX, "codex"),
        target(LINUXBOX, "antigravity"),
        {
          ...target(LINUXBOX, "claude"),
          id: WORK_TARGET,
          name: "Claude Code (work)",
          dir: "~/work/.claude",
          standard: false,
        },
      ],
      problems: [],
      kept: [],
      leftAlone: [],
      offered: [],
    },
    {
      id: STUDIO,
      name: "studio-mac",
      os: "darwin",
      self: false,
      seenAt: at(40_000),
      head: "c41f9e2",
      behind: false,
      version: "0.1.0",
      targets: [target(STUDIO, "claude"), target(STUDIO, "codex"), target(STUDIO, "antigravity")],
      problems: [],
      kept: [],
      leftAlone: [],
      offered: [],
    },
    {
      id: GAMING,
      name: "gaming-pc",
      os: "windows",
      self: false,
      seenAt: at(3 * minute),
      head: "8a6d0b7",
      behind: true,
      version: "0.1.0",
      targets: [{ ...target(GAMING, "claude"), own: ["skills/unity"], kept: ["skills/unity"], offerable: ["skills/unity"] }, target(GAMING, "codex")],
      problems: [
        "Close Codex on gaming-pc so Hangar can update its settings. Hangar tries again every minute.",
      ],
      kept: ["skills/unity"],
      leftAlone: ["~/.claude/skills/blender links to ~/dotfiles/skills/blender"],
      offered: [],
    },
    {
      id: THINKPAD,
      name: "old-thinkpad",
      os: "linux",
      self: false,
      seenAt: at(4 * day + 5 * hour),
      head: "2e7b310",
      behind: true,
      version: "0.1.0-dev",
      targets: [target(THINKPAD, "claude"), target(THINKPAD, "codex")],
      problems: [],
      kept: [],
      leftAlone: [],
      offered: [],
    },
  ];

  const everyMachine = machines.map((machine) => machine.id);
  const passes = (name: Change["checks"][number]["name"], detail: string) => ({ name, ok: true, detail });
  const fails = (name: Change["checks"][number]["name"], detail: string) => ({ name, ok: false, detail });

  const changes: Change[] = [
    {
      id: `${LINUXBOX}:skills/review`,
      machine: LINUXBOX,
      item: "skills/review",
      kind: "skill",
      name: "review",
      origin: "edit",
      inLibrary: true,
      files: [
        { path: "SKILL.md", status: "modified" },
        { path: "checklist.md", status: "modified" },
        { path: "scripts/changed-files.sh", status: "added" },
      ],
      since: at(2 * hour + 10 * minute),
      stale: false,
      held: false,
      checks: [
        passes("secrets", "No keys, tokens or passwords in the 3 changed files."),
        passes("skill-format", "SKILL.md has a name and a description."),
        passes("stale", "The library has no newer version than the one this edit was made to."),
      ],
      liveOn: [`${LINUXBOX}/claude`, `${LINUXBOX}/codex`, `${LINUXBOX}/antigravity`, WORK_TARGET],
      next: [],
      localTargets: [],
      reaches: everyMachine,
      request: null,
      version: "e3b0c44298fc",
    },
    {
      id: `${STUDIO}:instructions/default.md`,
      machine: STUDIO,
      item: "instructions/default.md",
      kind: "instructions",
      name: "default.md",
      origin: "edit",
      inLibrary: true,
      files: [{ path: "default.md", status: "modified" }],
      since: at(5 * hour),
      stale: true,
      held: false,
      checks: [
        passes("secrets", "No keys, tokens or passwords in the file."),
        fails("stale", "The library has a newer version than the one this edit was made to. Accepting replaces it."),
      ],
      liveOn: [`${STUDIO}/claude`, `${STUDIO}/codex`, `${STUDIO}/antigravity`],
      next: [],
      localTargets: [],
      reaches: [LINUXBOX],
      request: null,
      version: "9f86d081884c",
    },
    {
      id: `${STUDIO}:skills/release-notes`,
      machine: STUDIO,
      item: "skills/release-notes",
      kind: "skill",
      name: "release-notes",
      origin: "found",
      inLibrary: false,
      files: [
        { path: "SKILL.md", status: "added" },
        { path: "template.md", status: "added" },
      ],
      since: at(26 * hour),
      stale: false,
      held: false,
      checks: [
        passes("secrets", "No keys, tokens or passwords in the 2 files."),
        passes("skill-format", "SKILL.md has a name and a description."),
      ],
      liveOn: [`${STUDIO}/claude`],
      next: [],
      localTargets: [],
      reaches: everyMachine,
      request: null,
      version: "2c26b46b68ff",
    },
    {
      id: `${THINKPAD}:instructions/default.md`,
      machine: THINKPAD,
      item: "instructions/default.md",
      kind: "instructions",
      name: "default.md",
      origin: "found",
      inLibrary: true,
      files: [{ path: "default.md", status: "modified" }],
      since: at(4 * day + 6 * hour),
      stale: false,
      held: false,
      checks: [passes("secrets", "No keys, tokens or passwords in the file.")],
      liveOn: [`${THINKPAD}/claude`, `${THINKPAD}/codex`],
      next: [],
      localTargets: [],
      reaches: [LINUXBOX],
      request: null,
      version: "fcde2b2edba5",
    },
    {
      id: `${GAMING}:instructions/default.md`,
      machine: GAMING,
      item: "instructions/default.md",
      kind: "instructions",
      name: "default.md",
      origin: "found",
      inLibrary: true,
      files: [{ path: "default.md", status: "modified" }],
      since: at(20 * minute),
      stale: false,
      held: false,
      checks: [passes("secrets", "No keys, tokens or passwords in the file.")],
      liveOn: [`${GAMING}/claude`],
      // Codex on gaming-pc has a different version, which comes back here once this one is decided.
      next: [`${GAMING}/codex`],
      localTargets: [],
      reaches: [LINUXBOX],
      request: null,
      version: "b5bb9d8014a0",
    },
    {
      id: `${LINUXBOX}:skills/homelab`,
      machine: LINUXBOX,
      item: "skills/homelab",
      kind: "skill",
      name: "homelab",
      origin: "found",
      inLibrary: false,
      files: [
        { path: "SKILL.md", status: "added" },
        { path: "scripts/backup.sh", status: "added" },
      ],
      since: at(50 * minute),
      stale: false,
      held: true,
      checks: [
        fails("secrets", "Line 6 of scripts/backup.sh looks like a storage access key. Remove the possible secret on linuxbox before sharing this file."),
        passes("skill-format", "SKILL.md has a name and a description."),
      ],
      liveOn: [`${LINUXBOX}/claude`],
      next: [],
      localTargets: [],
      reaches: everyMachine,
      request: null,
      version: "7d865e959b24",
    },
    {
      id: `${GAMING}:skills/unslop`,
      machine: GAMING,
      item: "skills/unslop",
      kind: "skill",
      name: "unslop",
      origin: "edit",
      inLibrary: true,
      files: [{ path: "SKILL.md", status: "modified" }],
      since: at(7 * hour),
      stale: false,
      held: false,
      checks: [
        passes("secrets", "No keys, tokens or passwords in the file."),
        passes("skill-format", "SKILL.md has a name and a description."),
        passes("stale", "The library has no newer version than the one this edit was made to."),
      ],
      liveOn: [`${GAMING}/claude`, `${GAMING}/codex`],
      next: [],
      localTargets: [],
      reaches: everyMachine,
      request: "discard",
      version: "3fdba35f04dc",
    },
  ];
  // Enough of each kind to try selecting several: studio-mac and gaming-pc joined with files of their
  // own, three machines have a different full-send, and two more edits wait.
  const waits = (machine: string, item: string, origin: Change["origin"], since: number, version: string): Change => {
    const kind = item.startsWith("agents/") ? "agent" : "skill";
    const name = (item.split("/").at(-1) ?? item).replace(/\.md$/, "");
    const status = origin === "edit" ? "modified" : "added";
    return {
      id: `${machine}:${item}`,
      machine,
      item,
      kind,
      name,
      origin,
      inLibrary: origin === "edit",
      files: [{ path: kind === "skill" ? "SKILL.md" : `${name}.md`, status }],
      since: at(since),
      stale: false,
      held: false,
      checks: [passes("secrets", "No keys, tokens or passwords in the file.")],
      liveOn: [`${machine}/claude`],
      next: [],
      localTargets: [],
      reaches: everyMachine,
      request: null,
      version,
    };
  };
  changes.push(
    waits(STUDIO, "skills/full-send", "found", 25 * hour, "5f1d2a9c7b30"),
    waits(STUDIO, "skills/pdf", "found", 25 * hour, "8c4e1b0d6a52"),
    waits(STUDIO, "agents/planner.md", "found", 25 * hour, "1b9f7c3e2d84"),
    waits(GAMING, "skills/full-send", "found", 30 * minute, "c0ffee12ab34"),
    waits(GAMING, "skills/shader-notes", "found", 30 * minute, "4a7d2e9f1c06"),
    waits(LINUXBOX, "skills/full-send", "found", 45 * minute, "9e3b6d1f0a27"),
    waits(GAMING, "skills/writing-prs", "edit", 6 * hour, "6d2c8e4a1f93"),
    {
      ...waits(STUDIO, "skills/diagnosing-bugs", "edit", 3 * hour, "0f5a3c7e9b12"),
      held: true,
      checks: [fails("secrets", "Line 12 of SKILL.md looks like an API token. Remove the possible secret on studio-mac before sharing this file.")],
    },
  );
  // Each tool reads its own copy of what it found. old-thinkpad runs an older version, whose report doesn't list them.
  for (const change of changes.filter((each) => each.origin === "found")) {
    for (const target of machines.flatMap((machine) => machine.targets)) {
      if (change.liveOn.includes(target.id) || change.next.includes(target.id)) target.own?.push(change.item);
    }
  }
  for (const target of machines.find((machine) => machine.id === THINKPAD)?.targets ?? []) target.own = null;

  const history: HistoryEntry[] = [
    {
      commit: "c41f9e2",
      subject: "Set instructions for Claude Code (work) on linuxbox to work.md",
      at: at(hour + 20 * minute),
      by: "you",
      machine: null,
      items: ["hangar.toml"],
      kind: "assign",
      rolledBack: false,
      first: false,
    },
    {
      commit: "8a6d0b7",
      subject: "Accept default.md from linuxbox",
      at: at(3 * hour),
      by: "you",
      machine: LINUXBOX,
      items: ["instructions/default.md"],
      kind: "accept",
      rolledBack: false,
      first: false,
    },
    {
      commit: "5d02c8a",
      subject: "Roll back: Accept writing-prs from studio-mac",
      at: at(day + 2 * hour),
      by: "you",
      machine: null,
      items: ["skills/writing-prs"],
      kind: "rollback",
      rollbackOf: "f3a91d4",
      rolledBack: false,
      first: false,
    },
    {
      commit: "f3a91d4",
      subject: "Accept writing-prs from studio-mac",
      at: at(day + 3 * hour),
      by: "auto mode",
      machine: STUDIO,
      items: ["skills/writing-prs"],
      kind: "accept",
      rolledBack: true,
      first: false,
    },
    {
      commit: "b7e4410",
      subject: "Accept frontend-design from linuxbox",
      at: at(3 * day),
      by: "you",
      machine: LINUXBOX,
      items: ["skills/frontend-design"],
      kind: "accept",
      rolledBack: false,
      first: false,
    },
    {
      commit: "2e7b310",
      subject: "Accept review from old-thinkpad",
      at: at(5 * day),
      by: "you",
      machine: THINKPAD,
      items: ["skills/review"],
      kind: "accept",
      rolledBack: false,
      first: false,
    },
    {
      commit: "91c0aa6",
      subject: "Start the library from linuxbox",
      at: at(16 * day),
      by: "you",
      machine: LINUXBOX,
      items: ["instructions/default.md", "skills/review", "skills/unslop", "skills/writing-prs"],
      kind: "other",
      rolledBack: false,
      first: true,
    },
  ];

  const skill = (name: string, description: string, only: string[] | null = null) => ({
    name,
    description,
    only,
    recipients: [],
    source: null,
  });

  const overview: Overview = {
    self: LINUXBOX,
    repo: "git@github.com:sam/agent-library.git",
    mode: "review",
    head: "c41f9e2",
    checkedAt: at(12_000),
    machines,
    changes,
    history,
    library: {
      instructions: [
        { file: "default.md", bytes: 4312, usedBy: [] },
        { file: "work.md", bytes: 1876, usedBy: [] },
        { file: "windows.md", bytes: 2204, usedBy: [] },
      ],
      skills: [
        skill("review", "Review a diff for bugs before it is committed."),
        skill("writing-prs", "Write a pull request description: what was wrong, what changes, how it was checked."),
        skill("unslop", "Cut the tells of machine writing from any prose."),
        skill("diagnosing-bugs", "A loop for hard bugs: reproduce, narrow down, prove the cause, then fix."),
        {
          ...skill("frontend-design", "Guidance for distinctive, intentional visual design when building a new interface."),
          source: {
            url: "https://github.com/anthropics/skills",
            path: "skills/frontend-design",
            commit: "9c1b7e4",
          },
        },
        skill("client-handbook", "House rules for client work: naming, branches and what never leaves the laptop.", [
          `target:${WORK_TARGET}`,
        ]),
        skill("codex-handoff", "Hand a task to Codex with the context it needs and nothing else.", ["tool:claude"]),
        skill("services", "The services linuxbox hosts, and how to restart, update and check each one.", [
          `machine:${LINUXBOX}`,
        ]),
      ],
      agents: [
        { name: "researcher", only: null, recipients: [] },
        { name: "reviewer", only: ["tool:claude"], recipients: [] },
      ],
      settings: [
        { file: "claude/settings.json", tool: "claude" },
        { file: "codex/config.toml", tool: "codex" },
        { file: "antigravity/settings.json", tool: "antigravity" },
      ],
      assignment: {
        default: "default.md",
        tool: {},
        machine: { [GAMING]: "windows.md" },
        target: { [WORK_TARGET]: "work.md" },
      },
    },
  };

  const changeDiffs: Record<string, Diff> = {
    [`${LINUXBOX}:skills/review`]: {
      files: [
        file(
          "SKILL.md",
          "modified",
          `
@@ -1,9 +1,9 @@
 ---
 name: review
-description: Review a diff for bugs before it is committed.
+description: Review a diff for bugs and risky changes before it is committed.
 ---

 # Review

 Read the whole diff before you comment on any part of it. A comment on line 40 that line 90 already answers wastes the author's time.

@@ -14,8 +14,10 @@ ## What to look for

 - Logic that no test covers.
+- Migrations that cannot be rolled back.
+- New network calls, and what happens when one times out.
 - Error paths that swallow the error.
-- Anything that looks unused.
+- Code that this diff leaves unused.

 ## How to report

@@ -27,4 +29,4 @@ ## How to report
 Put the finding first and the reasoning after it.
-Skip praise.
+Skip praise. Run \`scripts/changed-files.sh\` first so you know how large the diff is.
`,
        ),
        file(
          "checklist.md",
          "modified",
          `
@@ -3,6 +3,7 @@
 - [ ] The tests ran, and you read their output.
 - [ ] Every new branch has a test or a reason not to.
 - [ ] No secret, token or private address is in the diff.
+- [ ] Every migration has a way back.
 - [ ] Names say what the thing is.
-- [ ] Comments are current.
+- [ ] Comments still match the code beside them.
`,
        ),
        file(
          "scripts/changed-files.sh",
          "added",
          `
@@ -0,0 +1,7 @@
+#!/bin/sh
+# Lists the files a branch changes, largest first, so a review can start with the big ones.
+set -eu
+
+base="\${1:-origin/main}"
+git diff --numstat "$base"...HEAD |
+  sort -rn | awk '{ printf "%5d  %s\\n", $1 + $2, $3 }'
`,
        ),
      ],
    },
    [`${STUDIO}:instructions/default.md`]: {
      files: [
        file(
          "default.md",
          "modified",
          `
@@ -6,7 +6,9 @@ ## How I like to work

 - Keep the change small. If a fix needs a refactor, propose the refactor first.
 - No new dependency without asking.
-- Run the tests before you say something works.
+- Run the tests before you say something works, and paste the line that shows they passed.
+- When a test fails for a reason you did not cause, say so and stop. Do not fix it on the side.

 ## Pull requests

`,
        ),
      ],
    },
    [`${STUDIO}:skills/release-notes`]: {
      files: [
        file(
          "SKILL.md",
          "added",
          `
@@ -0,0 +1,14 @@
+---
+name: release-notes
+description: Write release notes from the commits since the last tag. Use when cutting a release.
+---
+
+# Release notes
+
+List what a person who uses the project will notice, in the order they will notice it.
+Leave out refactors, dependency bumps and anything else with no visible effect.
+
+Start from \`template.md\`. One line per change, written as what the user can now do.
+
+Read the commits with \`git log <last tag>..HEAD\`. Read the diff when a commit
+message does not say what changed for the user.
`,
        ),
        file(
          "template.md",
          "added",
          `
@@ -0,0 +1,9 @@
+# <version>
+
+## New
+
+## Fixed
+
+## Changed
+
+Anything that needs action before upgrading goes first, in bold.
`,
        ),
      ],
    },
    [`${GAMING}:instructions/default.md`]: {
      files: [file("default.md", "modified", "@@ -1,3 +1,3 @@\n # Instructions for my agents\n\n-I build small tools and like the simplest thing that works.\n+I build games in Unity.\n")],
    },
    [`${THINKPAD}:instructions/default.md`]: {
      files: [
        file(
          "default.md",
          "modified",
          `
@@ -1,12 +1,8 @@
 # Instructions for my agents

-I build small tools and like the simplest thing that works.
+I build small tools.

 ## How I like to work

-- Keep the change small. If a fix needs a refactor, propose the refactor first.
-- No new dependency without asking.
-- Run the tests before you say something works.
-
-## Pull requests
-
-Open every pull request ready for review.
+- Keep changes small.
+- Ask before adding a dependency.
+- This laptop is slow. Do not start more than one build at a time.
`,
        ),
      ],
    },
    [`${GAMING}:skills/unslop`]: {
      files: [
        file(
          "SKILL.md",
          "modified",
          `
@@ -9,5 +9,6 @@ ## What to cut
 - Openers that restate the question.
 - Closers that offer more help.
 - Three adjectives where one would do.
+- Every dash, always.

 Read the text aloud. Cut what you would not say to a colleague.
`,
        ),
      ],
    },
  };

  // The changes added above get a short diff each.
  for (const change of changes) {
    if (change.held || changeDiffs[change.id]) continue;
    const origin = machines.find((machine) => machine.id === change.machine)?.name;
    changeDiffs[change.id] = {
      files: change.files.map(({ path, status }) =>
        file(path, status, status === "added"
          ? `@@ -0,0 +1,4 @@\n+---\n+name: ${change.name}\n+description: ${change.name} as ${origin} has it.\n+---`
          : `@@ -1,4 +1,4 @@\n ---\n name: ${change.name}\n-description: The library's ${change.name}.\n+description: ${change.name} as ${origin} has it.`),
      ),
    };
  }

  const historyDiffs: Record<string, Diff> = {
    c41f9e2: {
      instructions: { target: `target:${WORK_TARGET}`, before: null, after: "work.md", inherited: "default.md" },
      files: [
        file(
          "hangar.toml",
          "modified",
          `
@@ -4,3 +4,6 @@ default = "default.md"

 [instructions.machine]
 m_q81nfy5c = "windows.md"
+
+[instructions.target]
+"m_4k2p9xqa/claude.work" = "work.md"
`,
        ),
      ],
    },
    "8a6d0b7": {
      files: [
        file(
          "instructions/default.md",
          "modified",
          `
@@ -10,4 +10,5 @@ ## How I like to work

 ## Pull requests

-Open every pull request as a draft.
+Open every pull request ready for review.
+Never open a draft, and never turn one into a draft.
`,
        ),
      ],
    },
    "5d02c8a": {
      files: [
        file(
          "skills/writing-prs/SKILL.md",
          "modified",
          `
@@ -12,5 +12,4 @@ ## The description
 Say what was wrong before you say what changes.
 Give the exact command you ran to check it.
-Close with a short poem about the change.
 Leave out anything the diff already shows.
`,
        ),
      ],
    },
    f3a91d4: {
      files: [
        file(
          "skills/writing-prs/SKILL.md",
          "modified",
          `
@@ -12,4 +12,5 @@ ## The description
 Say what was wrong before you say what changes.
 Give the exact command you ran to check it.
+Close with a short poem about the change.
 Leave out anything the diff already shows.
`,
        ),
      ],
    },
    b7e4410: {
      files: [
        file(
          "skills/frontend-design/SKILL.md",
          "added",
          `
@@ -0,0 +1,8 @@
+---
+name: frontend-design
+description: Guidance for distinctive, intentional visual design when building a new interface.
+---
+
+# Frontend design
+
+Ground every design in its subject before you choose a colour or a typeface.
`,
        ),
        { path: "skills/frontend-design/examples/cover.png", status: "added", binary: true, patch: "", mode: "" },
      ],
    },
    "2e7b310": {
      files: [
        file(
          "skills/review/SKILL.md",
          "modified",
          `
@@ -6,3 +6,4 @@ # Review

 Read the whole diff before you comment on any part of it.
+A comment on line 40 that line 90 already answers wastes the author's time.
`,
        ),
      ],
    },
  };

  return { overview, changeDiffs, historyDiffs };
}

const libraryText: Record<string, string> = {
  "instructions/default.md": `# Instructions for my agents

I build small tools and like the simplest thing that works.

## How I like to work

- Keep the change small. If a fix needs a refactor, propose the refactor first.
- No new dependency without asking.
- Run the tests before you say something works.

## Pull requests

Open every pull request ready for review.
Never open a draft, and never turn one into a draft.
`,
  "skills/review/SKILL.md": `---
name: review
description: Review a diff for bugs before it is committed.
---

# Review

Read the whole diff before you comment on any part of it. A comment on line 40 that line 90 already answers wastes the author's time.

## What to look for

- Logic that no test covers.
- Error paths that swallow the error.
- Anything that looks unused.

## How to report

Put the finding first and the reasoning after it.
Skip praise.
`,
  "settings/claude/settings.json": `{
  "model": "opus",
  "permissions": {
    "allow": ["Bash(git status)", "Bash(git diff:*)"],
    "deny": ["Bash(git push --force:*)"]
  }
}
`,
  "settings/codex/config.toml": `model = "gpt-5-codex"
approval_policy = "on-request"

[sandbox_workspace_write]
network_access = false
`,
};

/** Works out who reads and gets what, the way the real server does from the library. */
function settle(overview: Overview): Overview {
  const { library, machines } = overview;
  const { assignment } = library;
  const everyTarget = machines.flatMap((machine) =>
    machine.targets.map((target) => ({ machine, target })),
  );
  const gets = (only: string[] | null, machine: Machine, target: Target) =>
    !only ||
    only.some((selector) =>
      [`tool:${target.tool}`, `machine:${machine.id}`, `target:${target.id}`].includes(selector),
    );

  for (const { machine, target } of everyTarget) {
    const tool = assignment.tool[target.tool];
    const local = assignment.machine[machine.id];
    target.instructions = assignment.target[target.id] ??
      (local && tool && local !== tool ? null : (local ?? tool ?? assignment.default) || null);
    target.skills = library.skills.filter((skill) => gets(skill.only, machine, target)).map((skill) => skill.name);
    target.agents =
      target.tool === "claude"
        ? library.agents.filter((agent) => gets(agent.only, machine, target)).map((agent) => agent.name)
        : [];
  }
  for (const item of library.skills) {
    item.recipients = everyTarget.filter(({ target }) => target.skills.includes(item.name) && !target.kept.includes(`skills/${item.name}`)).map(({ target }) => target.id);
  }
  for (const item of library.agents) {
    item.recipients = everyTarget.filter(({ target }) => target.agents.includes(item.name) && !target.kept.includes(`agents/${item.name}.md`)).map(({ target }) => target.id);
  }
  for (const instructions of library.instructions) {
    instructions.usedBy = everyTarget
      .filter(({ target }) => target.instructions === instructions.file)
      .map(({ target }) => target.id);
  }
  for (const change of overview.changes) {
    const origin = machines.find((machine) => machine.id === change.machine);
    change.localTargets = change.version.startsWith("deleted:") ? [] : (origin?.targets ?? [])
      .filter((target) => {
        if (change.liveOn.includes(target.id) || target.own?.includes(change.item)) return false;
        switch (change.kind) {
          case "instructions": return target.instructions === change.name;
          case "skill": return !change.inLibrary || target.skills.includes(change.name);
          case "agent": return target.tool === "claude" && (!change.inLibrary || target.agents.includes(change.name));
          case "settings": return change.name === (target.tool === "claude" ? "claude.json" : "codex.toml") && target.tool !== "antigravity";
          case "manifest": return false;
        }
      })
      .map((target) => target.id);
  }
  overview.head = overview.history[0]?.commit ?? overview.head;
  return overview;
}

const commitId = () => Math.random().toString(16).slice(2, 9).padEnd(7, "0");

function reverseDiff(state: Overview, diff: Diff): Diff {
  const files = diff.files.map((file): DiffFile => ({
    ...file,
    status: file.status === "added" ? "deleted" : file.status === "deleted" ? "added" : "modified",
    mode: file.mode === "+x" ? "-x" : file.mode === "-x" ? "+x" : "",
    patch: file.patch.replace(/^@@ -([\d,]+) \+([\d,]+) @@/gm, "@@ -$2 +$1 @@")
      .replace(/^[+-]/gm, (sign) => sign === "+" ? "-" : "+"),
  }));
  if (!diff.instructions) return { files };

  // Reverse just these rules so later assignments to other scopes survive.
  const library = { ...state.library };
  function reverse(rule: RuleChange) {
    const { scope, key } = parseSelector(rule.target) ?? { scope: "default", key: "" };
    const current = scope === "default" ? library.assignment.default :
      Object.entries(library.assignment[scope]).find(([selector]) => selector === key)?.[1];
    if ((current ?? null) !== rule.after) throw new Error("A later change touched this rule. Roll back the later change first.");
    const { planned, targets } = planInstructions({ ...state, library }, { scope, key, file: rule.before });
    library.assignment = planned;
    const target = scope === "target" ? targets.find((row) => row.target.id === key) : undefined;
    const inherited = !rule.before ? target?.file : !rule.after ? target?.target.instructions : undefined;
    return { target: rule.target, before: rule.after, after: rule.before, inherited: inherited ?? undefined };
  }
  const instructions = reverse(diff.instructions);
  const additionalRules = diff.additionalRules?.map(reverse);
  state.library.assignment = library.assignment;
  return { files, instructions, additionalRules };
}

// Demo hunks use illustrative line numbers. Match their context against
// the sample text and keep the rest of the file intact.
function editedSample(text: string, patch: string) {
  const noNewline = "\n\\ No newline at end of file";
  const terminated = !patch.endsWith(noNewline);
  if (!terminated) patch = patch.slice(0, -noNewline.length);
  for (const hunk of patch.split(/^@@ .*$/m).slice(1)) {
    const lines = hunk.replace(/^\n|\n$/g, "").split("\n");
    const side = (skip: string) => lines.filter((line) => !line.startsWith(skip)).map((line) => line.slice(1)).join("\n");
    const before = side("+");
    const after = side("-");
    text = before && text.includes(before) ? text.replace(before, () => after) : after + "\n";
  }
  return terminated ? text : text.replace(/\n$/, "");
}

export function createMockApi({ down = false, paired = true } = {}): Api {
  const { overview: state, changeDiffs, historyDiffs } = initialState(Date.now());
  settle(state);
  const text = new Map(Object.entries(libraryText));
  const previous = new Map<string, Map<string, string | undefined>>();

  // Each deletion keeps its row for Undo, including its source and sharing limits.
  const restoreItem = new Map<string, () => void>();
  function removeItem(item: string) {
    function remove<T>(rows: T[], matches: (row: T) => boolean) {
      const index = rows.findIndex(matches);
      const row = rows[index];
      if (!row) throw new Error("This item is no longer in the library.");
      rows.splice(index, 1);
      return () => {
        if (rows.some(matches)) throw new Error("This item is already in the library.");
        rows.splice(index, 0, row);
      };
    }
    const { skills, agents, instructions, settings } = state.library;
    if (item.startsWith("skills/")) return remove(skills, (skill) => `skills/${skill.name}` === item);
    if (item.startsWith("agents/")) return remove(agents, (agent) => `agents/${agent.name}.md` === item);
    if (item.startsWith("settings/")) return remove(settings, (entry) => `settings/${entry.file}` === item);
    return remove(instructions, (entry) => `instructions/${entry.file}` === item);
  }

  const respond = <T>(build: () => T): Promise<T> =>
    new Promise((resolve, reject) => {
      window.setTimeout(() => {
        try {
          if (down) throw new Error("Agent Hangar isn't answering on this machine.");
          if (!paired) throw new Error(unpaired);
          resolve(structuredClone(build()));
        } catch (cause) {
          reject(cause);
        }
      }, 220);
    });

  const machineName = (id: string) => state.machines.find((machine) => machine.id === id)?.name ?? id;

  const record = (
    entry: Pick<HistoryEntry, "subject" | "kind" | "items"> & Partial<Pick<HistoryEntry, "machine" | "by" | "rollbackOf">>,
    diff: Diff = { files: [] },
    restore?: () => void,
  ) => {
    const commit = commitId();
    if (restore) restoreItem.set(commit, restore);
    if (entry.kind === "accept" || entry.kind === "rollback") {
      const original = entry.rollbackOf ? previous.get(entry.rollbackOf) : undefined;
      const saved = new Map<string, string | undefined>();
      for (const { path, patch, status, binary } of diff.files) {
        if (binary || path === "hangar.toml") continue;
        saved.set(path, text.get(path));
        const next = original?.has(path) ? original.get(path)
          : status === "deleted" ? undefined : editedSample(text.get(path) ?? "", patch);
        if (next === undefined) text.delete(path);
        else text.set(path, next);
      }
      previous.set(commit, saved);
    }
    state.history.unshift({
      commit,
      at: new Date().toISOString(),
      by: "you",
      machine: null,
      rolledBack: false,
      first: false,
      ...entry,
    });
    historyDiffs[commit] = diff;
    for (const machine of state.machines) {
      if (!machine.behind) machine.head = commit;
    }
    return settle(state);
  };

  const take = (decided: Decided[]) =>
    decided.map(({ id, version }) => {
      const change = state.changes.find((each) => each.id === id);
      if (!change) throw new Error("That change is no longer waiting. It was decided somewhere else.");
      if (change.version !== version) {
        throw new Error(`${change.name} was edited again on ${machineName(change.machine)} after you opened it. Read the new diff, then decide.`);
      }
      return change;
    });
  const unkeep = (machine: Machine, items: string[]) => {
    machine.kept = machine.kept.filter((item) => !items.includes(item));
    for (const target of machine.targets) {
      target.kept = target.kept.filter((item) => !items.includes(item));
      target.offerable = target.offerable?.filter((item) => !items.includes(item));
    }
  };

  // Kept changes, so an offer puts the same files and checks back. Others become a plain skill.
  const keptChanges = new Map<string, Change>();
  // A machine runs an offer by putting each kept file back in Changes.
  const reoffer = (machine: Machine, items: string[]) => {
    for (const item of items) {
      const before = keptChanges.get(`${machine.id}:${item}`);
      if (before) {
        state.changes.push({ ...before, since: new Date().toISOString(), version: commitId() });
        continue;
      }
      const name = item.split("/").at(-1) ?? item;
      const id = `${machine.id}:${item}`;
      changeDiffs[id] = {
        files: [file("SKILL.md", "added", `@@ -0,0 +1,3 @@\n+---\n+name: ${name}\n+---`)],
      };
      state.changes.push({
        id,
        machine: machine.id,
        item,
        kind: "skill",
        name,
        origin: "found",
        inLibrary: state.library.skills.some((skill) => skill.name === name),
        files: [{ path: "SKILL.md", status: "added" }],
        since: new Date().toISOString(),
        stale: false,
        held: false,
        checks: [{ name: "secrets", ok: true, detail: "No keys, tokens or passwords in the file." }],
        liveOn: machine.targets.filter((target) => target.own?.includes(item)).map((target) => target.id),
        next: [],
        localTargets: [],
        reaches: state.machines.filter((other) => other.id !== machine.id).map((other) => other.id),
        request: null,
        version: commitId(),
      });
    }
    unkeep(machine, items);
  };

  // A decided change is no longer its tools' own copy, unless it is kept there.
  const drop = (change: Change, keep = false) => {
    state.changes = state.changes.filter((other) => other !== change);
    change.request = null;
    // A copy that waited behind this one comes back as its own change. The engine shows it at that machine's next report.
    const [following, ...rest] = change.next;
    if (following) {
      const since = new Date().toISOString();
      state.changes.push({ ...change, liveOn: [following], next: rest, since, version: commitId() });
    }
    const machine = state.machines.find((each) => each.id === change.machine);
    for (const target of machine?.targets ?? []) {
      if (!change.liveOn.includes(target.id)) continue;
      if (keep) {
        target.kept.push(change.item);
        (target.offerable ??= []).push(change.item);
      } else if (target.own) {
        target.own = target.own.filter((item) => item !== change.item);
      }
    }
    if (keep) machine?.kept.push(change.item);
    if (keep) keptChanges.set(`${change.machine}:${change.item}`, change);
  };

  // A decision about another machine waits until that machine reports.
  const send = (decided: Decided[], request: NonNullable<Change["request"]>) => {
    for (const change of take(decided)) {
      if (change.machine === state.self) drop(change, request === "keep-local");
      else change.request = request;
    }
    return state;
  };

  // An import waits in Changes on this machine until someone accepts it, as in the engine.
  const imported: Record<string, { source: Skill["source"]; bytes: number }> = {};
  const waitHere = (
    { kind, item, name, files, source = null, bytes = 0 }:
      { kind: Change["kind"]; item: string; name: string; files: DiffFile[]; source?: Skill["source"]; bytes?: number },
  ) => {
    const id = `${state.self}:${item}`;
    const { library } = state;
    const accepted =
      kind === "skill" ? library.skills.some((each) => each.name === name)
      : kind === "agent" ? library.agents.some((each) => each.name === name)
      : library.instructions.some((each) => each.file === name);
    if (accepted) throw new Error(`${item} is already in the library. Edit it in place, and the edit will wait here for you.`);
    if (state.changes.some((change) => change.id === id)) throw new Error(`${item} is already waiting for your review on this machine.`);
    imported[id] = { source, bytes };
    changeDiffs[id] = { files };
    const checks: Change["checks"] = [{ name: "secrets", ok: true, detail: "Nothing in it looks like a key or a password." }];
    if (source) {
      checks.push({ name: "import", ok: false, detail: `Imported from ${source.url} at commit ${source.commit}. Someone else wrote it, so it waits for you in auto mode too.` });
    }
    // Instructions need a rule first. Only Claude Code receives subagents.
    const recipients = state.machines.flatMap((machine) => {
      if (machine.self || kind === "instructions") return [];
      const targets = machine.targets.filter((target) => (kind !== "agent" || target.tool === "claude") &&
        !target.own?.includes(item) && !target.blockedItems?.includes(item) &&
        !target.blockedDirs?.includes(kind === "agent" ? "agents" : "skills"));
      return targets.length ? [{ machine: machine.id, targets }] : [];
    });
    state.changes.push({
      id,
      machine: state.self,
      item,
      kind,
      name,
      origin: "edit",
      inLibrary: false,
      files: files.map(({ path, status }) => ({ path, status })),
      since: new Date().toISOString(),
      stale: false,
      held: false,
      checks,
      liveOn: [],
      next: [],
      localTargets: [],
      reaches: recipients.map(({ machine }) => machine),
      receivingTargets: recipients.flatMap(({ targets }) => targets.map(({ id }) => id)),
      request: null,
      version: commitId(),
    });
    return settle(state);
  };

  function updateFoundCopies(item: string, inLibrary: boolean) {
    for (const change of state.changes) {
      if (change.item === item && change.origin === "found") change.inLibrary = inLibrary;
    }
  }

  function addItem(change: Change) {
    if (change.kind === "skill" && !state.library.skills.some((skill) => skill.name === change.name)) {
      state.library.skills.push({
        name: change.name,
        description: `Added from ${machineName(change.machine)}.`,
        only: null,
        recipients: [],
        source: imported[change.id]?.source ?? null,
      });
    }
    if (change.kind === "agent" && !state.library.agents.some((agent) => agent.name === change.name)) {
      state.library.agents.push({ name: change.name, only: null, recipients: [] });
    }
    if (change.kind === "instructions" && !state.library.instructions.some((each) => each.file === change.name)) {
      state.library.instructions.push({ file: change.name, bytes: imported[change.id]?.bytes ?? 0, usedBy: [] });
    }
  }

  const acceptChange = (change: Change, by = "you") => {
    if (change.held) throw new Error(`${change.name} was not uploaded, so there is nothing to accept. Remove the secret on ${machineName(change.machine)} first.`);
    const restore = isRemoval(change) || change.removesSkill ? removeItem(change.item) : undefined;
    if (!restore) addItem(change);
    drop(change);
    updateFoundCopies(change.item, !restore);
    const files = changeDiffs[change.id]?.files ?? [];
    record(
      {
        subject: `Accept ${change.name} from ${machineName(change.machine)}`,
        kind: "accept",
        items: [change.item],
        machine: change.machine,
        by,
      },
      { files: files.map((each) => ({
        ...each,
        path: pathInLibrary(change, each.path),
        status: change.origin === "found" && change.inLibrary && each.status === "added" ? "modified" : each.status,
      })) },
      restore,
    );
  };

  // A skill is a folder. Every other kind is one file.
  const pathInLibrary = ({ kind, item }: Change, path: string) => (kind === "skill" ? `${item}/${path}` : item);

  function acceptSeparate(change: Change) {
    const machine = state.machines.find((m) => m.id === change.machine);
    const first = machine?.targets.find((target) => target.id === change.liveOn[0]);
    if (!first || !machine || change.kind !== "instructions" || change.origin !== "found" || !change.inLibrary) {
      throw new Error("Choose a machine's own instructions file to add it separately.");
    }
    const stem = `${machine.name}-${first.standard ? first.tool : first.name}`.toLowerCase().replace(/[^a-z0-9]+/g, "-");
    let name = `${stem}.md`;
    for (let n = 2; state.library.instructions.some((row) => row.file === name); n++) name = `${stem}-${n}.md`;
    const item = `instructions/${name}`;
    const content = editedSample(text.get(change.item) ?? "", changeDiffs[change.id]?.files[0]?.patch ?? "");
    const rules = state.library.assignment.target;
    const [instructions, ...additionalRules] = change.liveOn.map((id) => {
      const before = rules[id] ?? null;
      rules[id] = name;
      return { target: `target:${id}`, before, after: name };
    });
    state.library.instructions.push({ file: name, bytes: new Blob([content]).size, usedBy: [] });
    drop(change);
    record({ subject: `Add ${item} from ${machine.name}`, kind: "accept", items: [item], machine: machine.id },
      { files: [addition(item, content)], instructions, additionalRules });
  }

  return {
    dashboard: () => respond(() => ({
      libraryDir: "~/.config/agent-hangar/library",
      backup: "~/.config/agent-hangar/backup.zip",
      backedUpAt: new Date(Date.now() - 3600000).toISOString(),
      shared: true,
      devices: [{ name: "iPhone", current: false, paired: new Date(Date.now() - 86400000).toISOString() }],
    })),
    overview: () =>
      respond(() => {
        // Machines that are switched on keep reporting. The one that is off does not.
        for (const machine of state.machines) {
          if (machine.id !== THINKPAD) machine.seenAt = new Date().toISOString();
        }
        return state;
      }),

    changeDiff: ({ id }) => respond(() => changeDiffs[id] ?? { files: [] }),

    accept: (decided) =>
      respond(() => {
        for (const change of take(decided)) acceptChange(change);
        return state;
      }),

    acceptSeparate: (decided) =>
      respond(() => {
        for (const change of take(decided)) acceptSeparate(change);
        return state;
      }),

    discard: (decided) => respond(() => send(decided, "discard")),

    keepLocal: (decided) => respond(() => send(decided, "keep-local")),

    offerAgain: (machine, item) =>
      respond(() => {
        const owner = state.machines.find((each) => each.id === machine);
        // Another machine runs the offer at its next sync, as the real engine does.
        if (owner?.self) reoffer(owner, [item]);
        else if (owner && !owner.offered.includes(item)) owner.offered.push(item);
        return state;
      }),

    historyDiff: (commit) => respond(() => historyDiffs[commit] ?? { files: [] }),

    rollback: (commit, head) =>
      respond(() => {
        if (head !== state.history[0]?.commit) throw new Error("The library changed. Refresh History and review the change again.");
        const entry = state.history.find((each) => each.commit === commit);
        if (!entry) throw new Error("That entry is not in the history any more. Reload the page.");
        const diff = reverseDiff(state, historyDiffs[commit] ?? { files: [] });
        const path = entry.items[0];
        let restore: (() => void) | undefined;
        if (path && /^(skills|agents|instructions|settings)\//.test(path)) {
          const main = path.startsWith("skills/") ? `${path}/SKILL.md` : path;
          const undoDeletion = restoreItem.get(commit);
          const redoDeletion = entry.rollbackOf && restoreItem.has(entry.rollbackOf);
          if (undoDeletion) {
            undoDeletion();
            updateFoundCopies(path, true);
          } else if (redoDeletion || diff.files.some((file) => file.path === main && file.status === "deleted")) {
            restore = removeItem(path);
            updateFoundCopies(path, false);
          }
        }
        for (let item: HistoryEntry | undefined = entry; item; ) {
          item.rolledBack = !item.rolledBack;
          const id: string | undefined = item.rollbackOf;
          item = id ? state.history.find((each) => each.commit === id) : undefined;
        }
        return record({ rollbackOf: commit, subject: `Roll back: ${entry.subject}`, kind: "rollback", items: entry.items }, diff, restore);
      }),

    setMode: (mode) =>
      respond(() => {
        state.mode = mode;
        // Stands in for each switched-on machine accepting its own ready edits at its next check-in.
        if (mode === "auto") {
          const ready = state.changes.filter(
            (change) =>
              change.origin === "edit" &&
              change.machine !== THINKPAD &&
              !change.request &&
              !change.held &&
              !change.stale &&
              change.kind !== "manifest" &&
              change.checks.every((check) => check.ok),
          );
          for (const change of ready) acceptChange(change, "auto mode");
        }
        return state;
      }),

    assignInstructions: (rule) =>
      respond(() => {
        const { scope, key, file: name, head, overrides } = rule;
        if ((head && head !== state.history[0]?.commit) || (!head && overrides)) {
          throw new Error("The library changed. Reopen the rule and review it again.");
        }
        if (scope === "default" && !name) throw new Error("The default needs a file. Choose one.");
        if (scope !== "default" && !key) throw new Error("Choose a tool or machine for this rule.");
        if (scope === "tool" && !Object.hasOwn(toolTargets, key)) throw new Error("Choose a known tool.");
        const choices = Object.values(overrides ?? {});
        for (const file of [...(name ? [name] : []), ...choices]) {
          if (!state.library.instructions.some((each) => each.file === file)) {
            throw new Error(`${file} isn't in the library. Choose another file.`);
          }
        }
        const { planned, targets } = planInstructions(state, rule);
        if (head && targets.some((row) => row.affected && row.file === null)) {
          throw new Error("The tool and machine rules disagree. Choose a file for each tool before saving.");
        }
        const exceptions = targets.filter((row) => row.needsChoice && row.file);
        if (head && choices.length !== exceptions.length) {
          throw new Error("The tools that need a choice changed. Reopen this rule.");
        }
        const { assignment } = state.library;
        const before = scope === "default" ? assignment.default :
          Object.entries(assignment[scope]).find(([selector]) => selector === key)?.[1];
        const target = scope === "target" ? targets.find((row) => row.target.id === key) : undefined;
        const inherited = !before ? target?.before : !name ? target?.file : undefined;
        state.library.assignment = planned;
        let subject = name ? `Change who reads ${name}` : "Remove an instructions exception";
        if (choices.length) subject += choices.length === 1 ? " with one exception" : ` with ${choices.length} exceptions`;
        return record({
          subject,
          kind: "assign",
          items: ["hangar.toml"],
        }, {
          files: [],
          instructions: {
            target: scope === "default" ? scope : `${scope}:${key}`, before: before || null,
            after: name || null, inherited: inherited ?? undefined,
          },
          additionalRules: exceptions.map(({ target, before, file }) => ({
            target: `target:${target.id}`, before: null, after: file, inherited: before ?? undefined,
          })),
        });
      }),

    assignOnly: ({ head, kind, name, only }) =>
      respond(() => {
        if (head !== state.history[0]?.commit) throw new Error("The library changed. Reopen this file and review where it goes.");
        const items = kind === "skill" ? state.library.skills : state.library.agents;
        const item = items.find((each) => each.name === name);
        if (!item) throw new Error(`${name} is not in the library any more.`);
        item.only = only;
        return record({
          subject: only ? `Limit where ${name} goes` : `Send ${name} everywhere`,
          kind: "assign",
          items: [`${kind}s/${name}`],
        });
      }),

    importFiles: async ({ kind, name, files }) => {
      const base = name.replace(/\.md$/, "");
      const fileName = `${base}.md`;
      const additions = await Promise.all(files.map(async ({ path, file }) =>
        addition(kind === "skill" ? path : fileName, await file.text())));
      return respond(() => {
        if (kind === "skill") {
          const invalid = files.find(({ path }) => /[. ](?:\/|$)/.test(path));
          if (invalid) throw new Error(`"${invalid.path}" contains a name Windows can't use. Rename it and import the skill again.`);
          if (!files.some(({ path }) => path === "SKILL.md")) {
            throw new Error("A skill needs a SKILL.md at the top of its folder. Drop the folder that holds it.");
          }
          return waitHere({ kind, item: `skills/${base}`, name: base, files: additions });
        }
        const folder = kind === "agent" ? "agents" : "instructions";
        return waitHere({ kind, item: `${folder}/${fileName}`, name: kind === "agent" ? base : fileName, files: additions, bytes: files[0]?.file.size ?? 0 });
      });
    },

    importLink: (url) =>
      respond(() => {
        const link = readLink(url);
        if (!link) throw new Error("That is not a link to a git repository. Paste the address of a skill's folder, like https://github.com/owner/repo/tree/main/skills/name.");
        const { repo, url: repoURL, path } = link;
        const name = path.split("/").filter(Boolean).at(-1) ?? repo.split("/").at(-1) ?? "skill";
        const updated = waitHere({
          kind: "skill",
          item: `skills/${name}`,
          name,
          files: [addition("SKILL.md", `# ${name}\n`), addition(".hangar-source.json", JSON.stringify(link))],
          source: { url: repoURL, path, commit: commitId() },
        });
        return { ...updated, importedSkill: name };
      }),

    libraryFile: (path) =>
      respond((): LibraryFile => {
        const { skills, agents, instructions, settings } = state.library;
        const found = path === "hangar.toml" ||
          skills.some((skill) => path.startsWith(`skills/${skill.name}/`)) ||
          agents.some((agent) => path === `agents/${agent.name}.md`) ||
          instructions.some((entry) => path === `instructions/${entry.file}`) ||
          settings.some((entry) => path === `settings/${entry.file}`);
        if (!found) throw new Error(`${path} isn't in the library.`);
        if (path.endsWith(".png")) return { path, content: "", binary: true };
        const content =
          text.get(path) ??
          `# ${path.split("/").at(-1)}\n\nThe mock server has no text for ${path}.\nThe real one sends the file as it is in the library.\n`;
        return { path, content, binary: false };
      }),

    sync: () =>
      respond(() => {
        const now = new Date().toISOString();
        state.checkedAt = now;
        // The machines that are switched on catch up; the one that is off stays behind.
        for (const machine of state.machines) {
          if (machine.id === THINKPAD) continue;
          Object.assign(machine, { seenAt: now, head: state.head, behind: false });
          for (const change of state.changes) {
            if (change.machine === machine.id && change.request) drop(change, change.request === "keep-local");
          }
          reoffer(machine, machine.offered);
          machine.offered = [];
        }
        return settle(state);
      }),

    // Any code with eight letters or digits pairs. The page reloads, so the mock drops its setting.
    pair: (code) =>
      new Promise((resolve, reject) => {
        window.setTimeout(() => {
          if (code.replace(/[^a-z0-9]/gi, "").length !== 8) {
            return reject(new Error("That code didn't work. A code works once, for 10 minutes. For a new one, run this at a terminal on the machine: hangar pair"));
          }
          history.replaceState(null, "", location.pathname + location.hash);
          resolve();
        }, 220);
      }),
  };
}
