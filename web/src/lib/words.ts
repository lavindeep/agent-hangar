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

export const list = (items: string[]) => listFormat.format(items);

export const plural = (count: number, one: string, many = `${one}s`) =>
  `${count} ${count === 1 ? one : many}`;

export function ago(iso: string, now: number): string {
  const seconds = Math.max(0, (now - Date.parse(iso)) / 1000);
  if (seconds < 60) return "just now";
  if (seconds < 3600) return relative.format(-Math.floor(seconds / 60), "minute");
  if (seconds < 86400) return relative.format(-Math.floor(seconds / 3600), "hour");
  return relative.format(-Math.floor(seconds / 86400), "day");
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

export const isAway = (machine: Machine, now: number) =>
  now - Date.parse(machine.seenAt) > awayAfterMs;

/** The words under a machine's tag: "in step", "behind, 2 waiting", "last seen 4 days ago". */
export function machineState(machine: Machine, changes: Change[], now: number) {
  const away = isAway(machine, now);
  const waiting = changes.filter((change) => change.machine === machine.id).length;
  const phrases = [
    away && `last seen ${ago(machine.seenAt, now)}`,
    !away && machine.behind && "behind",
    waiting > 0 && `${waiting} waiting`,
    machine.problems.length > 0 && plural(machine.problems.length, "problem"),
  ].filter((phrase) => phrase !== false);
  return { away, waiting, text: phrases.length > 0 ? phrases.join(", ") : "in step" };
}

/**
 * Target ids in the fewest words that are still exact, one entry per line of a table cell:
 * "Every tool on every machine", "Claude Code on every machine", or machine by machine,
 * where a bare machine name means all of its tools.
 */
export function places(ids: string[], index: Index): string[] {
  if (ids.length === 0) return ["Nothing yet"];
  if (ids.length === index.targets.size) return ["Every tool on every machine"];

  const refs = ids.flatMap((id) => index.targets.get(id) ?? []);
  const toolsHere = new Set(refs.map((ref) => ref.target.tool));
  const allOfThoseTools = [...index.targets.values()].filter((ref) => toolsHere.has(ref.target.tool));
  if (refs.length === ids.length && allOfThoseTools.length === ids.length) {
    return [`${list([...toolsHere].map((tool) => toolNames[tool]))} on every machine`];
  }

  const byMachine = Map.groupBy(refs, (ref) => ref.machine);
  return [...byMachine].map(([machine, group]) =>
    group.length === machine.targets.length
      ? machine.name
      : `${machine.name}: ${list(group.map((ref) => ref.target.name))}`,
  );
}

type Scope = "tool" | "machine" | "target";

export function parseSelector(selector: Selector): { scope: Scope; key: string } | null {
  const [, scope, key] = /^(tool|machine|target):(.+)$/.exec(selector) ?? [];
  return scope && key ? { scope: scope as Scope, key } : null;
}

const isTool = (key: string): key is Tool => key in toolNames;

export function selectorLabel(selector: Selector, index: Index): string {
  const parsed = parseSelector(selector);
  if (!parsed) return selector;
  if (parsed.scope === "tool") return isTool(parsed.key) ? toolNames[parsed.key] : parsed.key;
  if (parsed.scope === "machine") return machineName(parsed.key, index);
  return targetLabel(parsed.key, index);
}

export const goesTo = (only: Selector[] | null, index: Index) =>
  only ? `Only to ${list(only.map((selector) => selectorLabel(selector, index)))}` : "Everywhere";

/** Whether machines and tools added later get an item, given where it is limited to. */
export function futureInstalls(only: Selector[] | null, index: Index): string {
  if (!only) return "New machines and new tools get it too.";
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

/** Where a change is live now and where a decision would send it. */
export function whereSentence(change: Change, index: Index, now: number): string {
  const origin = machineName(change.machine, index);
  const live = places(change.liveOn, index).join("; ");
  const others = change.reaches.filter((id) => id !== change.machine);
  const otherNames =
    others.length > 3
      ? plural(others.length, "other machine")
      : list(others.map((id) => machineName(id, index)));
  const sleeping = others.flatMap((id) => {
    const machine = index.machines.get(id);
    return machine && isAway(machine, now) ? [machine.name] : [];
  });
  const later =
    sleeping.length > 0
      ? ` It reaches ${list(sleeping)} when ${sleeping.length === 1 ? "that machine is" : "those machines are"} next switched on.`
      : "";

  if (change.origin === "found" && change.inLibrary) {
    const spread = others.length > 0 ? ` and sends it to ${otherNames}` : "";
    return `${origin} has its own version of ${change.name}, and the library has a different one. Using ${origin}'s version puts it in the library${spread}. Using the library's version replaces the copy on ${origin} and saves that copy to a backup first.${
      change.kind === "instructions"
        ? ` Adding it as a separate file puts ${origin}'s text in the library under its own name, read only by the tool it was found in.`
        : ""
    }`;
  }

  const liveNow =
    change.liveOn.length === 0
      ? `Made on ${origin}.`
      : change.origin === "edit"
        ? `Already live on ${withTools(change, index, live)}.`
        : `Only on ${withTools(change, index, live)}, and not in the library.`;
  const verb = change.origin === "edit" ? "Accepting" : "Adding it to the library";
  const spread =
    others.length > 0
      ? `${verb} sends it to ${otherNames}.${later}`
      : `No other machine gets this ${kindNames[change.kind].toLowerCase()}, so ${verb.toLowerCase()} only records it in the library.`;
  return `${liveNow} ${spread}`;
}

// "linuxbox in Claude Code and Codex" when everything live is on the machine that made it.
function withTools(change: Change, index: Index, fallback: string): string {
  const refs = change.liveOn.map((id) => index.targets.get(id));
  const onOrigin = refs.every((ref) => ref?.machine.id === change.machine);
  if (!onOrigin) return fallback;
  const names = refs.map((ref) => ref?.target.name ?? "");
  return `${machineName(change.machine, index)} in ${list(names)}`;
}
