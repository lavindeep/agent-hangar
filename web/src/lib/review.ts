import type { Change } from "../api/types";
import { isRemoval } from "./words";

// A checkmark or confirmation covers the copy and the recipients the owner saw.
export const tickKey = (change: Change) => JSON.stringify([
  change.id, change.version, change.incomplete, change.unverified, change.origin, change.inLibrary, change.stale, change.held, change.request,
  change.liveOn, change.reaches, change.receivingTargets, change.localTargets, change.next, change.unassigned, change.removesSkill,
]);

export const batchNames = {
  found: "new files",
  edit: "changes",
  remove: "deletions",
};

export type Batch = keyof typeof batchNames;

function batch(change: Change): Batch | null {
  if (change.held || change.incomplete || change.unverified || change.stale || change.request || change.removesSkill || change.next.length ||
      change.kind === "manifest" || change.kind === "settings" || change.checks.some((check) => !check.ok)) {
    return null;
  }
  if (change.origin === "found") return change.inLibrary ? null : "found";
  return isRemoval(change) ? "remove" : "edit";
}

export function sameCopies(copies: Change[]) {
  const first = copies[0];
  if (!first) return false;
  // A newer report can supply a missing digest for an exact copy on an older machine.
  // Only the offered bytes are shared between machines. The rest of the
  // version identifies the library and each copy's delivery plan.
  const offered = (copy: Change) => copy.version.split(":", 1)[0] ?? copy.version;
  const comparisons = new Map<string, string>();
  for (const copy of copies) {
    if (copy.item !== first.item || copy.incomplete) return false;
    if (copy.comparison) comparisons.set(offered(copy), copy.comparison);
  }
  const comparison = comparisons.get(offered(first));
  return copies.every((copy) => offered(copy) === offered(first) ||
    (comparison !== undefined && comparisons.get(offered(copy)) === comparison));
}

/** A batch never chooses between copies. Each copy keeps its own address and version. */
export function reviewPlan(changes: Change[], scope?: string | null) {
  // Keep other machines' versions visible for comparison. A filter must never
  // turn a choice between copies into an ordinary bulk action.
  const inScope = (c: Change) => !scope || c.machine === scope;
  const waiting = changes.filter((change) => !change.request);
  const sent = changes.filter((change) => change.request && inScope(change));
  const held = waiting.filter((change) => change.held && inScope(change));
  const copies = Map.groupBy(waiting.filter((change) => !change.held), (change) => change.item.toLowerCase());
  const groups = new Map<string, { kind: Batch; machine: string; changes: Change[] }>();
  const versions: Change[][] = [];
  const matching: Change[][] = [];
  const individual: Change[] = [];
  for (const options of copies.values()) {
    const first = options.find(inScope);
    if (!first) continue;
    if (options.length === 1 && first.origin === "found" && first.inLibrary) {
      versions.push([first]);
      continue;
    }
    if (options.length > 1) {
      (sameCopies(options) ? matching : versions).push(scope ? [first, ...options.filter((copy) => copy !== first)] : options);
      continue;
    }
    const kind = batch(first);
    if (!kind) {
      individual.push(first);
      continue;
    }
    const key = `${kind}:${first.machine}`;
    const group = groups.get(key) ?? { kind, machine: first.machine, changes: [] };
    group.changes.push(first);
    groups.set(key, group);
  }
  // Place single rows together, outside any machine heading or group action.
  const batches = [...groups.values()].sort((a, b) => Number(a.changes.length > 1) - Number(b.changes.length > 1));
  const ordered = [...held, ...versions.flat(), ...matching.flat(), ...batches.flatMap((group) => group.changes), ...individual].filter(inScope);
  return { batches, versions, matching, copies, individual, held, sent, ordered };
}
