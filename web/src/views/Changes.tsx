import {
  ArrowLeft,
  Check,
  CircleCheck,
  CircleX,
  Clock,
  Info,
  ListFilter,
  FilePlus2,
  HardDrive,
  ChevronRight,
  CircleAlert,
  ShieldAlert,
  Trash2,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { batchNames, reviewPlan, sameCopies, tickKey, type Batch } from "../lib/review";
import type { Api } from "../api/client";
import type { Change, Overview } from "../api/types";
import { MachineStatus } from "../components/MachineStatus";
import { DiffView } from "../components/DiffView";
import { isMainKey, mainKey } from "../components/icons";
import { PaneHeader, PaneRow, TwoPane } from "../components/TwoPane";
import { Ago, Button, Callout, Confirm, cx, Dialog, Direction } from "../components/ui";
import {
  currentRoute,
  type Hangar,
  href,
  moveOn,
  useFocusWhenLost,
  useHangar,
  useLoaded,
  useMedia,
} from "../lib/hangar";
import {
  ago,
  arrivalWords,
  arrivals,
  choiceWords,
  delivery,
  filesOnDisk,
  foundBy,
  isAway,
  isReady,
  isRemoval,
  manyRecipients,
  kindNames,
  list,
  machineName,
  nextSentence,
  offlineUpdate,
  plural,
  toolNames,
  toolsOf,
  whereSentence,
  type Index,
} from "../lib/words";

const wideQuery = "(width >= 64rem)";

/**
 * After a decision here takes the open change out of the list, the address moves on: to the next
 * change on a wide screen, or to the list where only one pane fits. It moves only while it still
 * names a decided change, so an owner who opened another one meanwhile stays there.
 */
function moveOnFrom(decided: Change[], before: Overview, next: Overview) {
  const { tab, item, scope } = currentRoute();
  if (tab !== "changes" || !item || !decided.some((change) => change.id === item)) return;
  const { ordered } = reviewPlan(next.changes, scope);
  // Another tool on the same machine can offer the next copy under the same ID.
  const remaining = new Set(ordered.map((change) => change.id));
  if (remaining.has(item)) return item;
  const previous = reviewPlan(before.changes, scope).ordered;
  const position = previous.findIndex((change) => change.id === item);
  const following = previous.slice(position + 1).find((change) => remaining.has(change.id));
  const to = window.matchMedia(wideQuery).matches ? (following ?? ordered[0])?.id : undefined;
  moveOn(href("changes", to, scope));
  return to;
}

export function Changes({ selected, scope }: { selected: string | null; scope: string | null }) {
  const hangar = useHangar();
  const { changes: all, mode } = hangar.overview;
  const changes = scope ? all.filter((change) => change.machine === scope) : all;
  const { batches, versions, matching, copies, individual, held, sent, ordered: open } = reviewPlan(all, scope);
  const first = open[0] ?? sent[0];
  const waiting = open.length;
  const starting = emptyLibrary(hangar.overview);
  const picked = changes.find((change) => change.id === selected);
  const wide = useMedia(wideQuery);
  // A tick belongs to the version it was given to, so a newer version arrives unticked.
  const [chosen, setChosen] = useState<ReadonlySet<string>>(() => new Set());
  // Only offer compatible actions. Clear returns to all kinds of change without losing the open file.
  const kind = batches.find((group) => group.changes.some((change) => chosen.has(tickKey(change))))?.kind;
  const selectable = batches.filter((group) => !kind || group.kind === kind).flatMap((group) => group.changes);
  const selection = selectable.filter((change) => chosen.has(tickKey(change)));
  // A change that leaves the list, or moves to a newer version, leaves the selection.
  if (selection.length !== chosen.size) setChosen(new Set(selection.map(tickKey)));
  // The row last ticked, where a shift-click's range starts.
  const anchor = useRef<string | null>(null);
  // A group or a deselection can open a row out of sight. Keep the checkbox under the pointer.
  const listTop = useRef<number>(undefined);
  useLayoutEffect(() => {
    if (listTop.current === undefined) return;
    document.querySelector("[data-list]")?.scrollTo(0, listTop.current);
    listTop.current = undefined;
  }, [selected]);
  const select = (keys: string[], on: boolean, last: string | null = null) => {
    anchor.current = last;
    const next = new Set(chosen);
    for (const key of keys) {
      if (on) next.add(key);
      else next.delete(key);
    }
    setChosen(next);
    if (!wide) return;
    const included = picked && keys.includes(tickKey(picked));
    // Keep an explicitly opened row when unticking another, or ticking its whole group.
    if (!on && !included) return;
    if (on && !last && included) return;
    const key = on ? last ?? keys[0] : [...next].at(-1);
    const target = selectable.find((change) => tickKey(change) === key);
    if (!target || target === picked) return;
    listTop.current = document.querySelector("[data-list]")?.scrollTop;
    moveOn(href("changes", target.id, scope));
  };
  const tick = (id: string, on: boolean, range: boolean) => {
    const ids = selectable.map(tickKey);
    if (!ids.includes(id)) return;
    const from = range && anchor.current ? ids.indexOf(anchor.current) : -1;
    const to = ids.indexOf(id);
    select(from < 0 ? [id] : ids.slice(Math.min(from, to), Math.max(from, to) + 1), on, id);
  };
  const ticking = selectable.length > 1 || selection.length > 0;
  const selecting = selection.length > 0;
  const [asked, setAsked] = useState<Asked | null>(null);
  // A dialog whose changes were all decided elsewhere closes, so it can't come back over new ones.
  if (asked && !asked.changes.some((change) => changes.some((other) => other.id === change.id))) setAsked(null);
  // The last copy of the named change seen here, to tell a request its machine carried out.
  const lastSeen = useRef<Change>(undefined);
  useEffect(() => {
    if (picked) lastSeen.current = picked;
  });
  // Decisions made here move the address on, so a change it still names that left the list was
  // decided elsewhere, or carried out by its machine. It leaves no buttons behind, so nothing is
  // decided under them unseen.
  const gone = selected !== null && !picked ? goneTitle(selected, hangar) : null;
  const carried = gone && lastSeen.current?.id === selected && lastSeen.current.request ? lastSeen.current : null;
  const reason = carried ? requestSent(carried, hangar) : null;
  const shown = picked ?? (gone ? undefined : selection[0] ?? first);
  const options = shown && !shown.held && !shown.request ? copies.get(shown.item.toLowerCase()) : undefined;
  const pendingTick = (change: Change) => ({
    on: chosen.has(tickKey(change)),
    set: (on: boolean, range = false) => tick(tickKey(change), on, range),
  });
  // The address names the change on screen, so the page moves on from it and tells when it goes.
  useEffect(() => {
    if (!wide || !shown || picked) return;
    const now = currentRoute();
    if (now.tab === "changes" && now.item === null && now.scope === scope) moveOn(href("changes", shown.id, scope));
  }, [wide, shown, picked, scope]);

  const manual = waiting - hangar.reports.reduce((sum, { machine, state }) => sum + (!scope || machine.id === scope ? state.automatic : 0), 0);
  // Only an automatic advance puts another decision under the same pointer.
  const [guarded, setGuarded] = useState<string>();
  useEffect(() => {
    if (!guarded) return;
    const timer = window.setTimeout(() => setGuarded(undefined), 320);
    return () => window.clearTimeout(timer);
  }, [guarded]);
  if (scope && !changes.length) {
    return (
      <Direction level="h1" title={`No changes from ${machineName(scope, hangar)}`}>
        {gone && <p>{gone}.{reason && ` ${reason}`}</p>}
        <a className="inline-flex min-h-11 items-center font-medium underline underline-offset-4" href={href("changes")}>See all machines</a>
      </Direction>
    );
  }
  if (!changes.length) return <CaughtUp gone={gone} reason={reason} />;

  return (
    <>
      <TwoPane
        label="Waiting changes"
        picked={picked !== undefined}
        list={
          <>
            <PaneHeader>
              <h1 tabIndex={-1} className="font-semibold outline-none">
                {waiting === 0
                  ? "Waiting for a machine"
                  : mode === "auto" && manual === 0
                    ? "Auto mode is checking these changes"
                    : plural(manual, "change to review", "changes to review")}
              </h1>
            </PaneHeader>
            <ChangeFilter scope={scope} />
            {starting && waiting > 0 && (
              <p className="border-b border-line px-4 py-3 text-sm text-muted">
                Add files to share them or leave them where they are.
              </p>
            )}
            {gone && (
              <div className="border-b border-line px-4 py-3 lg:hidden">
                <Callout icon={CircleCheck}>
                  <p>
                    <strong className="font-medium">{gone}.</strong>
                    {reason && ` ${reason}`}
                  </p>
                </Callout>
              </div>
            )}
            {held.length > 0 && (
              <section>
                <SectionTitle>Possible secrets</SectionTitle>
                <ul className="py-1">
                  {held.map((change) => <ChangeRow scope={scope} key={change.id} change={change} current={change === shown} />)}
                </ul>
              </section>
            )}
            {[
              { title: "Compare copies", groups: versions },
              { title: "Matching copies", groups: matching },
            ].map(({ title, groups }) => groups.length > 0 && (
              <section key={title}>
                <SectionTitle>{title}</SectionTitle>
                <ul className="py-1">
                  {groups.map((options) => {
                    const current = options.find((change) => change === shown);
                    const change = current ?? options[0];
                    return change && (
                      <ChangeRow
                        scope={scope}
                        key={change.item}
                        change={change}
                        current={!!current}
                        options={options}
                      />
                    );
                  })}
                </ul>
              </section>
            ))}
            {(versions.length > 0 || matching.length > 0 || held.length > 0) && batches[0]?.changes.length === 1 && (
              <SectionTitle>Ready to review</SectionTitle>
            )}
            {batches.map((group) => {
              const entries = group.changes;
              const machine = machineName(group.machine, hangar);
              const label = `${entries.length} ${batchNames[group.kind]} on ${machine}`;
              const disabled = kind !== undefined && group.kind !== kind;
              return (
                <section key={`${group.kind}:${group.machine}`}>
                  {entries.length > 1 && (
                    <GroupCheck changes={entries} chosen={chosen} onSelect={select} label={label} disabled={disabled} />
                  )}
                  <ul className={entries.length === 1 ? "py-0" : "py-1"}>
                    {entries.map((change) => (
                      <ChangeRow
                        scope={scope}
                        key={change.id}
                        change={change}
                        current={change === shown}
                        tick={ticking ? { ...pendingTick(change), disabled } : undefined}
                      />
                    ))}
                  </ul>
                </section>
              );
            })}
            {[
              { title: "Review one at a time", rows: individual },
              { title: "Waiting for a machine", rows: sent },
            ].map(({ title, rows }) => rows.length > 0 && (
              <section key={title} aria-label={title}>
                {rows.length !== changes.length && <SectionTitle>{title}</SectionTitle>}
                <ul className="py-1">
                  {rows.map((change) => <ChangeRow scope={scope} key={change.id} change={change} current={change === shown} />)}
                </ul>
              </section>
            ))}
          </>
        }
        detail={
          shown && (wide || picked) ? (
            <ChangeDetail
              key={shown.id}
              scope={scope}
              guarded={guarded === shown.id}
              guard={setGuarded}
              change={shown}
              options={options ?? []}
              picked={picked !== undefined}
              selecting={selecting}
              tick={selecting && selectable.includes(shown) ? pendingTick(shown) : undefined}
            />
          ) : (
            gone && (
              <Direction icon={CircleCheck} title={gone}>
                <p>{reason && `${reason} `}Pick another change from the list.</p>
              </Direction>
            )
          )
        }
      />
      {selecting && kind && (
        <SelectionBar
          kind={kind}
          selection={selection}
          onAsk={setAsked}
          onClear={() => {
            anchor.current = null;
            setChosen(new Set());
          }}
        />
      )}
      {/* Outside the list, which a narrower window hides while a change is open. A decided change
          leaves the list, and with it the selection, so other ticks stay. */}
      {asked && <DecideConfirm asked={asked} onClose={() => setAsked(null)} />}
    </>
  );
}

const emptyLibrary = ({ library }: Overview) =>
  !(library.skills.length || library.instructions.length || library.agents.length || library.settings.length);

function ChangeFilter({ scope }: { scope: string | null }) {
  const { reports, overview } = useHangar();
  const pending = new Set(overview.changes.map((change) => change.machine));
  if (!scope && pending.size < 2) return null;
  const source = reports.find(({ machine }) => machine.id === scope)?.machine.name;
  return (
    <div className="flex items-center border-b border-line text-sm">
      {scope && <a className="inline-flex min-h-11 min-w-0 flex-1 items-center gap-1 px-3 text-muted hover:text-fg hover:underline lg:min-h-10"
        href={href("machines", scope)}><ArrowLeft aria-hidden="true" className="size-3.5 shrink-0" />
        <span className="truncate">{source || "View machine"}</span>
      </a>}
      <label className={cx("relative flex min-h-11 items-center gap-2 px-4 hover:bg-hover focus-within:bg-hover lg:min-h-10", !scope && "flex-1")}>
        <ListFilter aria-hidden="true" className="size-4 shrink-0 text-muted" />
        <span aria-hidden="true" className="truncate font-medium">{scope ? "Filter" : "All machines"}</span>
        <ChevronRight aria-hidden="true" className="ml-auto size-4 shrink-0 rotate-90 text-muted" />
        <select aria-label="Filter changes by machine" value={scope ?? ""} onChange={(event) => { location.hash = href("changes", undefined, event.currentTarget.value); }}
          className="absolute inset-0 size-full opacity-0">
          <option value="">All machines</option>
          {reports.map(({ machine }) => pending.has(machine.id) && <option key={machine.id} value={machine.id}>{machine.name}</option>)}
        </select>
      </label>
    </div>
  );
}

function CaughtUp({ gone, reason }: { gone: string | null; reason: string | null }) {
  const { overview, reports, targets } = useHangar();
  const first = emptyLibrary(overview);
  const tools = first ? list([...new Set([...targets.values()].map(({ target }) => toolNames[target.tool]))]) : "";
  const attention = reports.filter(({ state }) => state.status !== "current");
  const problems = reports.filter(({ state }) => state.status === "problem" || state.status === "no-tools");
  const title = first && !problems.length ? "Start your library" : "No changes to review";
  return (
    <div className="mx-auto w-full max-w-xl px-5 py-10 [overflow-wrap:anywhere] sm:py-20">
      {!first && !attention.length && <CircleCheck aria-hidden="true" className="mb-4 size-8 text-ok" />}
      <h1 className="text-[1.5rem] leading-8 font-semibold tracking-tight">{title}</h1>
      {gone && <p className="mt-2">{gone}.{reason && ` ${reason}`}</p>}
      {first && !problems.length ? (
        <p className="mt-2 text-muted">Add a skill or an instructions file{tools && ` for ${tools}`}.</p>
      ) : !attention.length && reports.length > 0 && (
        <p className="mt-2 text-muted">{reports.length === 1 ? "Your machine is up to date." : `All ${reports.length} machines are up to date.`}</p>
      )}
      {attention.length > 0 && (
        <ul className="mt-5 divide-y divide-line border-y border-line">
          {attention.map(({ machine, state }) => (
            <li key={machine.id}>
              <a href={href("machines", machine.id)} className="-mx-2 flex items-center gap-3 rounded-lg px-2 py-3 hover:bg-hover">
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center justify-between gap-2">
                    <span data-link-name className="font-medium">{machine.name}</span>
                    <MachineStatus machine={machine} state={state} />
                  </span>
                  {machine.problems[0] && (
                    <span className="mt-1 flex items-start gap-2 text-sm text-bad">
                      <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" /> {machine.problems[0]}
                    </span>
                  )}
                </span>
                <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-faint" />
              </a>
            </li>
          ))}
        </ul>
      )}
      {(first || !attention.length) && <div className="mt-5 flex flex-wrap items-center gap-x-5 gap-y-2">
        <a className={first ? "inline-flex min-h-11 items-center rounded-lg bg-fg px-4 font-medium text-bg hover:bg-fg/85" : "inline-flex min-h-11 items-center font-medium underline decoration-line-strong underline-offset-4 hover:decoration-current"}
          href={first ? href("library", "add") : href("library")}>{first ? "Add to library" : "Open library"}</a>
        <a className="inline-flex min-h-11 items-center font-medium underline decoration-line-strong underline-offset-4 hover:decoration-current"
          href={reports.length < 2 ? href("machines", "add") : href("machines")}>{reports.length < 2 ? "Add a machine" : "View machines"}</a>
      </div>}
    </div>
  );
}

const goneTitle = (id: string, index: Index) => {
  const at = id.indexOf(":");
  const [machine, item] = at < 0 ? ["", id] : [id.slice(0, at), id.slice(at + 1)];
  // Named as the list names it: a subagent goes without its .md.
  if (!index.machines.has(machine)) return "This change isn't in the latest report";
  const name = item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1);
  return `${name} from ${machineName(machine, index)} is no longer pending`;
};

// A tool outside the sharing rules loses its own copy without getting a replacement.
function replacement(change: Change, index: Index) {
  const excluded = change.unassigned;
  if (!excluded?.length) return;
  const included = change.liveOn.filter((id) => !excluded.includes(id));
  const receives = included.length
    ? ` ${toolsOf(included, index)} ${included.length === 1 ? "gets" : "get"} the library copy.`
    : "";
  return {
    label: included.length ? "Replace local copies" : "Remove local copy",
    effect: `${toolsOf(excluded, index)} ${excluded.length === 1 ? "gets" : "get"} no replacement.${receives}`,
  };
}

// The page knows only that the request went out. The machine may still be off.
const requestSent = (change: Change, index: Index) => {
  const origin = machineName(change.machine, index);
  if (change.request === "keep-local") return `${origin} was asked to keep its own copy.`;
  const result = replacement(change, index);
  if (result) return `${origin} was asked to back up and remove its copy. ${result.effect}`;
  return change.origin === "found" ? `${origin} was asked to use the library's version.` : `${origin} was asked to discard this change.`;
};

const noteChecks = new Set<string>(["settings", "import", "manifest"]);

// Auto mode accepts at the change's own machine's sync, so one from a machine that is off still waits.
const autoSoon = (change: Change, hangar: Hangar) => {
  const machine = hangar.machines.get(change.machine);
  return (
    hangar.overview.mode === "auto" &&
    isReady(change) &&
    machine !== undefined &&
    !isAway(machine, hangar.now, hangar.overview.checkedAt)
  );
};

function SectionTitle({ children }: { children: ReactNode }) {
  return <h2 className="border-y border-line bg-bg/70 px-4 py-2.5 text-sm font-medium text-muted">{children}</h2>;
}

const switchKind = "Clear the selection to choose a different kind of change.";
type Tick = { disabled?: boolean; on: boolean; set: (on: boolean, range?: boolean) => void };

/** A decision that several changes can take at once. */
type Bulk = "accept" | "keepLocal" | "discard";

/**
 * Several changes the owner is asked about. They stay as the rows were when the dialog opened, so
 * a newer version that arrives meanwhile is refused rather than decided unseen.
 */
interface Asked {
  head: string;
  decision: Bulk;
  changes: Change[];
}

const decisions = {
  found: [
    { decision: "keepLocal", label: "Keep local", icon: HardDrive },
    { decision: "accept", label: "Add to library", icon: Check },
  ],
  edit: [
    { decision: "discard", label: "Discard changes", icon: Undo2 },
    { decision: "accept", label: "Accept changes", icon: Check },
  ],
  remove: [
    { decision: "discard", label: "Restore", icon: Undo2 },
    { decision: "accept", label: "Delete from library", icon: Trash2 },
  ],
} as const;

function GroupCheck({
  changes, chosen, onSelect, label, disabled,
}: {
  disabled: boolean;
  changes: Change[];
  chosen: ReadonlySet<string>;
  onSelect: (keys: string[], on: boolean) => void;
  label: string;
}) {
  const keys = changes.map(tickKey);
  const count = keys.filter((key) => chosen.has(key)).length;
  return (
    <div className="flex items-center gap-1 border-y border-line bg-bg pr-2">
      <label title={disabled ? switchKind : undefined} className="flex min-h-11 min-w-0 flex-1 items-center gap-3.5 pl-3.5 text-sm font-semibold select-none">
        <input
          type="checkbox"
          ref={(box) => {
            if (box) box.indeterminate = count > 0 && count < keys.length;
          }}
          disabled={disabled}
          checked={count === keys.length}
          aria-label={`Select ${label}`}
          onChange={(event) => onSelect(keys, event.currentTarget.checked)}
          className="change-check"
        />
        <span className="min-w-0 py-1 [overflow-wrap:anywhere]">{label}</span>
      </label>
    </div>
  );
}

function SelectionBar({ selection, kind, onAsk, onClear }: {
  kind: Batch;
  selection: Change[];
  onAsk: (asked: Asked) => void;
  onClear: () => void;
}) {
  const hangar = useHangar();
  const countId = useId();
  // Reserve space in the list for the shared footer, including when buttons wrap on a phone.
  const bar = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const root = document.documentElement;
    const observer = new ResizeObserver(() => {
      const box = bar.current;
      root.style.setProperty("--selection-room", `${box?.offsetHeight ?? 0}px`);
      const active = document.activeElement;
      if (!box || !active?.closest("[data-list]") || box.contains(active)) return;
      const over = box.getBoundingClientRect();
      const at = active.getBoundingClientRect();
      if (at.bottom > over.top && at.top < over.bottom) active.scrollIntoView({ block: "nearest" });
    });
    if (bar.current) observer.observe(bar.current);
    return () => {
      observer.disconnect();
      root.style.removeProperty("--selection-room");
    };
  }, []);
  const count = selection.length;
  const source = selection[0]?.machine;
  const only = source && selection.every((change) => change.machine === source) ? machineName(source, hangar) : null;
  const label = kind === "found" ? "file" : kind === "remove" ? "deletion" : "change";
  return (
    <div ref={bar} data-action-bar role="group" aria-labelledby={countId} className="sticky bottom-(--nav-room) z-20 shrink-0 border-t border-line bg-panel px-4 pt-1 pb-2 sm:py-3 lg:px-6">
      <div className="flex flex-wrap items-center gap-x-2">
        <div className="mr-auto flex items-center gap-1 max-sm:w-full max-sm:justify-between">
          <span id={countId} className="min-w-0 truncate text-sm font-medium" aria-live="polite">
            {plural(count, label)} selected{only && <span className="max-sm:hidden"> on {only}</span>}
          </span>
          <Button size="sm" look="ghost" onClick={onClear} disabled={hangar.busy}>Clear</Button>
        </div>
        {decisions[kind].map(({ decision, label, icon }) => (
          <Button
            key={decision}
            icon={icon}
            look={decision === "accept" ? "primary" : "secondary"}
            className={cx("max-sm:flex-auto max-sm:px-2! max-sm:text-sm max-sm:[&_svg]:hidden", decision === "accept" && "order-last")}
            disabled={hangar.busy || hangar.offline}
            onClick={() => onAsk({ decision, changes: selection, head: hangar.overview.history[0]?.commit ?? "" })}
          >
            {kind === "edit" ? <>{decision === "accept" ? "Accept" : "Discard"}<span className="sr-only"> changes</span></>
              : kind === "remove" && decision === "discard" && only
                ? <span>Restore<span className="max-sm:sr-only"> on {only}</span></span>
                : label}
          </Button>
        ))}
      </div>
    </div>
  );
}

function Destination({ change, deleting }: { change: Change; deleting?: boolean }) {
  const index = useHangar();
  const many = manyRecipients(change);
  // The individual review already says where the file goes. Expand a count there.
  if (deleting === undefined && !many) return null;
  const label = deleting ? "Also removed from" : "Also goes to";
  const names = delivery(change, index, true);
  if (!names) return <p className="text-muted">Library only</p>;
  if (!many) return <p className="text-muted">{label} {names}</p>;
  return (
    <details className="text-muted [overflow-wrap:anywhere]">
      <summary className="flex min-h-11 items-center gap-1 hover:text-fg">
        <ChevronRight aria-hidden="true" className="size-4 shrink-0 in-open:rotate-90" />
        {deleting === undefined ? "Affected machines and tools" : `${label} ${delivery(change, index)}`}
      </summary>
      <p>{names}</p>
    </details>
  );
}

/** Asks before several changes are decided at once, then decides them on the versions shown. */
function DecideConfirm({ asked, onClose }: { asked: Asked; onClose: () => void }) {
  const hangar = useHangar();
  const { act, overview } = hangar;
  const { decision, changes } = asked;
  const available = new Set(reviewPlan(overview.changes).batches.flatMap((batch) => batch.changes.map(tickKey)));
  if (!changes.every((change) => available.has(tickKey(change)))) return <Changed onClose={onClose} />;
  const count = changes.length;
  const groups = [...Map.groupBy(changes, (change) => change.machine)];
  const only = groups.length === 1 ? machineName(groups[0]?.[0] ?? "", hangar) : null;
  const from = only ? ` from ${only}` : "";
  // Files a machine has of its own are added. Edits, deletions among them, are accepted.
  const adding = changes.every((change) => change.origin === "found");
  const removing = changes.every(isRemoval);
  const deleting = decision === "accept" && removing;
  const restoring = decision === "discard" && removing;
  const recipients = changes.map(({ machine, reaches, receivingTargets = [], localTargets }) =>
    JSON.stringify([reaches.filter((id) => id !== machine).sort(), receivingTargets.toSorted(), localTargets.toSorted()]),
  );
  const sameDestination = new Set(recipients).size === 1;
  const common = sameDestination && changes[0];
  const who = common && delivery(common, hangar, true);
  const many = common && manyRecipients(common);
  const sleeping = decision === "accept" ? arrivals(changes, hangar, hangar.now, overview.checkedAt).away : [];
  const action = deleting ? "Delete" : restoring ? "Restore" : decision === "keepLocal" ? "Keep"
    : decision === "discard" ? "Discard" : adding ? "Add" : "Accept";
  // A machine that is off carries out a decision about its files when it next checks in.
  const away = groups.map(([machine]) => machine).filter((machine) => machine !== overview.self);
  const later =
    decision !== "accept" && away.length > 0
      ? `${list(away.map((machine) => machineName(machine, hangar)))} ${away.length === 1 ? "carries this out when it next checks in" : "carry this out when they next check in"}.`
      : "";
  const spreads = changes.some((change) => change.reaches.some((id) => id !== change.machine));

  const done = (next: Overview) => {
    moveOnFrom(changes, overview, next);
    const sent = changes.some((change) => next.changes.some((other) => other.id === change.id));
    if (decision === "keepLocal") {
      return sent
        ? "Sent. Each machine keeps its files to itself when it next checks in."
        : `Kept. ${plural(count, "file stays", "files stay")} on ${only ?? "their machines"} only.`;
    }
    if (restoring) {
      return sent
        ? "Sent. Each machine restores its files when it next checks in."
        : `Restored ${plural(count, "item")} on ${only ?? "their machines"}.`;
    }
    if (decision === "discard") {
      return sent
        ? `Waiting for the machines to back up and discard ${plural(count, "change")}.`
        : `Discarded ${plural(count, "change")}. Anything they removed is in backup.zip.`;
    }
    if (deleting) {
      return `Deleted ${plural(count, "item")} from the library.` +
        (spreads ? " Other machines update when they next check in." : "");
    }
    const others = sameDestination ? arrivalWords(changes, count === 1 ? "it" : "them", hangar, hangar.now, overview.checkedAt) : "";
    return [`${adding ? "Added" : "Accepted"} ${plural(count, adding ? "file" : "change")}${from}.`, others].filter(Boolean).join(" ");
  };

  const noun = changes.every((change) => change.kind === "agent") ? "subagent" : changes.every((change) => change.kind === "skill") ? "skill" : "item";
  const title = {
    Delete: `Delete ${plural(count, noun)} from the library?`,
    Restore: `Restore ${plural(count, noun)} on ${only ?? "their machines"}?`,
    Accept: `Accept ${plural(count, "change")}${from}?`,
    Add: `Add ${plural(count, "file")}${from} to the library?`,
    Keep: `Keep ${plural(count, "file")} on ${only ?? "their machines"} only?`,
    Discard: `Discard ${plural(count, "change")}${from}?`,
  }[action];

  return (
    <Confirm
      title={title}
      action={count === 2 ? `${action} both` : count > 2 ? `${action} all ${count}` : action}
      onCancel={onClose}
      onConfirm={() =>
        void act((api) => api[decision](changes, asked.head), done).then(onClose)
      }
    >
      {deleting ? (
        <p>
          Already deleted on {only ?? "the machines below"}.
          {!many && who && ` This also removes ${count === 1 ? "it" : "them"} from ${who}.`}
        </p>
      ) : restoring ? <p>Each machine saves any staged Git edits in backup.zip before restoring its files from the library.</p>
        : decision === "keepLocal" ? <p>Each copy stays in the tools that have it. Other tools keep their current files.</p>
        : decision === "discard" ? <p>Each machine saves a copy in backup.zip before discarding its changes.</p>
        : !many && who && <p>{count === 1 ? "This file also goes" : "These files also go"} to {who}.</p>}
      {decision === "accept" && many && common && <Destination change={common} deleting={deleting} />}
      <ul className="max-h-[min(34dvh,18rem)] space-y-2 overflow-y-auto overscroll-contain">
        {groups.map(([machine, group]) => (
          <li key={machine}>
            {!only && <p className="text-sm text-muted">{machineName(machine, hangar)}</p>}
            <ul className="divide-y divide-line border-y border-line">
              {group.map((change) => (
                <li key={change.id} className="py-1.5 text-sm">
                  <div className="flex items-center justify-between gap-2">
                    <span className="min-w-0 font-medium text-fg [overflow-wrap:anywhere]">{change.name}</span>
                    {(!(deleting || restoring) || noun === "item") && <span className="shrink-0">{kindNames[change.kind]}</span>}
                  </div>
                  {decision === "accept" && !sameDestination && (
                    <Destination change={change} deleting={deleting} />
                  )}
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
      {later && <p>{later}</p>}
      {sleeping.length > 0 && <p>{offlineUpdate(sleeping)}</p>}
      {decision === "accept" && <p>{count === 1 ? "Undo this change in History." : "You can undo these one at a time in History."}</p>}
      {decision === "keepLocal" && <p>To bring a file back, open its machine and choose Review again.</p>}
    </Confirm>
  );
}

function changeSummary(change: Change, index: Index) {
  const origin = machineName(change.machine, index);
  if (change.request) return `Waiting for ${origin}`;
  if (change.origin === "found" && change.inLibrary) return `Different copy on ${origin}`;
  if (isRemoval(change)) return `Deleted on ${origin}`;
  if (change.removesSkill) return `SKILL.md deleted on ${origin}`;
  return `${change.inLibrary ? "Edited" : "New"} on ${origin}`;
}

const detailWords = (change: Change, index: Index) =>
  `${kindNames[change.kind]} · ${changeSummary(change, index)}`;

function ChangeRow({
  scope,
  options,
  change,
  current,
  tick,
}: {
  scope: string | null;
  change: Change;
  current: boolean;
  /** Whether the row is ticked, and how to tick it, where several can be decided at once. */
  tick?: Tick;
  options?: Change[];
}) {
  const hangar = useHangar();
  const tools = change.origin === "found" && emptyLibrary(hangar.overview) && foundBy(change, hangar);
  const names = options && options.length > 1 ? options.map((other) => machineName(other.machine, hangar)) : null;
  const newest = options?.reduce((latest, copy) => Date.parse(copy.since) > Date.parse(latest) ? copy.since : latest, change.since);
  const box = tick && (
    // A shift-click ticks a range, so it mustn't select the text between too.
    <label title={tick.disabled ? switchKind : undefined} onMouseDown={(event) => event.shiftKey && event.preventDefault()} className="grid flex-1 place-items-center select-none">
      <input
        type="checkbox"
        disabled={tick.disabled}
        checked={tick.on}
        onChange={(event) => tick.set(event.currentTarget.checked, event.nativeEvent instanceof MouseEvent && event.nativeEvent.shiftKey)}
        aria-label={`Select ${change.name} from ${machineName(change.machine, hangar)}`}
        className="change-check"
      />
    </label>
  );
  const summary = names && options ? `${sameCopies(options) ? "Same" : "Different"} on ${list(names)}`
    : changeSummary(change, hangar);
  return (
    <PaneRow to={href("changes", change.id, scope)} current={current} lead={box}>
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline justify-between gap-2">
          <span data-link-name title={change.name} className="truncate font-medium">{change.name}</span>
          <Ago at={newest ?? change.since} short className="shrink-0 text-xs text-faint" />
        </span>
        <span className="line-clamp-2 text-caption text-muted [overflow-wrap:anywhere]" title={summary}>
          <span className="sr-only">{kindNames[change.kind]} · </span>{summary}
          {tools && !names && !change.held && !change.request && ` · ${tools}`}
        </span>
        {change.stale && !change.request && !options && (
          <span className="block text-caption text-warn">Newer version in library</span>
        )}
      </span>
    </PaneRow>
  );
}

type Decision = keyof Pick<Api, "accept" | "acceptSeparate" | "discard" | "keepLocal">;

interface Action {
  label: string;
  icon: LucideIcon;
  solid?: boolean;
  decision: Decision;
  done: (overview: Overview) => ReactNode;
  /** Set when the action should ask first. */
  confirm?: { title: string; body: ReactNode };
  /** Who gets each copy, shown beside the choice. */
  says?: string;
}

function onlyLocalExtras(change: Change) {
  const [copy, library] = change.version.split(":");
  return change.incomplete && copy === library;
}

const needsReaders = (change: Change) =>
  change.kind === "instructions" && !change.inLibrary && change.origin === "edit" &&
  !change.reaches.length && !change.localTargets.length && !change.liveOn.length;

/** The decisions open for a change, worded for what each one does to it. */
function actionsFor(change: Change, origin: string, hangar: Hangar): Action[] {
  const index = hangar;
  const removal = isRemoval(change);
  const result = replacement(change, index);
  const name = <strong>{change.name}</strong>;
  const stillWaiting = (overview: Overview) => overview.changes.some((other) => other.id === change.id);
  // Where it goes once accepted, as the detail said: "macbook gets review within a minute."
  const reach = (what: string, verb?: "get" | "leave") =>
    arrivalWords([change], what, index, hangar.now, hangar.overview.checkedAt, verb) || `No other machine gets ${what}.`;

  const accept = (label: string, done: ReactNode, confirm?: Action["confirm"], solid = true): Action => ({
    label,
    icon: removal || change.removesSkill ? Trash2 : Check,
    solid,
    decision: "accept",
    done: () => done,
    confirm:
      confirm ??
      (change.stale
        ? removal
          ? {
              title: "Delete the newer version from the library?",
              body: (
                <>
                  {origin} deleted an older version of {name}. This also deletes the newer version in the library.
                  {whereSentence(change, index, hangar.now, hangar.overview.checkedAt)} You can undo this in History.
                </>
              ),
            }
          : {
              title: `${label} and replace the newer version?`,
              body: (
                <>
                  {origin} edited an older version of {name}. {whereSentence(change, index, hangar.now, hangar.overview.checkedAt)} You can undo this in History.
                </>
              ),
            }
        : undefined),
  });

  const discard = (label: string, icon: LucideIcon, confirm: Action["confirm"]): Action => ({
    label,
    icon,
    decision: "discard",
    done: (overview) => {
      const sent = stillWaiting(overview);
      if (removal) return sent ? `Sent to ${origin}.` : <>Restored. {origin} has the library's version of {name} again.</>;
      if (change.origin === "found") {
        if (result) return sent
          ? `${origin} will back up and remove its copy at the next sync. ${result.effect}`
          : `${origin} saved its copy in backup.zip and removed it. ${result.effect}`;
        return sent
          ? `Sent. ${origin} saves its copy to backup.zip and switches to the library's version when it next checks in.`
          : <>Done. {origin} now has the library's version of {name}. Its copy is in backup.zip.</>;
      }
      if (!change.inLibrary) {
        return sent
          ? <>{origin} saves {name} to backup.zip and removes it when it next checks in.</>
          : <>Discarded. {name} is gone from {origin}, and a copy is in backup.zip.</>;
      }
      return sent
        ? `${origin} saves the edit to backup.zip and goes back to the library's version when it next checks in.`
        : <>Discarded. {origin} is back on the library's version of {name}. The edit is in backup.zip.</>;
    },
    confirm,
  });

  const keepLocal: Action = {
    label: `Keep local on ${origin}`,
    icon: HardDrive,
    decision: "keepLocal",
    done: (overview) =>
      stillWaiting(overview)
        ? <>{origin} will keep {name} when it next checks in.</>
        : <>Kept {name} in {foundBy(change, index) || "its original tools"} on {origin}.</>,
  };

  if (change.request) return [];
  if (change.origin === "edit") {
    const discardEdit = removal
      ? discard(`Restore on ${origin}`, Undo2, {
          title: `Restore ${change.name} on ${origin}?`,
          body: <>{origin} saves any staged Git edits in backup.zip before restoring {name} from the library.</>,
        })
      : discard(change.stale && change.inLibrary ? "Use library copy" : "Discard change", Undo2, {
          title: change.stale && change.inLibrary ? `Use the library copy on ${origin}?` : "Discard this change?",
          body: change.inLibrary ? (
            <>
              {origin} goes back to the library's version of {name}. It saves the edit to backup.zip first.
            </>
          ) : (
            <>
              {name} is removed from {origin}. A copy goes to backup.zip first.
            </>
          ),
        });
    const accepted = !removal
      ? needsReaders(change)
        ? <>Added {name}. <a href={href("library", "rules")} className="underline underline-offset-4">Choose who reads it</a></>
        : `Accepted. ${reach(change.name)}`
      : change.kind === "settings"
        ? `Deleted. ${change.name} is out of the library. Keys it set stay in each tool's settings file.`
        : `Deleted. ${arrivalWords([change], change.name, index, hangar.now, hangar.overview.checkedAt, "leave") || `${change.name} is out of the library.`}`;
    if (change.held) return [discardEdit];
    if (change.removesSkill) {
      const publish = accept("Remove skill", "Skill removed. The other files stayed in the library.", {
        title: `Remove ${change.name}?`,
        body: <>
          {change.stale && "This replaces a newer version of the skill. "}
          {whereSentence(change, index, hangar.now, hangar.overview.checkedAt)} You can undo this in History.
        </>,
      }, false);
      return [discardEdit, publish];
    }
    const label = removal ? "Delete from library" : change.stale ? `Use ${origin}'s copy` : "Accept change";
    const confirm = removal && !change.stale ? {
      title: `Delete ${change.name} from the library?`,
      body: <>{whereSentence(change, index, hangar.now, hangar.overview.checkedAt)} You can undo this in History.</>,
    } : undefined;
    const publish = accept(label, accepted, confirm, !change.stale && !removal);
    return [discardEdit, publish];
  }
  if (change.held) return [keepLocal];
  if (!change.inLibrary) {
    return [keepLocal, accept("Add to library", `Added. ${reach(change.name)}`)];
  }
  const says = choiceWords(change, index);
  const separate: Action = {
    label: "Add as a separate file",
    says: says.separate,
    icon: FilePlus2,
    decision: "acceptSeparate",
    done: () =>
      `Added as its own file. Only ${foundBy(change, index)} on ${origin} ${change.liveOn.length > 1 ? "read" : "reads"} it.`,
  };
  const replace = result ? discard(result.label, Trash2, {
      title: `Remove ${change.name} from ${origin}?`,
      body: <>{origin} saves its own copy in backup.zip before removing it. {result.effect}</>,
    }) : discard("Use library copy", Undo2, {
      title: `Use the library copy on ${origin}?`,
      body: <>{origin} saves its copy of {name} in backup.zip before switching. Other machines keep their copies.</>,
    });
  if (onlyLocalExtras(change)) return [keepLocal, replace];
  return [
    replace,
    accept(`Use ${origin}'s copy`, `Accepted. ${reach(`${origin}'s ${change.name}`)}`, {
      title: `Replace ${change.name} in the library?`,
      body: <>{whereSentence(change, index, hangar.now, hangar.overview.checkedAt)} You can undo this in History.</>,
    }, false),
    ...(change.kind === "instructions" ? [separate] : []),
    { ...keepLocal, says: says.keep },
  ];
}

function Changed({ onClose }: { onClose: () => void }) {
  return (
    <Dialog title="The files changed" onClose={onClose}>
      <p role="alert" className="px-5 pt-2 text-muted">Nothing was decided. Review the latest copies before choosing.</p>
      <div className="flex justify-end p-5"><Button onClick={onClose}>Back to Changes</Button></div>
    </Dialog>
  );
}

/** A label with a long machine name in it. The name gives way first, so the rest of the label still shows on a phone. */
function Squeezed({ label, name, short }: { label: string; name: string; short?: string }) {
  if (label === "Use library copy") return <span>Use library<span className="max-[380px]:hidden"> copy</span></span>;
  const at = label.indexOf(name);
  if (at < 0) return <span className="truncate">{label}</span>;
  return (
    <>
      {short && <span className="min-[380px]:hidden">{short}</span>}
      <span className={cx("flex min-w-0 whitespace-pre", short && "max-[380px]:hidden")}>
        <span>{label.slice(0, at)}</span>
        <span className="truncate">{name}</span>
        <span className={label.endsWith("'s copy") ? "max-[380px]:hidden" : ""}>{label.slice(at + name.length)}</span>
      </span>
    </>
  );
}

function ChangeDetail({ change, options, picked, selecting, tick, guarded, guard, scope }: {
  scope: string | null;
  guarded: boolean;
  guard: (id?: string) => void;
  change: Change;
  options: Change[];
  picked: boolean;
  selecting: boolean;
  tick?: Tick;
}) {
  const hangar = useHangar();
  const { api, act, busy, offline, machines, now } = hangar;
  const machine = machines.get(change.machine);
  const origin = machine?.name ?? change.machine;
  // Keyed on the version too, so an edit made while the owner reads brings the new diff.
  const diff = useLoaded(change.held ? "" : `${change.id}@${change.version}`, () =>
    change.held ? Promise.resolve({ files: [] }) : api.changeDiff(change),
  );
  // The change as it was when its dialog opened, so a newer version is refused rather than decided unseen.
  const [asking, setAsking] = useState<{ action: Action; change: Change; head: string } | null>(null);
  const head = hangar.overview.history[0]?.commit ?? "";
  const actions = selecting ? [] : actionsFor(change, origin, hangar);
  const ready = autoSoon(change, hangar);
  const match = options.length > 1 && sameCopies(options);
  const small = useMedia("(width < 40rem)");
  const chooseSource = match || (small && options.length > 2);
  const run = (action: Action, decided: Change, reviewed = head) =>
    act((api) => api[action.decision]([decided], reviewed), (next) => {
      guard(moveOnFrom([change], hangar.overview, next));
      return action.done(next);
    }).then(() => setAsking(null));
  const lastSeen = machine ? ago(machine.seenAt, now) : "a while ago";
  // Sending a request empties the action bar, so its pressed button goes too.
  // Picking the change that already shows doesn't open it again, so being picked is checked too.
  const heading = useFocusWhenLost(`${change.request} ${picked}`);
  // A note says why a change waits for a person. It isn't a failure to fix.
  const notes = change.checks.filter((check) => !check.ok && noteChecks.has(check.name));
  // Once a decision is sent, a failed check no longer asks anything of the owner.
  const secret = change.held && change.checks.find((check) => check.name === "secrets" && !check.ok);
  const failed = change.request
    ? []
    : change.checks.filter((check) => !check.ok && check !== secret && check.name !== "stale" && !noteChecks.has(check.name));
  const extras = onlyLocalExtras(change);
  const sided = change.origin === "found" && change.inLibrary && !change.held && !change.request && !extras;
  const compare = sided || (change.stale && change.inLibrary && !isRemoval(change) && !change.held && !change.request);
  const multiple = options.length > 1;
  const matchingNew = match && options.every((copy) => copy.origin === "found" && !copy.inLibrary);
  const matchingTargets = matchingNew ? delivery(change, hangar) : "";
  const locationOnDisk = change.origin === "found" && (change.kind === "instructions" || change.held)
    ? filesOnDisk(change, hangar) : "";
  const paths = locationOnDisk
    ? <p className="text-sm text-muted">{!change.held && `On ${origin} `}<code className="select-all text-fg">{locationOnDisk}</code></p> : null;
  const otherCopies = options.filter((copy) => copy !== change && !change.reaches.includes(copy.machine))
    .map((copy) => machineName(copy.machine, hangar));
  const disabled = busy || offline || guarded || diff.status !== "ready";

  // ⌘↵ or Ctrl+↵ takes the main action, the same as pressing its button.
  const main = actions.find((action) => action.solid);
  useEffect(() => {
    if (!main) return;
    const onKey = (event: KeyboardEvent) => {
      if (!isMainKey(event) || event.repeat || busy || offline || guarded || diff.status !== "ready") return;
      // An open dialog is about something else, even one a narrower window hides.
      if (document.querySelector("dialog[open]")) return;
      // A focused link opens in a new tab on these keys, so it keeps them, and the list's checkboxes and
      // buttons are about other changes. The row of the open change is where focus rests after picking
      // it, so there the keys take the action.
      const target = event.target instanceof Element ? event.target : null;
      const link = target?.closest("a[href]");
      if (target?.closest("select")) return;
      if (!link?.matches("[data-row] a[aria-current]") && (link || target?.closest("[data-list]"))) return;
      // Only a change the owner can see is decided: a tablet showing the list keeps the pane hidden.
      if (currentRoute().item !== change.id) return;
      const button = document.querySelector<HTMLButtonElement>("[data-main-action]");
      if (!button?.checkVisibility()) return;
      event.preventDefault();
      button.click();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [main, busy, offline, guarded, diff.status, change.id]);

  const result = replacement(change, hangar);
  const afterDiff = small && compare && !change.stale;
  const outcomes = !change.request && !change.held && (
    <div className="max-w-[65ch] space-y-1 text-pretty max-sm:text-sm">
      {options.some((copy) => copy.unverified) && <p className="text-muted">
        An older report shows the files, but it can't confirm that the whole folder will sync.
      </p>}
      {change.incomplete && <p className="text-warn">
        {extras ? "The regular files match." : "Only regular files can go in the library."} {origin} also has links or special files outside this preview.
      </p>}
      {(compare || extras) && (result
        ? <p>Removing the local copy saves it in backup.zip first. {result.effect}</p>
        : <p>Use the library copy to back up and replace {origin}'s copy.</p>)}
      {extras ? null : matchingNew ? (
        <p>Adding this file keeps the copies in sync. {matchingTargets && `Hangar shares it with ${matchingTargets}.`} {offlineUpdate(arrivals([change], hangar, now, hangar.overview.checkedAt).away)}</p>
      ) : needsReaders(change) ? (
        <p>After accepting, <a className="underline underline-offset-4" href={href("library", "rules")}>choose who reads it</a> in Library.</p>
      ) : <p className={compare && change.stale ? "text-warn" : undefined}>{whereSentence(change, hangar, now, hangar.overview.checkedAt)}</p>}
      {!extras && <Destination change={change} />}
      {match && !compare && (
        <p className="text-sm text-muted">{matchingNew
          ? `If you keep ${origin}'s copy local, the others stay in Changes.`
          : `${isRemoval(change) ? "Restore" : "Discard"} affects only ${origin}.`}</p>
      )}
      {!match && otherCopies.length > 0 && <p className="text-sm text-muted">
        {otherCopies.length > 3 ? plural(otherCopies.length, "other machine") : list(otherCopies)}{" "}
        {otherCopies.length === 1 ? "will keep its own copy." : "will keep their own copies."}
      </p>}
    </div>
  );

  return (
    <article className="flex min-w-0 flex-1 flex-col [overflow-wrap:anywhere]">
      <div className={cx("mx-auto w-full max-w-[60rem] px-4 pt-1 sm:px-8 sm:pt-7",
        change.held ? "pb-2" : "flex-1 pb-[calc(2.5rem+var(--toast-over,0px))]")}>
        <a
          href={href("changes", undefined, scope)}
          className="-ml-1 mb-1 inline-flex min-h-11 sm:mb-4 items-center gap-1.5 rounded-md px-1.5 text-sm text-muted hover:bg-hover hover:text-fg lg:hidden"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          {scope ? `Changes on ${origin}` : "All changes"}
        </a>
        <header className="flex items-start gap-4">
          <div className="min-w-0 pt-0.5">
            <h2
              ref={heading}
              tabIndex={-1}
              className="text-xl font-semibold tracking-[-0.01em] outline-none [overflow-wrap:anywhere]"
            >
              {change.name}
            </h2>
            <p className="text-muted">
              {multiple ? <><span className="max-sm:hidden">{kindNames[change.kind]} · </span>{match ? "Matching copies" : "Compare copies"}</> : detailWords(change, hangar)}
              <span className="whitespace-nowrap text-faint">
                {" · "}
                <Ago at={change.since} short />
              </span>
            </p>
          </div>
        </header>

        <div className="mt-2 space-y-2 sm:mt-5 sm:space-y-4">
          {selecting && (
            <div className="flex items-center justify-between gap-2 text-sm lg:hidden">
              {tick ? (
                <label className="flex min-h-11 items-center gap-2 font-medium">
                  <input type="checkbox" checked={tick.on} onChange={(event) => tick.set(event.currentTarget.checked)} className="change-check" />
                  Include this file in the selection
                </label>
              ) : "Clear the selection to review this file."}
            </div>
          )}
          {chooseSource && (
            <label className="flex min-h-10 max-w-full items-center gap-2 text-sm text-muted">
              <span className="shrink-0">{match ? "Review copy on" : "Compare with"}</span>
              <select aria-label="Choose a machine" value={change.id}
                onChange={(event) => {
                  const copy = options.find(({ id }) => id === event.currentTarget.value);
                  if (copy) location.hash = href("changes", copy.id, copy.machine === scope ? scope : null);
                }}
                className="min-h-10 min-w-0 truncate rounded-md border border-line-strong bg-panel px-2 font-medium text-fg">
                {options.map((copy) => <option key={copy.id} value={copy.id}>{machineName(copy.machine, hangar)}</option>)}
              </select>
            </label>
          )}
          {multiple && !chooseSource && (
              <div className="flex flex-wrap gap-1.5" role="group" aria-label="Choose a copy to compare">
                {options.map((copy) => (
                  <a
                    key={copy.id}
                    href={href("changes", copy.id, copy.machine === scope ? scope : null)}
                    aria-current={copy === change ? "true" : undefined}
                    className="inline-flex min-h-11 max-w-full items-center gap-2 rounded-lg lg:min-h-9 bg-transparent px-3 py-1.5 text-sm text-muted hover:bg-hover hover:text-fg aria-[current]:bg-selected aria-[current]:font-medium aria-[current]:text-fg"
                  >
                    {copy === change && <Check aria-hidden="true" className="size-4 shrink-0" />}
                    <span className="[overflow-wrap:anywhere]">{machineName(copy.machine, hangar)}</span>
                  </a>
                ))}
              </div>
          )}
          {(!sided || selecting || !multiple) && paths}
          {!afterDiff && outcomes}
          {sided && !selecting && (
            <details key={tickKey(change)} className="group max-w-[65ch] text-sm">
              <summary className="flex min-h-11 w-fit items-center gap-1 hover:underline">
                <ChevronRight aria-hidden="true" className="size-4 shrink-0 group-open:rotate-90" />
                <span className="font-medium">Keep local{change.kind === "instructions" && " or add as a separate file"}</span>
              </summary>
              {multiple && paths}
              {actions.slice(2).map((action) => (
                <button key={action.decision} type="button" disabled={disabled} onClick={() => void run(action, change)}
                  className="block min-h-11 w-full border-t border-line py-2 text-left hover:bg-hover disabled:opacity-60">
                  <span className="block font-medium underline underline-offset-4">{action.label}</span>
                  <span className="block text-muted">{action.says}</span>
                </button>
              ))}
            </details>
          )}
          {change.next.length > 0 && <p className="max-w-[65ch] text-pretty">{nextSentence(change, hangar)}</p>}
          {change.request && (
            <div className="max-w-[65ch] space-y-2">
              <p>{origin} will {change.request === "keep-local" ? "keep its own copy"
                : isRemoval(change) ? "restore the library copy"
                : result ? "back up and remove its copy"
                : change.origin === "found" || change.inLibrary
                  ? "back up its copy and switch to the library copy"
                  : `back up and remove ${change.name}`} when it next checks in.{change.request === "discard" && result && ` ${result.effect}`}</p>
              <a href={href("machines", change.machine)} className="inline-flex min-h-11 items-center gap-1 text-sm font-medium hover:underline">
                {machine?.problems.length
                  ? <span className="text-bad">{machine.problems[0]}</span>
                  : `${origin} · Last seen ${lastSeen}`}
                <ChevronRight aria-hidden="true" className="size-4 shrink-0" />
              </a>
            </div>
          )}
          {change.held && !change.request && (
            <div className="flex max-w-[65ch] items-start gap-2.5">
              <ShieldAlert aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-warn" />
              <div className="space-y-2">
                <p>{secret ? secret.detail : `Check this file on ${origin} for secrets before sharing it.`}</p>
                <p className="text-sm text-muted">Hangar checks again after you edit the file.</p>
              </div>
            </div>
          )}
          {ready && <p>Auto mode accepts this after 30 seconds without edits.</p>}

          {change.stale && !compare && !change.request && (
            <p className="flex max-w-[65ch] items-start gap-2 text-warn">
              <Clock aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              <span>{isRemoval(change) ? "This also deletes the newer library copy." : `Using ${origin}'s copy replaces a newer version in the library.`}</span>
            </p>
          )}
          {(notes.length > 0 || failed.length > 0) && (
            <div className="space-y-1.5">
              {notes.map((check) => (
                <p key={check.name} className="flex items-start gap-2">
                  <Info aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted" />
                  <span>
                    <span className="sr-only">Note: </span>
                    {check.detail}
                  </span>
                </p>
              ))}
              {failed.map((check) => (
                <p key={check.name} className="flex items-start gap-2">
                  <CircleX aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-bad" />
                  <span>
                    <span className="sr-only">Failed: </span>
                    {check.detail}
                  </span>
                </p>
              ))}
            </div>
          )}
        </div>

        {!change.held && (
          <div className="mt-3 sm:mt-5">
            {(sided || change.stale) && (
              <div className="mb-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm font-medium">
                <span className="text-del">− Library</span>
                <span className="text-add">+ {origin}</span>
              </div>
            )}
            <DiffView diff={diff} empty="This change has no file differences to show." />
            {afterDiff && <div className="mt-3">{outcomes}</div>}
          </div>
        )}
      </div>

      {actions.length > 0 && (
        <div
          data-action-bar={change.held ? undefined : true}
          className={cx("flex w-full gap-2 px-4 py-3 sm:px-8", !compare && "flex-wrap",
            change.held ? "mx-auto max-w-[60rem] items-start" : "bottom-(--nav-room) z-10 justify-end border-t border-line bg-panel",
            !change.held && !afterDiff && "sticky",
            actions.length > 1 && "max-sm:grid!",
            matchingNew ? "max-sm:grid-cols-2" : compare ? "max-sm:grid-cols-[auto_minmax(0,1fr)]" : "max-sm:grid-cols-[minmax(0,1fr)_auto]")}
        >
          {actions.slice(0, 2).map((action) => (
            <Button
              key={action.label}
              aria-label={action.decision === "keepLocal" && matchingNew ? `Keep local on ${origin}` : action.label}
              look={action.solid ? "primary" : "secondary"}
              icon={compare ? undefined : action.icon}
              hint={action.solid ? mainKey : undefined}
              data-main-action={action.solid || undefined}
              // A decision waits for the diff of the version it sends, so it lands on what is shown.
              disabled={disabled}
              onClick={() => {
                if (action.confirm) setAsking({ action, change, head });
                else void run(action, change);
              }}
              className={cx("max-w-full",
                compare && "lg:max-xl:px-2!",
                compare && action.decision === "accept" && "min-w-0 shrink!",
                actions.length > 1 && "max-sm:px-2! max-sm:text-sm max-sm:[&_svg]:hidden")}
            >
              <Squeezed label={action.decision === "keepLocal" && matchingNew ? "Keep local" : action.label} name={origin}
                short={action.decision === "keepLocal" && !change.held ? "Keep local"
                  : isRemoval(change) && action.decision === "discard" ? "Restore" : undefined} />
            </Button>
          ))}
        </div>
      )}

      {asking?.action.confirm && (
        tickKey(asking.change) !== tickKey(change) || change.request ? (
          <Changed onClose={() => setAsking(null)} />
        ) : (
          <Confirm title={asking.action.confirm.title} action={asking.action.label}
            onCancel={() => setAsking(null)} onConfirm={() => void run(asking.action, asking.change, asking.head)}>
            <p>{asking.action.confirm.body}</p>
            {asking.action.decision === "accept" && <Destination change={asking.change} />}
          </Confirm>
        )
      )}
    </article>
  );
}
