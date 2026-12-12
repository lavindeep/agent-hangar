import { ArrowLeft, ChevronRight, History as HistoryIcon, Redo2, Search, Undo2 } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { tools } from "../api/client";
import type { Diff, DiffFile, HistoryEntry, RuleChange } from "../api/types";
import { DiffView } from "../components/DiffView";
import { PaneHeader, PaneRow, TwoPane } from "../components/TwoPane";
import { Button, Confirm, Direction, cx, fieldLook } from "../components/ui";
import { currentRoute, href, moveOn, noteFollow, useFocusWhenLost, useHangar, useLoaded, useMedia } from "../lib/hangar";
import { list, machineName, parseSelector, plural, targetLabel, toolNames, type Index } from "../lib/words";

const day = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", year: "numeric" });
const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const rowTime = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const fullTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short", hourCycle: "h23" });

function itemName(item: string) {
  if (item === "hangar.toml") return "Library setup";
  return item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1) ?? item;
}

function describeItem({ first, subject, items, kind }: HistoryEntry) {
  if (first) return { title: "Library", label: "Started" };
  const item = items.find((path) => path !== "hangar.toml") ?? items[0];
  if (kind === "accept") {
    const label = subject.startsWith("Delete ") ? "Deleted" : subject.startsWith("Add ") ? "Added" : "Accepted";
    return { title: item ? itemName(item) : subject, label };
  }
  if (kind === "rollback") return { title: item ? itemName(item) : "Library change", label: "Reversal" };
  if (kind === "assign") {
    const assigned = /^Set instructions for (.+) to (.+)$/.exec(subject);
    if (assigned?.[1]) return { title: assigned[1], label: `Assigned ${assigned[2]}` };
    const defaults = /^Set the default instructions to (.+)$/.exec(subject);
    if (defaults) return { title: "Default instructions", label: `Assigned ${defaults[1]}` };
    const cleared = /^Clear the instructions set for (.+)$/.exec(subject);
    if (cleared?.[1]) return { title: cleared[1], label: "Removed instructions rule" };
    const limit = /^Limit (.+?) to (.+)$/.exec(subject);
    if (limit?.[1]) return { title: limit[1], label: `Limited to ${limit[2]}` };
    const send = /^Send (.+) everywhere$/.exec(subject);
    if (send?.[1]) return { title: send[1], label: "Sent everywhere" };
    if (subject.startsWith("Switch to ")) return { title: "Library mode", label: subject.replace("Switch", "Switched") };
    if (subject.startsWith("Change who reads ")) return { title: subject.slice("Change who reads ".length), label: "Changed assignment" };
  }
  return { title: subject, label: "" };
}

/** A rollback can refer to an entry outside recent history. Only name a known undo or redo. */
function describeHistory(history: HistoryEntry[], machines: Index["machines"]) {
  const actions = new Map<string, { action: "change" | "undo" | "redo"; original: HistoryEntry }>();
  for (const entry of history.toReversed()) {
    if (entry.kind !== "rollback") {
      actions.set(entry.commit, { action: "change", original: entry });
    } else if (entry.rollbackOf) {
      const previous = actions.get(entry.rollbackOf);
      if (previous) {
        actions.set(entry.commit, { action: previous.action === "undo" ? "redo" : "undo", original: previous.original });
      }
    }
  }
  return history.map((entry) => {
    const { action, original } = actions.get(entry.commit) ?? {};
    const source = original ?? entry;
    const item = describeItem(source);
    const machine = source.machine && machines.get(source.machine)?.name;
    const origin = machine ?? /^(?:Accept|Add|Start the library)\b.* from (.+)$/.exec(source.subject)?.[1]
      ?? /^Delete .+, as (.+) did$/.exec(source.subject)?.[1] ?? source.machine;
    const auto = entry.by === "auto mode";
    const owner = entry.by === "you";
    const reversal = action === "undo" || action === "redo";
    const verb = reversal ? (action === "undo" ? "Undo" : "Redo") : item.label;
    let label = verb;
    if (reversal) {
      const what = source.kind === "assign" ? "a rule change" : "a change";
      const past = action === "undo" ? "undid" : "redid";
      label = [owner ? `You ${past} ${what}` : `${verb} of ${what}`, origin].filter(Boolean).join(" from ");
    } else if (entry.kind === "accept") {
      const prefix = auto ? "Auto" : owner ? "You" : "";
      const result = verb === "Deleted" ? "accepted a deletion" : `${verb.toLowerCase()} this`;
      const text = prefix ? `${prefix} ${origin ? result : verb.toLowerCase()}` : verb;
      label = origin ? `${text} from ${origin}` : text;
    } else if (owner && entry.kind === "assign" && verb.startsWith("Assigned ")) {
      label = `You assigned ${verb.slice(9)}`;
    } else if (entry.first && origin) {
      label = `Library created on ${origin}`;
    }
    const status = entry.rolledBack ? action === "undo" ? "Redone" : "Undone" : "";
    const search = [
      item.title, label, verb, origin, status, entry.by, auto ? "automatic" : owner ? "owner manual" : "", entry.commit, source.machine,
      entry.kind, ...entry.items, source.subject,
    ].join(" ").toLowerCase();
    const at = Date.parse(entry.at);
    const time = Number.isFinite(at) ? { day: day.format(at), clock: clock.format(at), short: rowTime.format(at), full: fullTime.format(at) } : null;
    return { ...entry, action, original, title: item.title, label, status, search, time };
  });
}

type HistoryChange = ReturnType<typeof describeHistory>[number];

function ruleLabel(target: string, index: Index) {
  if (target === "default") return "Default for all tools";
  const rule = parseSelector(target);
  if (rule?.scope === "machine") return `Every tool on ${machineName(rule.key, index)}`;
  if (rule?.scope === "target") return targetLabel(rule.key, index);
  const tool = tools.find((name) => name === rule?.key);
  return tool ? `${toolNames[tool]} on every machine` : target;
}

function instructionRules(diff: Diff) {
  return diff.instructions ? [diff.instructions, ...(diff.additionalRules ?? [])] : [];
}

function ruleValue(rule: RuleChange, file: string | null) {
  if (file) return file;
  if (rule.inherited !== undefined) return rule.inherited ? `${rule.inherited} (inherited)` : "No instructions file";
  return rule.target === "default" ? "No default" : "No specific rule";
}

function InstructionsChange({ rule, title }: { rule: RuleChange; title: string }) {
  const index = useHangar();
  const target = ruleLabel(rule.target, index);
  return (
    <dl className="grid max-w-[65ch] grid-cols-[auto_1fr] gap-x-6 gap-y-2">
      {target !== title && <>
        <dt className="text-muted">Rule for</dt>
        <dd>{target}</dd>
      </>}
      <dt className="text-muted">Before</dt>
      <dd>{ruleValue(rule, rule.before)}</dd>
      <dt className="text-muted">After</dt>
      <dd className="font-medium">{ruleValue(rule, rule.after)}</dd>
    </dl>
  );
}

/** Undoing an addition removes the item. A skill starts with its SKILL.md. Shared settings stay set. */
function addedItems(entry: HistoryEntry, { files }: Diff) {
  const items = entry.items.filter((item) => item !== "hangar.toml");
  const added = new Set(files.filter((file) => file.status === "added").map((file) => file.path));
  const leaves =
    items.length > 0 &&
    files.every((file) => (file.status === "added" && !file.existingFolder) || file.path === "hangar.toml") &&
    items.every((item) => !item.startsWith("settings/") && added.has(item.startsWith("skills/") ? `${item}/SKILL.md` : item));
  if (!leaves) return null;
  const reassigns = files.some((file) => file.path === "hangar.toml") && items.some((item) => item.startsWith("instructions/"));
  const names = items.map(itemName);
  const [first] = names;
  const label = names.length === 1 && first && first.length <= 40 ? first : plural(names.length, "item");
  return { names, label, reassigns };
}

function matches(query: string) {
  const terms = query.trim().toLowerCase().split(/\s+/);
  return (entry: HistoryChange) => terms.every((term) => entry.search.includes(term));
}

export function History({ selected }: { selected: string | null }) {
  const { overview, machines } = useHangar();
  const [query, setQuery] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const changes = useMemo(() => describeHistory(overview.history, machines), [overview.history, machines]);
  const results = changes.filter(matches(query));
  const byDay = changes.length > 12;
  const picked = changes.find((entry) => entry.commit === selected);
  const shown = selected ? picked : results[0];
  const wide = useMedia("(width >= 64rem)");

  function search(value: string) {
    setQuery(value);
    if (wide) {
      input.current?.closest("[data-list]")?.scrollTo(0, 0);
      moveOn(href("history", changes.find(matches(value))?.commit));
    }
  }

  // A new entry at the top mustn't replace the one being read or its rollback dialog.
  useEffect(() => {
    if (!wide || !shown || picked) return;
    const current = currentRoute();
    if (current.tab === "history" && !current.item) moveOn(href("history", shown.commit));
  }, [wide, picked, shown]);

  if (!shown && selected) {
    return (
      <Direction level="h1" icon={HistoryIcon} title="This change is no longer in recent history">
        <a href={href("history")} className="text-accent underline decoration-line-strong underline-offset-4 hover:decoration-current">View recent history</a>
      </Direction>
    );
  }
  if (!changes.length) {
    return (
      <Direction icon={HistoryIcon} level="h1" title="Nothing accepted yet">
        <p>
          You can review and undo accepted changes here.{" "}
          <a href={href("changes")} className="text-accent underline decoration-line-strong underline-offset-4 hover:decoration-current">View changes</a>
        </p>
      </Direction>
    );
  }

  const panes = (
    <TwoPane
      label="Recent changes"
      picked={picked !== undefined}
      list={
        <>
          <div className="bg-panel pb-2 lg:sticky lg:top-0 lg:z-10">
            <PaneHeader>
              <h1 tabIndex={-1} className="font-semibold outline-none">History</h1>
              <span role="status" className="text-sm text-faint tabular-nums">
                <span aria-hidden="true">{results.length}{results.length !== changes.length && ` of ${changes.length}`}</span>
                <span className="sr-only">{plural(results.length, "matching change")}</span>
              </span>
            </PaneHeader>
            <label className="relative mx-4 mt-3 block">
              <Search aria-hidden="true" className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
              <input
                ref={input}
                type="search"
                aria-label="Search history by item, machine, action or Auto"
                placeholder="File, machine or Auto"
                value={query}
                onChange={(event) => search(event.target.value)}
                className={cx(fieldLook, "w-full pl-9! text-sm")}
              />
            </label>
          </div>
          <ol className="pb-2 lg:[&>li]:scroll-mt-36">
            {results.map((entry, i) => (
              <Fragment key={entry.commit}>
                {byDay && entry.time && results[i - 1]?.time?.day !== entry.time.day && (
                  <li className="sticky top-0 z-1 border-t border-line bg-bg px-4 py-1.5 text-caption font-medium text-muted lg:top-28">{entry.time.day}</li>
                )}
                <PaneRow to={href("history", entry.commit)} current={entry === shown}>
                  <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                    <span className="flex items-baseline justify-between gap-2">
                      <span className="flex min-w-0 items-baseline gap-1.5 text-sm font-medium">
                        {entry.action === "undo" && <Undo2 aria-hidden="true" className="size-4 shrink-0 self-center" />}
                        {entry.action === "redo" && <Redo2 aria-hidden="true" className="size-4 shrink-0 self-center" />}
                        <span data-link-name className="line-clamp-2" title={entry.title}>{entry.title}</span>
                        {entry.status && entry.action === "change" && <span className="text-caption text-muted">{entry.status}</span>}
                      </span>
                      {entry.time && (
                        <time dateTime={entry.at} title={entry.time.full} className="shrink-0 text-caption text-muted tabular-nums">
                          {byDay ? entry.time.clock : entry.time.short}
                        </time>
                      )}
                    </span>
                    <span className="mt-0.5 block text-caption text-pretty text-muted">
                      {entry.by === "auto mode" && entry.label.startsWith("Auto ")
                        ? <><strong className="font-semibold text-fg">Auto</strong>{entry.label.slice(4)}</>
                        : entry.label}
                    </span>
                  </span>
                </PaneRow>
              </Fragment>
            ))}
          </ol>
          {!results.length && (
            <div className="px-4 py-2 text-sm">
              <p>No matching changes</p>
              <button className="min-h-11 underline underline-offset-4" onClick={() => {
                search("");
                input.current?.focus();
              }}>Clear search</button>
            </div>
          )}
        </>
      }
      detail={shown && (wide || picked) && (
        <EntryDetail key={shown.commit} entry={shown} changes={changes} wide={wide} />
      )}
    />
  );
  return <div className="contents lg:[&>div]:grid-cols-[clamp(18rem,35%,22rem)_minmax(0,1fr)]">{panes}</div>;
}

function RelatedChange({ entry, earlier = false }: { entry: HistoryChange; earlier?: boolean }) {
  const label = earlier
    ? entry.action === "change" ? "View original change" : "View earlier change"
    : entry.action === "redo" ? "View redo" : entry.action === "undo" ? "View undo" : "View reversal";
  return (
    <a
      href={href("history", entry.commit)}
      className="inline-flex min-h-11 items-center text-sm font-medium text-accent underline decoration-line-strong underline-offset-4 hover:decoration-current"
      onClick={(event) => {
        if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) noteFollow();
      }}
    >
      {label}
    </a>
  );
}

function EntryDetail({ entry, changes, wide }: { entry: HistoryChange; changes: HistoryChange[]; wide: boolean }) {
  const { api, overview } = useHangar();
  const diff = useLoaded(entry.commit, () => api.historyDiff(entry.commit));
  // Each reversal has its own patch. On the original, follow the chain to the newest one.
  const latest = entry.original && changes.find((change) => change.original === entry.original);
  const target = latest ?? entry;
  const direct = entry.action === "change" && entry !== target && (target.action === "undo") === entry.rolledBack;
  const heading = useFocusWhenLost(target.commit);
  const earlier = changes.find((change) => change.commit === entry.rollbackOf);
  const later = latest !== entry ? latest : undefined;
  const data = diff.status === "ready" ? diff.value : null;
  const action = !entry.first && !target.rolledBack && (direct ? (
    <RelatedAction key={target.commit} entry={target} />
  ) : entry === target && (
    <UndoChange key={`${overview.history[0]?.commit}:${entry.action}`} entry={entry} data={data} />
  ));
  const setup = data?.files.length === 1 && data.files[0]?.path === "hangar.toml";
  const summary = setup && entry.kind === "assign" ? setupSummary(entry.subject) : null;
  const collapse = setup && (summary || (data.instructions && entry.original?.kind === "assign"));
  const files = data && !data.files.length && (entry.first || data.instructions) ? null : (
    <DiffView diff={diff} empty="There is no file preview for this change." />
  );

  return (
    <article className="flex min-w-0 flex-1 flex-col [overflow-wrap:anywhere]">
      <div className="mx-auto w-full max-w-[60rem] flex-1 px-4 pt-4 pb-[calc(2.5rem+var(--toast-over,0px))] sm:px-8 sm:pt-7 lg:max-xl:px-5">
        {!wide && (
          <div className="mb-3 flex flex-wrap items-center justify-between gap-x-2">
            <a href={href("history")} className="-ml-1 inline-flex min-h-11 items-center gap-1.5 rounded-md px-1.5 text-sm text-muted hover:bg-hover hover:text-fg">
              <ArrowLeft aria-hidden="true" className="size-4" />
              All history
            </a>
            {action}
          </div>
        )}
        <header className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-baseline gap-x-3">
              <h2 ref={heading} tabIndex={-1} className="text-xl font-semibold tracking-[-0.01em] outline-none">
                {entry.title}
              </h2>
              {entry.status && <span className="text-sm font-medium text-muted">{entry.status}</span>}
            </div>
            <p className="mt-1 text-sm text-pretty text-muted">
              {entry.label}
              {entry.time && <time dateTime={entry.at} className="mt-0.5 block text-muted">{entry.time.full}</time>}
            </p>
            {entry.action === "change" && entry.rolledBack && !later && (
              <p className="mt-2 text-sm text-muted">The undo is missing from recent history.</p>
            )}
            {(earlier || later) && (
              <div className="flex flex-wrap items-center gap-x-5">
                {earlier && <RelatedChange entry={earlier} earlier />}
                {later && <RelatedChange entry={later} />}
              </div>
            )}
          </div>
          {wide && action}
        </header>

        <div className="mt-3 space-y-4 sm:mt-5">
          {entry.items.length > 1 && (
            <p className="max-w-[65ch]">{entry.first ? "Started with" : "Changed"} {list(entry.items.map(itemName))}.</p>
          )}
          {data && instructionRules(data).map((rule) => <InstructionsChange key={rule.target} rule={rule} title={entry.title} />)}
          {summary && <p className="max-w-[65ch]">{summary}</p>}
          {collapse ? (
            <details className="group/setup">
              <summary className="inline-flex min-h-11 items-center gap-2 rounded-md font-medium text-muted hover:text-fg">
                <ChevronRight aria-hidden="true" className="size-4 group-open/setup:rotate-90" />
                Show changes to hangar.toml
              </summary>
              {files}
            </details>
          ) : files}
        </div>
        <details className="group/id mt-2 text-sm text-faint">
          <summary className="inline-flex min-h-11 items-center gap-2 rounded-md hover:text-fg">
            <ChevronRight aria-hidden="true" className="size-4 group-open/id:rotate-90" />
            Change ID
          </summary>
          <code className="block select-all">{entry.commit}</code>
        </details>
      </div>
    </article>
  );
}

function setupSummary(subject: string) {
  if (subject === "Switch to review mode") return "In review mode, you choose which edits reach the library.";
  if (subject === "Switch to auto mode") return "In auto mode, each machine accepts eligible edits after 30 seconds.";
  if (subject.startsWith("Limit ") || subject.startsWith("Send ")) {
    return "Only the recipients changed.";
  }
  return null;
}

/** The original stays on screen, but the action reverses the latest undo or redo. */
function RelatedAction({ entry }: { entry: HistoryChange }) {
  const { api, overview } = useHangar();
  const diff = useLoaded(entry.commit, () => api.historyDiff(entry.commit));
  if (diff.status === "error") {
    return <Button size="sm" onClick={diff.retry}>Retry preview</Button>;
  }
  return <UndoChange key={overview.history[0]?.commit} entry={entry} data={diff.status === "ready" ? diff.value : null} />;
}

/** Only rules with a known result can promise which file a tool will read. */
function ReverseValues({ before, after, action }: { before: string; after: string; action?: "undo" | "redo" }) {
  const compare = before && after && action;
  return (
    <dl className="grid gap-x-4 text-sm min-[400px]:grid-cols-[auto_minmax(0,1fr)] min-[400px]:gap-y-2">
      {before && <>
        <dt>{compare ? `Before ${action}` : "Remove"}</dt>
        <dd className="whitespace-pre-wrap text-fg">{before}</dd>
      </>}
      {after && <>
        <dt className={before ? "max-[400px]:mt-2" : undefined}>{compare ? `After ${action}` : "Restore"}</dt>
        <dd className="whitespace-pre-wrap text-fg">{after}</dd>
      </>}
    </dl>
  );
}

function patchSide() {
  return { next: NaN, count: 0, places: 0, starts: [] as number[], lines: [] as string[] };
}

/** Reversing a patch removes its additions and restores its deletions. Quote separate sections under their own locations. */
function summarizePatch(patch: string) {
  const remove = patchSide();
  const restore = patchSide();
  let previous = "";
  let blocks = 0;
  let quote = true;
  for (const line of patch.split("\n")) {
    const sign = line.charAt(0);
    if (sign === "\\") continue;
    if (sign === "@") {
      const header = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
      restore.next = Number(header?.[1]);
      remove.next = Number(header?.[2]);
      previous = "";
      continue;
    }
    if (sign !== "+" && sign !== "-") {
      restore.next++;
      remove.next++;
      previous = "";
      continue;
    }
    const side = sign === "+" ? remove : restore;
    if (!previous) blocks++;
    if (sign !== previous) {
      side.places++;
      if (side.places <= 3) side.starts.push(side.next);
    }
    previous = sign;
    side.next++;
    side.count++;
    if (blocks > 1 || side.count > 2 || line.length - 1 > 160) quote = false;
    if (side.count <= 3 && side.places === 1 && line.length <= 161) side.lines.push(line.slice(1) || "[blank line]");
  }
  return { remove, restore, blocks, quote };
}

function lineSummary(side: ReturnType<typeof patchSide>, verb: "Remove" | "Restore", mixed: boolean) {
  const count = `${verb} ${plural(side.count, "line")}`;
  if (!side.starts.every((line) => line > 0)) return `${count}.`;
  if (!mixed) return `${count} starting at line ${side.starts[0]}.`;
  const change = verb === "Remove" ? "added" : "deleted";
  if (side.places > side.starts.length) {
    return `${count} ${change} in ${plural(side.places, "place")}, starting at line ${side.starts[0]}.`;
  }
  return `${count} ${change} at ${side.places === 1 ? "line" : "lines"} ${list(side.starts.map(String))}.`;
}

function ReverseLines({ patch }: { patch: string }) {
  const { remove, restore, blocks, quote } = useMemo(() => summarizePatch(patch), [patch]);
  if (!blocks) return null;
  if (quote) return <ReverseValues before={remove.lines.join("\n")} after={restore.lines.join("\n")} />;
  return (
    <>
      {([["Remove", remove], ["Restore", restore]] as const).map(([verb, side]) => side.count > 0 && (
        <div key={verb}>
          <p>{lineSummary(side, verb, blocks > 1)}</p>
          {side.lines.length === side.count && (
            <p className="font-mono text-caption whitespace-pre-wrap text-fg">{side.lines.join("\n")}</p>
          )}
        </div>
      ))}
    </>
  );
}

function ReverseFile({ file }: { file: DiffFile }) {
  if (file.path === "hangar.toml" && file.patch) {
    const reversed: DiffFile = {
      ...file,
      status: file.status === "added" ? "deleted" : file.status === "deleted" ? "added" : "modified",
      mode: file.mode === "+x" ? "-x" : file.mode === "-x" ? "+x" : "",
      patch: file.patch.replace(/^@@ -([\d,]+) \+([\d,]+) @@/gm, "@@ -$2 +$1 @@")
        .replace(/^[+-]/gm, (sign) => sign === "+" ? "-" : "+"),
    };
    return <DiffView diff={{ status: "ready", value: { files: [reversed] } }} empty="" />;
  }
  return (
    <div className="space-y-1 text-sm">
      <p className="font-medium text-fg">{file.path}</p>
      {file.status === "added" && file.existingFolder ? <p>Remove SKILL.md. Tools stop using this skill. The other files stay in the library.</p>
        : file.status === "added" ? <p>Remove this file from the library.</p>
        : file.status === "deleted" ? <p>Restore this file to the library.</p>
        : file.binary ? <p>Restore the previous binary file.</p>
        : <ReverseLines patch={file.patch} />}
      {file.mode && <p>{file.mode === "+x" ? "Remove permission to run this file." : "Allow this file to run again."}</p>}
    </div>
  );
}

function ReverseRule({ rule, action }: { rule: RuleChange; action?: "undo" | "redo" }) {
  if (!rule.before && !rule.after) return null;
  if (!action || (!rule.before && rule.inherited === undefined)) {
    return <p className="text-sm">{rule.before ? `Assign ${rule.before}.` : `Remove the rule that assigns ${rule.after}.`}</p>;
  }
  return <ReverseValues before={ruleValue(rule, rule.after)} after={ruleValue(rule, rule.before)} action={action} />;
}

function ReversePreview({ data, action, leaving }: { data: Diff; action?: "undo" | "redo"; leaving: boolean }) {
  const index = useHangar();
  const rules = instructionRules(data);
  const files = data.files.filter((file) =>
    !rules.length || file.path !== "hangar.toml" || file.status !== "modified" || file.mode || file.binary);
  return (
    <>
      {files.length > 0 && (
        <ul className={leaving ? "space-y-1" : "space-y-3"}>
          {files.map((file) => (
            <li key={file.path}>
              {leaving && file.status === "added" && file.path !== "hangar.toml"
                ? <span className="text-sm text-fg">{file.path}</span>
                : <ReverseFile file={file} />}
            </li>
          ))}
        </ul>
      )}
      {rules.map((rule) => (
        <div key={rule.target} className="space-y-1">
          <p className="font-medium text-fg">{ruleLabel(rule.target, index)}</p>
          <ReverseRule rule={rule} action={action} />
        </div>
      ))}
    </>
  );
}

function UndoChange({ entry, data }: { entry: HistoryChange; data: Diff | null }) {
  const { act, busy, offline, overview } = useHangar();
  const head = overview.history[0]?.commit;
  const [asking, setAsking] = useState(false);
  const redo = entry.action === "undo";
  const action = redo ? "Redo change" : "Undo change";
  const change = data?.instructions && entry.original?.kind === "assign" ? "rule change" : "change";
  const leaving = asking && data && addedItems(entry, data);
  const laterEdits = asking && overview.history.slice(0, overview.history.findIndex((other) => other.commit === entry.commit))
    .some((other) => other.items.some((item) => entry.items.includes(item)));
  if (data && !data.files.length && !data.instructions) {
    return <span className="text-sm text-muted">No preview available</span>;
  }

  const reverse = () => head &&
    act(
      (client) => client.rollback(entry.commit, head),
      () => leaving ? `Removed ${list(leaving.names)} from the library.` : redo ? "Change redone." : "Change undone.",
    ).then(() => setAsking(false));

  return (
    <>
      <Button size="sm" icon={redo ? Redo2 : Undo2} disabled={busy || offline || !data || !head} onClick={() => setAsking(true)}>
        {redo ? "Redo" : "Undo"}
      </Button>

      {asking && data && (
        <Confirm
          title={leaving ? `Remove ${leaving.label} from the library?` : `${redo ? "Redo the original" : "Undo this"} ${change}?`}
          action={leaving ? "Remove" : action}
          onCancel={() => setAsking(false)}
          onConfirm={() => void reverse()}
        >
          {leaving && (
            <p>
              Each machine backs up the files it gets from the library in <code>backup.zip</code> before removing them. Files you kept local stay in place.
              {leaving.reassigns && " Some tools may lose their instructions file."}
            </p>
          )}
          <ReversePreview data={data} action={laterEdits ? undefined : redo ? "redo" : "undo"} leaving={!!leaving} />
          {overview.machines.length > 1 && <p>Other machines update at their next sync.</p>}
          {entry.items.some((item) => item.startsWith("settings/")) && (
            <p>
              Shared settings stay in each tool. Remove unwanted settings on each machine.
            </p>
          )}
        </Confirm>
      )}
    </>
  );
}
