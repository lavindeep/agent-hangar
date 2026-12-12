import { useLayoutEffect, useRef, useState } from "react";
import { MachineSearch } from "../../components/MachineStatus";
import { tools } from "../../api/client";
import type { Selector, Tool } from "../../api/types";
import { Button, cx } from "../../components/ui";
import { href, useHangar, useMedia } from "../../lib/hangar";
import { filterReports, list, plural, toolNames, type Index, type TargetRef } from "../../lib/words";
import { destinations, inlineLink, placement, readers as names, revealForm, sharingLimit, type Placed } from "./parts";

export function Placement({ item }: { item: Placed }) {
  const hangar = useHangar();
  const [editing, setEditing] = useState<boolean | null>(null);
  const { path, copies, local, actual, expected, missing } = placement(item, hangar);
  const same = expected.length === actual.size && !missing.length;

  function copyHint({ target, machine }: TargetRef) {
    if (target.kept.includes(path)) {
      if (!target.offerable?.includes(path)) return null;
      return machine.offered.includes(path)
        ? " It returns to Changes at the next sync."
        : <> Choose <span className="font-medium text-fg">Review again</span> on that machine's page.</>;
    }
    const change = hangar.overview.changes.find((each) =>
      each.machine === machine.id && each.item === path && each.origin === "found",
    );
    if (change?.next.includes(target.id)) return " This copy will appear in Changes after you decide on the current one.";
    if (change?.liveOn.includes(target.id)) {
      return <> See this copy in <a href={href("changes", change.id)} className={inlineLink}>Changes</a>.</>;
    }
    return null;
  }

  return (
    <section className="border-y border-line py-2 sm:py-3">
      <div className={cx("-my-2 flex min-h-11 items-center justify-between gap-3", editing && "max-sm:sr-only")}>
        <h2 className="font-semibold">Shared with</h2>
        {!editing && <Button autoFocus={editing === false} look="secondary" onClick={() => setEditing(true)}>Change sharing</Button>}
      </div>
      {!editing && (
        <p className="text-muted">
          {sharingLimit(item, hangar) || (item.kind === "agent" ? "Claude Code on every machine" : "Every tool on every machine")}
        </p>
      )}
      {!editing && (!same || !expected.length) && (
        <div className="mt-3">
          <h3 className="font-medium">Using the library copy now</h3>
          <p className="text-muted">{names([...actual], hangar)}</p>
        </div>
      )}
      {copies.map((copy) => (
        <p key={copy.target.id} className="mt-2 text-sm text-muted">
          {copy.target.name} uses its own copy on <a href={href("machines", copy.machine.id)} className={inlineLink}>{copy.machine.name}</a>.
          {copyHint(copy)}
        </p>
      ))}
      {editing && <LimitEditor item={item} path={path} local={local} onClose={() => setEditing(false)} />}
    </section>
  );
}

function scope(ids: string[], index: Index, afterSave?: { only: Selector[] | null; limit: number }) {
  if (!ids.length) return "No tools yet";
  const groups = Map.groupBy(ids, (id) => index.targets.get(id)?.machine);
  const count = plural(ids.length, "tool");
  if (groups.size <= 2) {
    const names = [...groups].map(([machine, group]) => {
      if (!machine) return list(group);
      if (afterSave && group.length === machine.targets.length && (!afterSave.only || afterSave.only.includes(`machine:${machine.id}`))) {
        return `all tools on ${machine.name}`;
      }
      const tools = group.map((id) => index.targets.get(id)?.target.name ?? id);
      return `${list(tools)} on ${machine.name}`;
    }).join(" · ");
    if (!afterSave || names.length <= afterSave.limit) return names;
    const machines = list([...groups.keys()].map((machine) => machine?.name ?? ""));
    const summary = `${count} on ${machines}`;
    if (!groups.has(undefined) && summary.length <= afterSave.limit) return summary;
  }
  return `${count} on ${plural(groups.size, "machine")}`;
}

function LimitEditor({ item, path, local, onClose }: { item: Placed; path: string; local: Set<string>; onClose: () => void }) {
  const hangar = useHangar();
  const { act, busy, offline, overview, reports, targets } = hangar;
  const compact = useMedia("(width < 40rem)");
  const [head] = useState(overview.history[0]?.commit);
  const [everywhere, setEverywhere] = useState(!item.only);
  const [picked, setPicked] = useState(() => new Set(item.only));
  const [search, setSearch] = useState("");
  const readers: readonly Tool[] = item.kind === "agent" ? ["claude"] : tools;
  const editor = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    revealForm(editor.current);
  }, [everywhere]);

  if (!head || head !== overview.history[0]?.commit) {
    return (
      <div role="alert" className="mt-3 flex flex-wrap items-center gap-2">
        <p>The library changed. Reopen this form to review the latest choices.</p>
        <Button onClick={onClose}>Close</Button>
      </div>
    );
  }

  function check(selector: Selector, label: string, where: string, inherited = false, own = false) {
    const toggle = () => {
      const next = new Set(picked);
      if (!next.delete(selector)) next.add(selector);
      setPicked(next);
    };
    return (
      <label key={selector} className={cx("inline-flex min-h-11 min-w-0 items-center gap-2 text-sm lg:min-h-9",
        inherited ? "text-muted" : "cursor-pointer")}>
        <input type="checkbox" className="change-check scroll-mb-44 sm:scroll-mb-28" aria-label={own ? `${where}, local copy` : where}
          checked={inherited || picked.has(selector)} disabled={inherited || busy} onChange={toggle} />
        {label}
        {own && <span className="text-muted">Local copy</span>}
      </label>
    );
  }

  const known = new Set([
    ...readers.map((tool) => `tool:${tool}`),
    ...reports.map(({ machine }) => `machine:${machine.id}`),
    ...[...targets.values()].filter(({ target }) => readers.includes(target.tool)).map(({ target }) => `target:${target.id}`),
  ]);
  const other = (item.only ?? []).filter((id) => !known.has(id));
  const only = everywhere ? null : [...picked];
  const changed = only ? only.length > 0 && (!item.only || only.length !== item.only.length || item.only.some((id) => !picked.has(id))) : !!item.only;
  const matches = new Set(destinations(item, hangar, only));
  // Sharing rules leave the owner's links in place.
  const folder = item.kind === "skill" ? "skills" : "agents";
  for (const { target } of targets.values()) {
    if (!target.blockedDirs?.includes(folder) && !target.blockedItems?.includes(path)) continue;
    if (item.recipients.includes(target.id)) matches.add(target.id);
    else matches.delete(target.id);
  }
  const recipients = [...matches].filter((id) => !local.has(id));
  const exceptions = [...local].filter((id) => matches.has(id));
  const localMachines = new Set(exceptions.map((id) => targets.get(id)?.machine));
  const localMachine = localMachines.size === 1 ? [...localMachines][0] : undefined;
  const losing = item.recipients.filter((id) => !matches.has(id) && !local.has(id));
  const stops = changed && losing.length ? scope(losing, hangar) : "";
  const rows = filterReports(reports, search);
  const chosen = !only || !!only.length;
  const save = () =>
    act(
      (api) => api.assignOnly({ head, kind: item.kind, name: item.name, only }),
      () => `Saved. Machines update ${item.name} at the next sync.`,
    ).then((saved) => saved && onClose());

  return (
    <div ref={editor} className="sm:mt-2">
      <fieldset className="flex flex-wrap gap-x-3 sm:gap-x-5" disabled={busy}>
        <legend className="sr-only">Who gets {item.name}?</legend>
        {[true, false].map((all) => (
          <label key={String(all)} className="inline-flex min-h-11 items-center gap-2 font-medium">
            <input autoFocus={everywhere === all} type="radio" className="size-4 accent-fg" name="reach" checked={everywhere === all} onChange={() => setEverywhere(all)} />
            {all ? (item.kind === "agent" ? "All Claude Code installs" : "Everywhere") : "Choose where"}
          </label>
        ))}
      </fieldset>
      {!everywhere && (
        <>
          <p className="mb-1.5 text-sm text-muted">
            {item.kind === "agent"
              ? "Select a machine to include future Claude Code installs."
              : "Select a machine for all its tools, including new ones. Dimmed checks come from a selected machine or tool."}
          </p>
          {(reports.length > 7 || search) && <MachineSearch value={search} onChange={setSearch} />}
          <div className="divide-y divide-line border-t border-line">
            {(item.kind === "skill" || item.only?.includes("tool:claude")) && (
              <div className="grid gap-x-5 sm:grid-cols-[minmax(11rem,28%)_1fr] sm:items-center sm:py-1">
                <span className="pt-1 text-sm font-medium sm:pt-0">On every machine</span>
                <div className="flex flex-wrap gap-x-3 sm:gap-x-5">
                  {readers.map((tool) => check(`tool:${tool}`, toolNames[tool], `${toolNames[tool]} on every machine`))}
                </div>
              </div>
            )}
            {rows.map(({ machine }) => {
              const id = `machine:${machine.id}`;
              const all = picked.has(id);
              return (
                <div key={id} className="grid gap-x-5 sm:grid-cols-[minmax(11rem,28%)_1fr] sm:items-center sm:py-1">
                  <div className="font-medium">{check(id, machine.name, `All ${item.kind === "agent" ? "Claude Code installs" : "tools"} on ${machine.name}`)}</div>
                  <div className="flex flex-wrap gap-x-3 max-sm:pl-3 sm:gap-x-5">
                    {machine.targets.filter((target) => readers.includes(target.tool)).map((target) =>
                      check(`target:${target.id}`, target.name, `${target.name} on ${machine.name}`, all || picked.has(`tool:${target.tool}`), local.has(target.id)),
                    )}
                  </div>
                </div>
              );
            })}
            {!rows.length && <p role="status" className="py-3 text-sm text-muted">No matching machines.</p>}
            {!!other.length && (
              <div className="flex flex-wrap items-center gap-x-5 py-1">
                <span className="text-sm font-medium">No longer listed</span>
                {other.map((id) => check(id, id, id))}
              </div>
            )}
          </div>
        </>
      )}
      <div data-action-bar className={cx("bottom-(--nav-room) z-10 -mx-4 grid gap-1 border-t border-line-strong bg-bg px-4 py-1 sm:mx-0 sm:gap-4 sm:py-3",
        !everywhere && stops.length <= 108 && "tall:sticky",
        stops.length > 55 || exceptions.length ? "sm:grid-cols-[1fr_auto] sm:items-center" : "min-[375px]:grid-cols-[1fr_auto] min-[375px]:items-center")}>
        <div aria-live="polite" className="min-w-0 text-sm text-muted max-sm:leading-5">
          {!chosen ? <p>Choose a machine or tool.</p> : (
            <>
              <p><span className="mr-1 font-medium text-fg">After save</span>{" "}{scope(recipients, hangar, { only, limit: compact ? 18 : 60 })}</p>
              {exceptions.length > 0 && (localMachine ? (
                <p>{plural(exceptions.length, "local copy stays", "local copies stay")} on{" "}
                  <a className={cx(inlineLink, "inline-block max-w-[16ch] truncate align-bottom")} href={href("machines", localMachine.id)}>{localMachine.name}</a>.
                </p>
              ) : <p>{plural(exceptions.length, "tool keeps its own copy", "tools keep their own copies")}.</p>)}
              {stops && <p className="font-medium text-warn">Sharing stops for {stops}.</p>}
            </>
          )}
        </div>
        <div className="flex justify-end gap-2 max-sm:[&>button]:px-2!">
          <Button disabled={busy} onClick={onClose}>Cancel</Button>
          <Button look="primary" disabled={busy || offline || !changed} onClick={() => void save()}>Save</Button>
        </div>
      </div>
    </div>
  );
}
