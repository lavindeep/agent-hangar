import type { Change, ItemKind, Machine, OS, Overview, Selector, Target, Tool } from "../api/types";

export interface TargetRef {
  target: Target;
  machine: Machine;
}

/** Lookups from the ids the API uses to the things the owner knows by name. */
export interface Index {
  machines: ReadonlyMap<string, Machine>;
  targets: ReadonlyMap<string, TargetRef>;
}

export const toolNames: Record<Tool, string> = {
  claude: "Claude Code",
  codex: "Codex",
  antigravity: "Antigravity",
};

export const osNames: Record<OS, string> = {
  linux: "Linux",
  darwin: "macOS",
  windows: "Windows",
};

export const kindNames: Record<ItemKind, string> = {
  instructions: "Instructions file",
  skill: "Skill",
  agent: "Subagent",
  settings: "Settings file",
  manifest: "Library setup",
};

const listFormat = new Intl.ListFormat("en-GB", { type: "conjunction" });
const relative = new Intl.RelativeTimeFormat("en", { numeric: "always" });
const narrow = new Intl.RelativeTimeFormat("en", { numeric: "always", style: "narrow" });

export const list = (items: string[]) => listFormat.format(items);

export const plural = (count: number, one: string, many = `${one}s`) =>
  `${count} ${count === 1 ? one : many}`;

/** "4 minutes ago", or "4m ago" where room is short. */
export function ago(iso: string, now: number, short = false): string {
  const seconds = Math.max(0, (now - Date.parse(iso)) / 1000);
  if (seconds < 60) return "just now";
  const format = short ? narrow : relative;
  const words =
    seconds < 3600
      ? format.format(-Math.floor(seconds / 60), "minute")
      : seconds < 86400
        ? format.format(-Math.floor(seconds / 3600), "hour")
        : format.format(-Math.floor(seconds / 86400), "day");
  // A non-breaking space keeps "4 days" together when a narrow line wraps.
  return words.replace(/^(\d+) /, "$1\u00a0");
}

export function bytes(size: number): string {
  return size < 1024 ? `${size} bytes` : `${(size / 1024).toFixed(1)} KB`;
}

export const machineName = (id: string, { machines }: Index) => machines.get(id)?.name ?? id;

export function targetLabel(id: string, { targets }: Index): string {
  const ref = targets.get(id);
  return ref ? `${ref.target.name} on ${ref.machine.name}` : id;
}

/** A machine that stopped reporting this long ago is off or asleep. */
export const staleCheckMs = 10 * 60 * 1000;
const awayAfterMs = 15 * 60 * 1000;

/**
 * Reports are only read at a check, so a machine is judged as of the last one: when this machine
 * can't reach the library, the others aren't away, only unheard. This machine is serving the page.
 */
export const isAway = (machine: Machine, now: number, checkedAt: string | null) =>
  !machine.self && Math.min(now, checkedAt ? Date.parse(checkedAt) : now) - Date.parse(machine.seenAt) > awayAfterMs;

export const stamp = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

// Problems come first, then machines with work waiting. Use the same order in every view.
const byName = new Intl.Collator(undefined, { numeric: true });
const priority = ["problem", "no-tools", "unknown", "away", "review", "updating", "current"] as const;

export function machineReports({ machines, changes, checkedAt, mode }: Overview, now: number) {
  const local = Map.groupBy(changes, (change) => change.machine);
  const stale = !checkedAt || now - Date.parse(checkedAt) > staleCheckMs;
  const reports = machines.map((machine) => {
    const onMachine = local.get(machine.id) ?? [];
    const pending = onMachine.filter((change) => !change.request);
    const sent = onMachine.length - pending.length + machine.offered.length;
    const away = isAway(machine, now, checkedAt);
    const review = mode === "auto" && !away ? pending.filter((change) => !isReady(change)) : pending;
    const waiting = review.length;
    const automatic = pending.length - waiting;
    const status = machine.problems.length ? "problem"
      : stale ? "unknown"
      : away ? "away"
      : !machine.targets.length ? "no-tools"
      : machine.behind || sent || automatic ? "updating"
      : waiting ? "review"
      : "current";
    return { machine, state: { away, waiting, review, sent, automatic, status } } as const;
  });
  return reports.sort((a, b) => priority.indexOf(a.state.status) - priority.indexOf(b.state.status)
    || byName.compare(a.machine.name, b.machine.name));
}

export type Report = ReturnType<typeof machineReports>[number];

export function filterReports(reports: Report[], search: string) {
  const query = search.trim().toLowerCase();
  if (!query) return reports;
  const matches = reports.filter(({ machine }) =>
    [machine.name, osNames[machine.os], ...machine.targets.map((target) => target.name)]
      .some((value) => value.toLowerCase().includes(query)),
  );
  const exact = matches.findIndex(({ machine }) => machine.name.toLowerCase() === query);
  if (exact > 0) matches.unshift(...matches.splice(exact, 1));
  return matches;
}

/**
 * Target ids in the fewest words that are still exact, one entry per line of a table cell:
 * "Every tool on every machine", "Claude Code on every machine", or machine by machine,
 * where a bare machine name means all of its tools. In a sentence, each entry ends at its
 * machine instead, so a list keeps its scope: "Codex on linuxbox and every tool on macbook".
 */
export function places(ids: string[], index: Index, inSentence = false): string[] {
  if (ids.length === 0) return ["Nothing yet"];
  if (ids.length === index.targets.size) return ["Every tool on every machine"];

  const refs = ids.flatMap((id) => index.targets.get(id) ?? []);
  const toolsHere = new Set(refs.map((ref) => ref.target.tool));
  const allOfThoseTools = [...index.targets.values()].filter((ref) => toolsHere.has(ref.target.tool));
  if (refs.length === ids.length && allOfThoseTools.length === ids.length) {
    return [`${list([...toolsHere].map((tool) => toolNames[tool]))} on every machine`];
  }

  const byMachine = [...Map.groupBy(refs, (ref) => ref.machine)].map(([machine, group]) => ({
    machine: machine.name,
    tools: group.length === machine.targets.length ? null : list(group.map((ref) => ref.target.name)),
  }));
  if (!inSentence) return byMachine.map(({ machine, tools }) => (tools ? `${machine}: ${tools}` : machine));
  const mixed = byMachine.some(({ tools }) => tools) && byMachine.some(({ tools }) => !tools);
  return byMachine.map(({ machine, tools }) =>
    tools ? `${tools} on ${machine}` : mixed ? `every tool on ${machine}` : machine,
  );
}

/** places() for a sentence, joined like every other list. */
export const placesInWords = (ids: string[], index: Index) => list(places(ids, index, true));

type Scope = "tool" | "machine" | "target";

export function parseSelector(selector: Selector): { scope: Scope; key: string } | null {
  const [, scope, key] = /^(tool|machine|target):(.+)$/.exec(selector) ?? [];
  return scope && key ? { scope: scope as Scope, key } : null;
}

const isTool = (key: string): key is Tool => key in toolNames;

function selectorLabel(selector: Selector, index: Index): string {
  const parsed = parseSelector(selector);
  if (!parsed) return selector;
  if (parsed.scope === "tool") return isTool(parsed.key) ? toolNames[parsed.key] : parsed.key;
  if (parsed.scope === "machine") return machineName(parsed.key, index);
  return targetLabel(parsed.key, index);
}

export const goesTo = (only: Selector[] | null, index: Index, kind: "skill" | "agent") =>
  only ? list(only.map((selector) => {
    const name = selectorLabel(selector, index);
    if (selector.startsWith("tool:")) return `${name} on all machines`;
    if (selector.startsWith("machine:")) return `${kind === "agent" ? "Claude Code" : "All tools"} on ${name}`;
    return name;
  })) : "Everywhere";

/** An edit that removed the whole item from its machine. */
export const isRemoval = (change: Change) => change.origin === "edit" && change.version.startsWith("deleted:");

/**
 * "Claude Code" for a found instructions file. It goes by the library file it differs from, so the
 * tool that reads it is named too. A second install keeps the name the owner gave it, beside its tool.
 */
export const foundBy = (change: Change, index: Index) => toolsOf(change.liveOn, index);

/** Says which copy a change is about when other tools on its machine hold other versions. */
export function nextSentence(change: Change, index: Index) {
  const others = toolsOf(change.next, index);
  const waits =
    change.next.length > 1 ? "have different versions. They show up" : "has a different version. It shows up";
  const copy = change.liveOn.length > 0 ? `This is the copy in ${foundBy(change, index)}. ` : "";
  return `${copy}${others} ${waits} here once you decide on this one.`;
}

export const toolsOf = (ids: string[], index: Index) =>
  list(
    ids.map((id) => {
      const target = index.targets.get(id)?.target;
      if (!target) return id;
      const tool = toolNames[target.tool];
      if (target.standard) return tool;
      return target.name.includes(tool) ? target.name : `${tool} (${target.name})`;
    }),
  );

/** The file each tool reads its instructions from, inside its folder. */
const instructionFiles: Record<Tool, string> = {
  claude: "CLAUDE.md",
  codex: "AGENTS.md",
  antigravity: "GEMINI.md",
};

/** Tool paths can differ from the item's path in the library. */
export function toolPath(item: string, { dir, tool }: Target) {
  if (!dir) return "";
  const path = item.startsWith("instructions/") ? instructionFiles[tool]
    : item.startsWith("skills/") ? (tool === "antigravity" ? `config/${item}` : item)
    : item.startsWith("agents/") && tool === "claude" ? item : "";
  if (!path) return "";
  const slash = dir.includes("\\") && !dir.includes("/") ? "\\" : "/";
  return [dir.replace(/[\\/]$/, ""), ...path.split("/")].join(slash);
}

export function filesOnDisk(change: Change, index: Index) {
  return list(change.liveOn.map((id) => {
    const target = index.targets.get(id)?.target;
    return target ? toolPath(change.item, target) : "";
  }).filter(Boolean));
}

export const manyRecipients = (change: Change) => change.reaches.filter((id) => id !== change.machine).length > 6;

/** Where a decision sends a file, including machines that are away. */
export function delivery(change: Change, index: Index, full = false) {
  const others = change.reaches.filter((id) => id !== change.machine);
  const machines: string[] = [];
  const tools: string[] = [];
  if (!full && manyRecipients(change)) {
    machines.push(plural(others.length, "other machine"));
  } else {
    const receiving = new Set(change.receivingTargets);
    for (const id of others) {
      const targets = index.machines.get(id)?.targets ?? [];
      const selected = targets.filter((target) => receiving.has(target.id));
      const name = machineName(id, index);
      if (selected.length && selected.length < targets.length) {
        tools.push(`${list(selected.map((target) => target.name))} on ${name}`);
      } else {
        machines.push(name);
      }
    }
  }
  if (change.localTargets.length) {
    const local = change.localTargets.map((id) => index.targets.get(id)?.target.name ?? id);
    tools.push(`${list(local)} on ${machineName(change.machine, index)}`);
  }
  return [list(machines), list(tools)].filter(Boolean).join(", plus ");
}

/**
 * The other machines a change reaches once accepted, split by whether they are reporting now. One
 * that is away gets it when it is next switched on.
 */
export function arrivals(changes: Change[], index: Index, now: number, checkedAt: string | null) {
  const others = [...new Set(changes.flatMap((change) => change.reaches.filter((id) => id !== change.machine)))];
  const gone = (id: string) => {
    const machine = index.machines.get(id);
    return machine !== undefined && isAway(machine, now, checkedAt);
  };
  return {
    awake: others.filter((id) => !gone(id)).map((id) => machineName(id, index)),
    away: others.filter(gone).map((id) => machineName(id, index)),
  };
}

export function offlineUpdate(away: string[], full = false) {
  if (!away.length) return "";
  const names = !full && away.length > 3 ? plural(away.length, "offline machine") : list(away);
  return `${names} ${away.length === 1 ? "updates when it next checks in." : "update when they next check in."}`;
}

/**
 * What a toast says about the other machines after a decision: "macbook and gaming-pc get review
 * within a minute." Names the same machines as the detail did, from the same reaches.
 */
export function arrivalWords(
  changes: Change[],
  what: string,
  index: Index,
  now: number,
  checkedAt: string | null,
  verb: "get" | "leave" = "get",
) {
  const { awake, away } = arrivals(changes, index, now, checkedAt);
  const names = (machines: string[]) => (machines.length > 3 ? plural(machines.length, "other machine") : list(machines));
  const gets = (machines: string[]) => (machines.length === 1 ? "gets" : "get");
  const when = away.length === 1 ? "when it next checks in" : "when they next check in";
  const soon =
    awake.length === 0
      ? ""
      : verb === "get"
        ? `${names(awake)} ${gets(awake)} ${what} within a minute.`
        : `${what} leaves ${names(awake)} within a minute.`;
  if (!away.length) return soon;
  if (soon) return `${soon} ${offlineUpdate(away)}`;
  const action = verb === "get" ? gets(away) : away.length === 1 ? "removes" : "remove";
  return `${names(away)} ${action} ${what} ${when}.`;
}

/**
 * The server's rule for what auto mode accepts: an edit that passes every check, isn't stale and
 * has no discard or keep already sent. Files a machine had of its own always wait for a person.
 */
export const isReady = (change: Change) =>
  change.origin === "edit" &&
  !change.request &&
  !change.held &&
  !change.stale &&
  change.kind !== "manifest" && change.kind !== "settings" &&
  change.checks.every((check) => check.ok);

/** Where a change is live now and where a decision would send it. */
export function whereSentence(
  change: Change,
  index: Index,
  now: number,
  checkedAt: string | null,
): string {
  const origin = machineName(change.machine, index);
  const removal = isRemoval(change);
  const { away } = arrivals([change], index, now, checkedAt);
  const who = delivery(change, index);
  const later = offlineUpdate(away);

  if (change.removesSkill) {
    const from = who ? ` from ${who}` : "";
    return [`Deleting SKILL.md removes the skill${from}. The other files stay in the library.`, later].filter(Boolean).join(" ");
  }
  if (removal && change.kind === "settings") {
    return "Deleting this file from the library leaves its keys in each tool's settings file.";
  }
  if (removal) {
    return who ? [`This also removes it from ${who}.`, later].filter(Boolean).join(" ") : "This removes the file from the library only.";
  }

  if (change.inLibrary && (change.origin === "found" || change.stale)) {
    const version = change.stale ? "the newer library copy" : "the library copy";
    return [`Use ${origin}'s copy to replace ${version}${who ? ` and send it to ${who}` : ""}.`, later].filter(Boolean).join(" ");
  }
  const source = change.liveOn.length ? `On ${withTools(change, index, placesInWords(change.liveOn, index))}.` : "";
  const target = who ? `${change.inLibrary ? "Accepting this edit" : "Adding this file"} sends it to ${who}.` : "No other tool gets it.";
  return [source, target, later].filter(Boolean).join(" ");
}

/** Alternatives to replacing either copy. */
export function choiceWords(change: Change, index: Index) {
  const origin = machineName(change.machine, index);
  const tools = foundBy(change, index) || "the current tools";
  return {
    separate: `Add a library file just for ${tools} on ${origin}.`,
    keep: `Leave this copy with ${tools} and out of the library.`,
  };
}

// "linuxbox in Claude Code and Codex" when everything live is on the machine that made it.
function withTools(change: Change, index: Index, fallback: string): string {
  const refs = change.liveOn.map((id) => index.targets.get(id));
  const onOrigin = refs.every((ref) => ref?.machine.id === change.machine);
  if (!onOrigin) return fallback;
  const names = refs.map((ref) => ref?.target.name ?? "");
  return `${machineName(change.machine, index)} in ${list(names)}`;
}
