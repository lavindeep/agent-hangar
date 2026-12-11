import type { Change, ItemKind, Machine, OS, Selector, Target, Tool } from "../api/types";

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
const awayAfterMs = 15 * 60 * 1000;

/**
 * Reports are only read at a check, so a machine is judged as of the last one: when this machine
 * can't reach the library, the others aren't away, only unheard. This machine is serving the page.
 */
export const isAway = (machine: Machine, now: number, checkedAt: string | null) =>
  !machine.self && Math.min(now, checkedAt ? Date.parse(checkedAt) : now) - Date.parse(machine.seenAt) > awayAfterMs;

/** One part of a machine's status. A "bad" tone marks a problem. */
interface StatePhrase {
  text: string;
  tone?: "bad";
}

/**
 * What is unusual about a machine, worst first: "1 problem", "reported 4 days ago", "catching up". A
 * machine in step has no phrases; its waiting count is shown on its own. A machine with a problem
 * isn't said to be catching up, since the problem is what holds it back.
 */
export function machineState(machine: Machine, changes: Change[], now: number, checkedAt: string | null) {
  const away = isAway(machine, now, checkedAt);
  // A decision sent to the machine no longer waits for the owner.
  const waiting = changes.filter((change) => change.machine === machine.id && !change.request).length;
  const phrases: StatePhrase[] = [];
  if (machine.problems.length > 0) phrases.push({ text: plural(machine.problems.length, "problem"), tone: "bad" });
  if (away) phrases.push({ text: `reported ${ago(machine.seenAt, now)}` });
  else if (machine.behind && machine.problems.length === 0) phrases.push({ text: "catching up" });
  return { away, waiting, phrases };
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

export const goesTo = (only: Selector[] | null, index: Index) =>
  only ? `Only to ${list(only.map((selector) => selectorLabel(selector, index)))}` : "Everywhere";

/** Whether machines and tools added later get a limited item. Unlimited ones go everywhere. */
export function futureInstalls(only: Selector[] | null, index: Index): string {
  if (!only) return "";
  const labels = (scope: Scope) =>
    only
      .filter((selector) => parseSelector(selector)?.scope === scope)
      .map((selector) => selectorLabel(selector, index));
  const toolLabels = labels("tool");
  const machineLabels = labels("machine");
  const sentences = [
    toolLabels.length > 0 && `${list(toolLabels)} on a new machine gets it.`,
    machineLabels.length > 0 && `A tool you add to ${list(machineLabels)} gets it.`,
  ].filter((sentence) => sentence !== false);
  return sentences.length > 0 ? sentences.join(" ") : "Nothing you add later gets it.";
}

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

const toolsOf = (ids: string[], index: Index) =>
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

/** "~/.claude/CLAUDE.md and ~/.codex/AGENTS.md": the files on disk a found instructions file is. */
export const filesOnDisk = (change: Change, index: Index) =>
  list(
    change.liveOn.map((id) => {
      const target = index.targets.get(id)?.target;
      if (!target) return id;
      const slash = target.dir.includes("\\") && !target.dir.includes("/") ? "\\" : "/";
      return `${target.dir}${slash}${instructionFiles[target.tool]}`;
    }),
  );

/**
 * The other tools on a change's own machine that adding or using it also reaches: a found file,
 * or an edit the library doesn't have yet, such as an import. The engine's reaches leaves out the
 * machine a change came from. A new default.md becomes every tool's when the library has no
 * default yet, but only as a found file. A tool with its own copy keeps it and gets a choice
 * instead, and a report too old to say counts as having one. Shared settings reach every install
 * of their tool once accepted, edited or new.
 */
export function alsoOnOrigin(change: Change, index: Index, defaultFile: string): string[] {
  const machine = index.machines.get(change.machine);
  if (!machine) return [];
  if (change.kind === "settings") {
    const tool = change.name === "claude.json" ? "claude" : change.name === "codex.toml" ? "codex" : null;
    return machine.targets.filter((target) => target.tool === tool).map((target) => target.name);
  }
  if (change.origin === "edit" && change.inLibrary) return [];
  const ownCopy = (target: Target) =>
    target.own === null ||
    target.own.some((item) => (change.kind === "instructions" ? item.startsWith("instructions/") : item === change.item));
  const gets = (target: Target) =>
    change.inLibrary
      ? change.kind === "skill"
        ? target.skills.includes(change.name)
        : change.kind === "agent"
          ? target.agents.includes(change.name)
          : change.kind === "instructions" && target.instructions === change.name
      : !ownCopy(target) &&
        (change.kind === "skill" ||
          (change.kind === "agent" && target.tool === "claude") ||
          (change.kind === "instructions" &&
            change.origin === "found" &&
            change.name === "default.md" &&
            defaultFile === ""));
  return machine.targets.filter((target) => !change.liveOn.includes(target.id) && gets(target)).map((target) => target.name);
}

/** The targets other than the ones it was found on that read the library's instructions file a change would replace. */
export const readersOf = (change: Change, index: Index) =>
  [...index.targets]
    .filter(([id, { target }]) => target.instructions === change.name && !change.liveOn.includes(id))
    .map(([id]) => id);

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
  const when = `when ${away.length === 1 ? "that machine is" : "those machines are"} next switched on`;
  const soon =
    awake.length === 0
      ? ""
      : verb === "get"
        ? `${names(awake)} ${gets(awake)} ${what} within a minute.`
        : `${what} leaves ${names(awake)} within a minute.`;
  const later =
    away.length === 0
      ? ""
      : verb === "get"
        ? `${list(away)} ${gets(away)} ${what} ${when}.`
        : `${soon ? "It" : what} leaves ${list(away)} ${when}.`;
  return [soon, later].filter(Boolean).join(" ");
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
  change.kind !== "manifest" &&
  change.checks.every((check) => check.ok);

/** Where a change is live now and where a decision would send it. */
export function whereSentence(
  change: Change,
  index: Index,
  now: number,
  checkedAt: string | null,
  defaultFile: string,
): string {
  const origin = machineName(change.machine, index);
  const removal = isRemoval(change);
  const live = placesInWords(change.liveOn, index);
  const others = change.reaches.filter((id) => id !== change.machine);
  const otherNames =
    others.length > 3
      ? plural(others.length, "other machine")
      : list(others.map((id) => machineName(id, index)));
  const sleeping = arrivals([change], index, now, checkedAt).away;
  const later =
    sleeping.length > 0
      ? ` It ${removal ? "leaves" : "reaches"} ${list(sleeping)} when ${sleeping.length === 1 ? "that machine is" : "those machines are"} next switched on.`
      : "";

  if (removal && change.kind === "settings") {
    // Shared settings only ever add keys, so what the file set stays where it went.
    return `Already deleted on ${origin}. Accepting removes it from the library. Keys it already set stay in each tool's settings file.`;
  }
  if (removal) {
    const spread =
      others.length > 0
        ? `Accepting removes it from the library and from ${otherNames}.${later}`
        : "Accepting removes it from the library.";
    return `Already deleted on ${origin}. ${spread}`;
  }

  const liveNow =
    change.liveOn.length === 0
      ? `Made on ${origin}.`
      : change.origin === "edit"
        ? `Already live on ${withTools(change, index, live)}.`
        : `Only on ${withTools(change, index, live)}, and not in the library.`;
  const verb = change.origin === "edit" ? "Accepting" : "Adding it to the library";
  const kind = kindNames[change.kind].toLowerCase();
  const here = alsoOnOrigin(change, index, defaultFile);
  const spread =
    others.length > 0
      ? `${verb} sends it to ${otherNames}${here.length > 0 ? ` and to ${list(here)} on ${origin}` : ""}.${later}`
      : here.length > 0
        ? `No other machine gets this ${kind}. ${verb} also gives it to ${list(here)} on ${origin}.`
        : `No other machine gets this ${kind}, so ${verb.toLowerCase()} only records it in the library.`;
  return `${liveNow} ${spread}`;
}

/**
 * A machine's own copy that differs from the library's: one lead line, then what each button
 * does, keyed by the button. Who else gets the file and the backup stay on screen.
 */
export function choiceWords(change: Change, index: Index, defaultFile: string) {
  const origin = machineName(change.machine, index);
  const instructions = change.kind === "instructions";
  const lead = `${origin} has its own ${change.name}${instructions ? ` in ${foundBy(change, index)}` : ""}. Red lines are the library's, green lines are ${origin}'s.`;
  const others = change.reaches.filter((id) => id !== change.machine);
  // "linuxbox reads it too", "Codex and Antigravity on linuxbox read it too".
  const readerIds = instructions ? readersOf(change, index) : [];
  const readers = readerIds.length > 0 ? placesInWords(readerIds, index) : "";
  const getters = [
    ...(others.length > 3 ? [plural(others.length, "other machine")] : others.map((id) => machineName(id, index))),
    ...alsoOnOrigin(change, index, defaultFile).map((tool) => `${tool} on ${origin}`),
  ];
  const use =
    readers
      ? `${readers} ${readers.includes(" and ") ? "read" : "reads"} it too.`
      : !instructions && getters.length > 0
        ? `${list(getters)} ${getters.length === 1 && others.length <= 3 ? "gets" : "get"} it too.`
        : "no other tool gets it.";
  return {
    lead,
    use,
    library: `${origin}'s copy goes to backup.zip first.`,
    separate: `only ${foundBy(change, index)} on ${origin} ${change.liveOn.length > 1 ? "read" : "reads"} it.`,
    keep: "nothing changes anywhere.",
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
