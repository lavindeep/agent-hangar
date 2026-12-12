import {
  ArrowLeft,
  Check,
  GitCommitHorizontal,
  History as HistoryIcon,
  SlidersHorizontal,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { useState } from "react";
import type { Diff, HistoryEntry } from "../api/types";
import { DiffView } from "../components/DiffView";
import { Tag } from "../components/Tag";
import { PaneHeader, PaneRow, TwoPane } from "../components/TwoPane";
import { Ago, Button, Callout, Chip, Confirm, Direction, cx } from "../components/ui";
import { href, useFocusWhenLost, useHangar, useLoaded, type Loaded } from "../lib/hangar";
import { list } from "../lib/words";

const kindWords: Record<HistoryEntry["kind"], string> = {
  accept: "Accepted",
  rollback: "Rolled back",
  assign: "Changed who gets what",
  other: "Changed",
};

const kindIcons: Record<HistoryEntry["kind"], LucideIcon> = {
  accept: Check,
  rollback: Undo2,
  assign: SlidersHorizontal,
  other: GitCommitHorizontal,
};

/** The name the rest of the dashboard uses for a library item: skills/x is x, agents/x.md is x. */
const itemName = (item: string) => item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1) ?? item;

/** The git subject with each item's path swapped for its name, as Changes calls it. */
const title = (entry: HistoryEntry) =>
  [...entry.items]
    .sort((a, b) => b.length - a.length)
    .reduce((subject, item) => subject.replaceAll(item, () => itemName(item)), entry.subject);

/**
 * The names a rollback takes off every machine: the items this entry added to the library. A
 * skill counts as added with its SKILL.md, as the engine counts it. Null for any other entry, for
 * shared settings, whose keys stay set, and while the diff loads. An instructions file added with
 * an edit to hangar.toml was also set as what some tools read, and the rollback undoes that too.
 */
function addedItems(entry: HistoryEntry, diff: Loaded<Diff>) {
  if (diff.status !== "ready") return null;
  const { files } = diff.value;
  const items = entry.items.filter((item) => item !== "hangar.toml");
  const added = new Set(files.filter((file) => file.status === "added").map((file) => file.path));
  const leaves =
    items.length > 0 &&
    files.every((file) => file.status === "added" || file.path === "hangar.toml") &&
    items.every((item) => !item.startsWith("settings/") && added.has(item.startsWith("skills/") ? `${item}/SKILL.md` : item));
  if (!leaves) return null;
  const reassigns = files.some((file) => file.path === "hangar.toml") && items.some((item) => item.startsWith("instructions/"));
  return { names: items.map(itemName), reassigns };
}

export function History({ selected }: { selected: string | null }) {
  const { overview } = useHangar();
  const picked = overview.history.find((entry) => entry.commit === selected);
  const shown = picked ?? overview.history[0];

  if (!shown) {
    return (
      <Direction icon={HistoryIcon} title="Nothing has been accepted yet">
        <p>
          Each change you accept is listed here with its diff, and you can roll any of them back. Accept a change from
          Changes to start the history.
        </p>
      </Direction>
    );
  }

  return (
    <TwoPane
      label="Accepted changes"
      picked={picked !== undefined}
      list={
        <>
          <PaneHeader>
            <h1 tabIndex={-1} className="font-semibold outline-none">
              History
            </h1>
          </PaneHeader>
          <ol className="py-1.5">
            {overview.history.map((entry) => (
              <EntryRow key={entry.commit} entry={entry} current={entry === shown} />
            ))}
          </ol>
        </>
      }
      detail={<EntryDetail key={shown.commit} entry={shown} />}
    />
  );
}

/** What happened as an icon on a tile, with the machine it came from tucked into the corner. */
function EntryTile({ entry, size = "md" }: { entry: HistoryEntry; size?: "md" | "lg" }) {
  const { machines } = useHangar();
  const machine = entry.machine ? machines.get(entry.machine) : undefined;
  const Icon = kindIcons[entry.kind];
  return (
    <span aria-hidden="true" className="relative shrink-0">
      <span
        className={cx(
          "grid place-items-center border border-line bg-raised",
          entry.rolledBack ? "text-faint" : "text-muted",
          size === "lg" ? "size-11 rounded-xl shadow-(--shadow-card)" : "size-8 rounded-lg",
        )}
      >
        <Icon className={size === "lg" ? "size-5" : "size-4"} strokeWidth={1.75} />
      </span>
      {machine && (
        <Tag
          machine={machine}
          size={size === "lg" ? "sm" : "xs"}
          className="absolute -right-1 -bottom-1 ring-2 ring-panel"
        />
      )}
    </span>
  );
}

function EntryRow({ entry, current }: { entry: HistoryEntry; current: boolean }) {
  return (
    <PaneRow id={entry.commit} to={href("history", entry.commit)} current={current}>
      <EntryTile entry={entry} />
      <span className="min-w-0 flex-1">
        <span className={cx("block font-medium [overflow-wrap:anywhere]", entry.rolledBack && "text-faint line-through decoration-faint/60")}>
          {title(entry)}
        </span>
        {/* The subject already starts with what happened, so only a later rollback is added. */}
        <span className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-faint">
          <Ago at={entry.at} />
          {entry.rolledBack && <Chip icon={Undo2}>Rolled back</Chip>}
        </span>
      </span>
    </PaneRow>
  );
}

function EntryDetail({ entry }: { entry: HistoryEntry }) {
  const { api, act, busy, machines } = useHangar();
  const diff = useLoaded(entry.commit, () => api.historyDiff(entry.commit));
  const [asking, setAsking] = useState(false);
  const machine = entry.machine ? machines.get(entry.machine) : undefined;
  const heading = useFocusWhenLost();
  const leaving = addedItems(entry, diff);

  const rollBack = () =>
    act(
      (client) => client.rollback(entry.commit),
      () =>
        leaving
          ? `Rolled back. ${list(leaving.names)} ${leaving.names.length === 1 ? "leaves" : "leave"} every machine within a minute.`
          : "Rolled back. Every machine goes back to the earlier version within a minute.",
    ).then(() => setAsking(false));

  return (
    <article className="flex flex-1 flex-col">
      <div className="mx-auto w-full max-w-[60rem] flex-1 px-4 pt-4 pb-[calc(2.5rem+var(--toast-over,0px))] sm:px-8 sm:pt-7">
        <a
          href={href("history")}
          className="-ml-1 mb-4 inline-flex h-8 items-center gap-1.5 rounded-md px-1.5 text-sm text-muted hover:bg-hover hover:text-fg lg:hidden"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          All history
        </a>
        <header className="flex items-start gap-4">
          <EntryTile entry={entry} size="lg" />
          <div className="min-w-0 pt-0.5">
            <h2
              ref={heading}
              tabIndex={-1}
              className="text-xl font-semibold tracking-[-0.01em] outline-none [overflow-wrap:anywhere]"
            >
              {title(entry)}
            </h2>
            <p className="text-muted">
              {kindWords[entry.kind]} <Ago at={entry.at} /> by {entry.by}
              {machine && `, from ${machine.name}`}
            </p>
          </div>
        </header>

        <div className="mt-6 space-y-4">
          {entry.items.length > 1 && <p className="max-w-[65ch]">It changed {list(entry.items.map(itemName))}.</p>}
          {entry.rolledBack && (
            <Callout icon={Undo2}>
              <p>Rolled back later. The rollback is its own entry.</p>
            </Callout>
          )}
        </div>
        <div className="mt-8">
          <DiffView diff={diff} empty="This entry changed no files." />
        </div>
      </div>

      {!entry.rolledBack && !entry.first && (
        <div
          data-action-bar
          className="sticky bottom-0 z-10 flex flex-wrap items-center justify-end gap-x-4 gap-y-2 border-t border-line bg-panel/85 px-4 py-3 backdrop-blur-md sm:px-8 lg:rounded-b-xl"
        >
          <span title={entry.commit} className="mr-auto font-mono text-xs text-faint">
            {entry.commit.slice(0, 7)}
          </span>
          {/* As in the terminal, the question waits for the diff, since what it says depends on it. */}
          <Button icon={Undo2} disabled={busy || diff.status !== "ready"} onClick={() => setAsking(true)}>
            Roll back
          </Button>
        </div>
      )}

      {asking && (
        <Confirm title="Roll back this entry?" action="Roll back" onCancel={() => setAsking(false)} onConfirm={() => void rollBack()}>
          {leaving ? (
            <p>
              {leaving.names.length === 1 ? `${leaving.names[0]} leaves` : `These leave`} every machine
              {machine && `, ${machine.name} too`}
              {leaving.names.length > 1 && `: ${list(leaving.names)}`}.
              {` Where a tool has ${leaving.names.length === 1 ? "it" : "one"}, the machine saves a copy to backup.zip first.`}
              {leaving.reassigns && " The tools set to read it go back to what the library gave them before, which may be no instructions file."}
            </p>
          ) : (
            <p>
              Rolling back “<span className="text-fg">{title(entry)}</span>” undoes what it changed in the library,
              and every machine follows within a minute.
            </p>
          )}
          {entry.items.some((item) => item.startsWith("settings/")) && (
            <p>
              This entry changed shared settings. A key it added stays set in each tool until you remove it on that
              machine, because Agent Hangar sets keys and never removes one.
            </p>
          )}
          <p>
            {leaving
              ? "You can roll back the rollback later."
              : "Nothing is erased. The rollback is added to the history, and you can roll it back too."}
          </p>
        </Confirm>
      )}
    </article>
  );
}
