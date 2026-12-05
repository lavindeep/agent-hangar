import { useState } from "react";
import type { HistoryEntry } from "../api/types";
import { DiffView } from "../components/DiffView";
import { Tag } from "../components/Tag";
import { PaneRow, TwoPane } from "../components/TwoPane";
import { Ago, Button, Confirm, Direction, Waiting } from "../components/ui";
import { href, useHangar, useLoaded } from "../lib/hangar";
import { list } from "../lib/words";

const kindWords: Record<HistoryEntry["kind"], string> = {
  accept: "Accepted",
  rollback: "Rolled back",
  assign: "Changed who gets what",
  import: "Imported",
  other: "Changed",
};

export function History({ selected }: { selected: string | null }) {
  const { overview } = useHangar();
  const picked = overview.history.find((entry) => entry.commit === selected);
  const shown = picked ?? overview.history[0];

  if (!shown) {
    return (
      <Direction title="Nothing has been accepted yet">
        <p>
          Each change you accept is listed here with its diff, and you can roll any of them back.
          Accept a change from Changes, or import a skill in Library, to start the history.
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
          <h1 className="sr-only">History</h1>
          <ul>
            {overview.history.map((entry) => (
              <EntryRow key={entry.commit} entry={entry} current={entry === shown} />
            ))}
          </ul>
        </>
      }
      detail={<EntryDetail key={shown.commit} entry={shown} />}
    />
  );
}

function EntryRow({ entry, current }: { entry: HistoryEntry; current: boolean }) {
  const { machines } = useHangar();
  const machine = entry.machine ? machines.get(entry.machine) : undefined;
  return (
    <PaneRow to={href("history", entry.commit)} current={current}>
      {/* Entries that came from no machine keep the same indent as the ones with a tag. */}
      <span className="flex w-[22px] shrink-0 justify-center">
        {machine && <Tag machine={machine} size="sm" />}
      </span>
      <span className="min-w-0 flex-1">
        <span className={entry.rolledBack ? "block font-semibold text-soft line-through" : "block font-semibold"}>
          {entry.subject}
        </span>
        <span className="flex flex-wrap justify-between gap-x-3 text-sm text-soft">
          <span>{entry.rolledBack ? "Rolled back since" : kindWords[entry.kind]}</span>
          <Ago at={entry.at} />
        </span>
      </span>
    </PaneRow>
  );
}

function EntryDetail({ entry }: { entry: HistoryEntry }) {
  const { api, act, busy, machines, overview } = useHangar();
  const diff = useLoaded(entry.commit, () => api.historyDiff(entry.commit));
  const [asking, setAsking] = useState(false);
  const machine = entry.machine ? machines.get(entry.machine) : undefined;
  const isNewest = overview.history[0]?.commit === entry.commit;

  const rollBack = () =>
    act(
      (client) => client.rollback(entry.commit),
      () => "Rolled back. Every machine goes back to the earlier version within a minute.",
    ).then(() => setAsking(false));

  return (
    <article className="flex flex-1 flex-col">
      <div className="max-w-[64rem] flex-1 px-4 pt-5 pb-8 sm:px-8">
        <a href={href("history")} className="mb-4 inline-block font-medium underline decoration-edge underline-offset-4 lg:hidden">
          Back to the history
        </a>
        <h2 className="text-2xl font-extrabold font-stretch-[90%] [overflow-wrap:anywhere]">{entry.subject}</h2>
        <p className="mt-1.5 flex items-center gap-2 text-soft">
          {machine && <Tag machine={machine} size="sm" />}
          <span>
            {kindWords[entry.kind]} <Ago at={entry.at} /> by {entry.by}
            {machine && `, from ${machine.name}`}
          </span>
        </p>
        {entry.items.length > 0 && <p className="mt-4 max-w-[62ch] text-lg">It changed {list(entry.items)}.</p>}
        {entry.rolledBack && (
          <Waiting className="mt-5">
            This was rolled back later, so the machines no longer have it. The rollback is its own
            entry in the list.
          </Waiting>
        )}
        <div className="mt-7">
          <DiffView diff={diff} empty="This entry changed no files." />
        </div>
      </div>

      {!entry.rolledBack && (
        <div className="sticky bottom-0 flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line bg-surface px-4 py-3 sm:px-8">
          <Button disabled={busy} onClick={() => setAsking(true)}>
            Roll back
          </Button>
          <span className="text-sm text-soft">Version {entry.commit}{isNewest && ", the newest"}</span>
        </div>
      )}

      {asking && (
        <Confirm title="Roll back this entry?" action="Roll back" onCancel={() => setAsking(false)} onConfirm={() => void rollBack()}>
          <p>
            Rolling back “{entry.subject}” undoes what it changed in the library, and every machine
            follows within a minute.
          </p>
          {entry.items.some((item) => item.startsWith("settings/")) && (
            <p>
              This entry changed shared settings. A key it added stays set in each tool until you
              remove it on that machine, because Agent Hangar sets keys and never removes one.
            </p>
          )}
          <p>Nothing is erased. The rollback is added to the history, and you can roll it back too.</p>
        </Confirm>
      )}
    </article>
  );
}
