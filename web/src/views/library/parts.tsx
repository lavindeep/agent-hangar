import type { Overview } from "../../api/types";
import type { Hangar } from "../../lib/hangar";
import { goesTo, list, machineName, parseSelector, places, toolNames, type Index } from "../../lib/words";

type Library = Overview["library"];
export const categories = {
  instructions: "Instructions",
  skill: "Skills",
  agent: "Subagents",
  settings: "Tool settings",
} as const;

export const kinds = Object.keys(categories) as Array<keyof typeof categories>;
export const inlineLink = "text-fg underline decoration-faint/60 underline-offset-3 hover:decoration-current";
export const fileLink = "inline-flex min-h-11 items-center rounded-md font-medium text-accent hover:underline";

export function libraryItems(library: Library) {
  return [
    ...library.instructions.map((file) => ({
      ...file, kind: "instructions" as const, name: file.file, path: `instructions/${file.file}`,
      isDefault: library.assignment.default === file.file,
      description: library.assignment.default === file.file ? "Default instructions" : "Custom instructions",
    })),
    ...library.skills.map((skill) => ({ ...skill, kind: "skill" as const, path: `skills/${skill.name}/SKILL.md` })),
    ...library.agents.map((agent) => ({
      ...agent, kind: "agent" as const, path: `agents/${agent.name}.md`, description: "Claude Code",
    })),
    ...library.settings.map((settings) => ({
      ...settings, kind: "settings" as const, name: settings.file, path: `settings/${settings.file}`,
      description: toolNames[settings.tool] ?? "Unsupported settings file",
    })),
  ];
}

export type Item = ReturnType<typeof libraryItems>[number];
export type Placed = Extract<Item, { kind: "skill" | "agent" }>;

export function sharingLimit(item: Placed, index: Index) {
  if (!item.only || (item.kind === "agent" && item.only.includes("tool:claude"))) return "";
  return list(item.only.map((selector) => {
    const rule = parseSelector(selector);
    return item.kind === "skill" && rule?.scope === "machine"
      ? `Every tool on ${machineName(rule.key, index)}`
      : goesTo([selector], index, item.kind);
  }));
}

export function readers(ids: string[], index: Index) {
  if (!ids.length) return "No tools yet";
  return list(places(ids, index, true));
}

export function destinations(item: Placed, index: Index, only = item.only) {
  const selected = only && new Set(only);
  return [...index.targets.values()]
    .filter(({ target, machine }) =>
      (item.kind === "skill" || target.tool === "claude") &&
      (!selected || selected.has(`target:${target.id}`) || selected.has(`machine:${machine.id}`) || selected.has(`tool:${target.tool}`)),
    )
    .map(({ target }) => target.id);
}

export function placement(item: Placed, hangar: Hangar) {
  const path = item.kind === "agent" ? item.path : `skills/${item.name}`;
  // Older reports list local copies only in found changes.
  const waiting = new Set(hangar.overview.changes
    .filter((change) => change.origin === "found" && change.item === path)
    .flatMap((change) => [...change.liveOn, ...change.next]));
  const copies = [...hangar.targets.values()].filter(({ target }) =>
    target.kept.includes(path) || target.own?.includes(path) || waiting.has(target.id),
  );
  const local = new Set(copies.map(({ target }) => target.id));
  const actual = new Set(item.recipients.filter((id) => !local.has(id)));
  const expected = destinations(item, hangar);
  const missing = expected.filter((id) => !actual.has(id));
  return { path, copies, local, actual, expected, missing };
}

// Keep newly opened forms clear of the phone tabs without moving a form already in view.
export function revealForm(form: HTMLElement | null) {
  form?.scrollIntoView({ block: "nearest" });
}

export const formActions = "sticky bottom-(--nav-room) z-10 flex flex-wrap items-center justify-end gap-2 py-2 sm:py-3";
export const switchLook = "min-h-9 rounded-md px-3 text-sm font-medium text-muted hover:bg-hover aria-pressed:bg-selected aria-pressed:text-fg max-lg:min-h-11";
