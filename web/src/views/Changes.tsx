import { useState } from "react";
import type { Api } from "../api/client";
import type { Change, Overview } from "../api/types";
import { DiffView } from "../components/DiffView";
import { Tag } from "../components/Tag";
import { PaneRow, TwoPane } from "../components/TwoPane";
import { Ago, Button, Confirm, Direction, Flag, Waiting } from "../components/ui";
import { href, useHangar, useLoaded } from "../lib/hangar";
import { ago, isAway, kindNames, machineName, plural, whereSentence, type Index } from "../lib/words";

export function Changes({ selected }: { selected: string | null }) {
  const { overview } = useHangar();
  const { changes, mode } = overview;
  const picked = changes.find((change) => change.id === selected);
  const shown = picked ?? changes[0];

  if (!shown) {
    return (
      <Direction title="Every machine matches the library">
        <p>
          When you or an agent edit a skill, an instructions file or a subagent on any machine, the
          change waits here until you accept or discard it.
        </p>
        {mode === "auto" && (
          <p>Auto mode is on, so a change that passes every check is accepted without waiting here.</p>
        )}
      </Direction>
    );
  }

  return (
    <TwoPane
      label="Waiting changes"
      picked={picked !== undefined}
      list={
        <>
          <h1 className="px-4 pt-4 pb-2 text-sm text-soft sm:px-6">
            {mode === "auto"
              ? `Auto mode left ${plural(changes.length, "change")} for you`
              : plural(changes.length, "change waits for you", "changes wait for you")}
          </h1>
          <AddAll />
          <ul>
            {changes.map((change) => (
              <ChangeRow key={change.id} change={change} current={change === shown} />
            ))}
          </ul>
        </>
      }
      detail={<ChangeDetail key={shown.id} change={shown} />}
    />
  );
}

const isNewFile = (change: Change) =>
  change.origin === "found" && !change.inLibrary && !change.held && !change.request;

/** A machine that just joined brings many files of its own. This adds them in one decision. */
function AddAll() {
  const { overview, machines, act, busy } = useHangar();
  const [asking, setAsking] = useState<string | null>(null);
  const groups = [...Map.groupBy(overview.changes.filter(isNewFile), (change) => change.machine)].filter(
    ([, found]) => found.length > 1,
  );
  const asked = groups.find(([machine]) => machine === asking);

  return (
    <>
      {groups.map(([machine, found]) => (
        <p key={machine} className="px-4 pb-2 text-sm sm:px-6">
          <Button look="quiet" disabled={busy} onClick={() => setAsking(machine)}>
            Add all {found.length} from {machines.get(machine)?.name ?? machine} to the library
          </Button>
        </p>
      ))}
      {asked && (
        <AddAllConfirm
          origin={machines.get(asked[0])?.name ?? asked[0]}
          found={asked[1]}
          onCancel={() => setAsking(null)}
          onConfirm={() =>
            void act(
              (api) => api.accept(asked[1]),
              () => `Added. ${plural(asked[1].length, "file")} from ${machines.get(asked[0])?.name ?? asked[0]} are in the library.`,
            ).then(() => setAsking(null))
          }
        />
      )}
    </>
  );
}

function AddAllConfirm({
  origin,
  found,
  onCancel,
  onConfirm,
}: {
  origin: string;
  found: Change[];
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <Confirm
      title={`Add ${plural(found.length, "file")} from ${origin} to the library?`}
      action={`Add all ${found.length}`}
      onCancel={onCancel}
      onConfirm={onConfirm}
    >
      <p>These go into the library and on to your other machines:</p>
      <p className="text-ink">{found.map((change) => change.name).join(", ")}</p>
      <p>Open one first if you want to read it. Each can be rolled back from History.</p>
    </Confirm>
  );
}

const originWords = (change: Change, index: Index) =>
  `${kindNames[change.kind]} ${change.origin === "edit" ? "edited" : "found"} on ${machineName(change.machine, index)}`;

function ChangeRow({ change, current }: { change: Change; current: boolean }) {
  const hangar = useHangar();
  const machine = hangar.machines.get(change.machine);
  return (
    <PaneRow to={href("changes", change.id)} current={current}>
      {machine && <Tag machine={machine} size="sm" away={isAway(machine, hangar.now)} />}
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline justify-between gap-3">
          <span className="truncate font-semibold">{change.name}</span>
          <Ago at={change.since} className="shrink-0 text-sm text-soft" />
        </span>
        <span className="block text-sm text-soft">{originWords(change, hangar)}</span>
        {change.request === "discard" && <Flag>Discard sent, not carried out yet</Flag>}
        {change.request === "keep-local" && <Flag>Staying on that machine, not confirmed yet</Flag>}
        {change.held && <Flag>Held back: it looks like it holds a secret</Flag>}
        {change.stale && <Flag>Would replace a newer accepted version</Flag>}
      </span>
    </PaneRow>
  );
}

interface Action {
  label: string;
  solid?: boolean;
  run: (api: Api) => Promise<Overview>;
  done: (overview: Overview) => string;
  /** Set when the action should ask first. */
  confirm?: { title: string; body: string };
}

/** The decisions open for a change, worded for what each one does to it. */
function actionsFor(change: Change, origin: string): Action[] {
  const decided = [change];
  const stillWaiting = (overview: Overview) => overview.changes.some((other) => other.id === change.id);

  const accept = (label: string, done: string): Action => ({
    label,
    solid: true,
    run: (api) => api.accept(decided),
    done: () => done,
    confirm: change.stale
      ? {
          title: `${label} and replace the newer version?`,
          body: `The accepted version of ${change.name} changed after this edit was made on ${origin}. Accepting replaces that newer version with this one. You can roll it back from History.`,
        }
      : undefined,
  });

  const discard = (label: string, confirm: Action["confirm"]): Action => ({
    label,
    run: (api) => api.discard(decided),
    done: (overview) =>
      stillWaiting(overview)
        ? `Discard sent. ${origin} goes back to the library's version the next time it reports.`
        : `Discarded. ${origin} is back on the library's version of ${change.name}.`,
    confirm,
  });

  const keepLocal: Action = {
    label: `Keep on ${origin} only`,
    run: (api) => api.keepLocal(decided),
    done: (overview) =>
      stillWaiting(overview)
        ? `Sent. ${origin} keeps ${change.name} to itself once it next reports.`
        : `Kept. ${change.name} stays on ${origin} only.`,
  };

  if (change.request) return [];
  if (change.origin === "edit") {
    const discardEdit = discard("Discard edit", {
      title: `Discard the edit to ${change.name}?`,
      body: `${origin} goes back to the accepted version of ${change.name}. The edit is removed from ${origin}.`,
    });
    return change.held ? [discardEdit] : [accept("Accept change", `Accepted. ${change.name} is in the library.`), discardEdit];
  }
  if (change.held) return [keepLocal];
  if (!change.inLibrary) {
    return [accept("Add to library", `Added. ${change.name} is in the library.`), keepLocal];
  }
  const separate: Action = {
    label: "Add as a separate file",
    run: (api) => api.acceptSeparate(decided),
    done: () => `Added. The library holds ${origin}'s file under its own name, for that tool alone.`,
  };
  return [
    accept(`Use ${origin}'s version`, `Accepted. The library now has ${origin}'s version of ${change.name}.`),
    discard("Use the library's version", undefined),
    ...(change.kind === "instructions" ? [separate] : []),
    keepLocal,
  ];
}

function ChangeDetail({ change }: { change: Change }) {
  const hangar = useHangar();
  const { api, act, busy, machines, now } = hangar;
  const machine = machines.get(change.machine);
  const origin = machine?.name ?? change.machine;
  // Keyed on the version too, so an edit made while the owner reads brings the new diff.
  const diff = useLoaded(change.held ? "" : `${change.id}@${change.version}`, () =>
    change.held ? Promise.resolve({ files: [] }) : api.changeDiff(change.id),
  );
  const [asking, setAsking] = useState<Action | null>(null);
  const actions = actionsFor(change, origin);
  const run = (action: Action) => act(action.run, action.done).then(() => setAsking(null));
  const lastSeen = machine ? ago(machine.seenAt, now) : "a while ago";

  return (
    <article className="flex flex-1 flex-col">
      <div className="max-w-[64rem] flex-1 px-4 pt-5 pb-8 sm:px-8">
        <a href={href("changes")} className="mb-4 inline-block font-medium underline decoration-edge underline-offset-4 lg:hidden">
          Back to all changes
        </a>
        <h2 className="text-2xl font-extrabold font-stretch-[90%] [overflow-wrap:anywhere]">{change.name}</h2>
        <p className="mt-1.5 flex items-center gap-2 text-soft">
          {machine && <Tag machine={machine} size="sm" away={isAway(machine, now)} />}
          <span>
            {originWords(change, hangar)}, first seen <Ago at={change.since} />
          </span>
        </p>

        {change.request === "discard" && (
          <Waiting className="mt-5">
            Discard sent to {origin}. It goes back to the library's version the next time it reports.
            It last reported {lastSeen}.
          </Waiting>
        )}
        {change.request === "keep-local" && (
          <Waiting className="mt-5">
            {origin} has been told to keep this to itself. The change leaves this list the next time
            it reports. It last reported {lastSeen}.
          </Waiting>
        )}
        {change.held && (
          <Waiting className="mt-5">
            Agent Hangar did not upload this, because it looks like it holds a secret. Remove the secret
            from the file on {origin}. The change then comes back here with its diff.
          </Waiting>
        )}
        {change.stale && (
          <Waiting className="mt-5">
            The accepted version of {change.name} changed after this edit was made. Accepting
            replaces that newer version with this edit.
          </Waiting>
        )}

        {!change.request && <p className="mt-5 max-w-[62ch] text-lg">{whereSentence(change, hangar, now)}</p>}

        <ul className="mt-5 space-y-1.5">
          {change.checks.map((check) => (
            <li key={check.name} className="flex items-start gap-2.5">
              <CheckMark ok={check.ok} />
              <span className={check.ok ? "text-soft" : "font-medium"}>
                <span className="sr-only">{check.ok ? "Passed: " : "Failed: "}</span>
                {check.detail}
              </span>
            </li>
          ))}
        </ul>

        {!change.held && (
          <div className="mt-7">
            <DiffView diff={diff} empty="This change has no file differences to show." />
          </div>
        )}
      </div>

      {actions.length > 0 && (
        <div className="sticky bottom-0 flex flex-wrap gap-2 border-t border-line bg-surface px-4 py-3 sm:px-8">
          {actions.map((action) => (
            <Button
              key={action.label}
              look={action.solid ? "solid" : "outline"}
              disabled={busy}
              onClick={() => (action.confirm ? setAsking(action) : void run(action))}
            >
              {action.label}
            </Button>
          ))}
        </div>
      )}

      {asking?.confirm && (
        <Confirm
          title={asking.confirm.title}
          action={asking.label}
          onCancel={() => setAsking(null)}
          onConfirm={() => void run(asking)}
        >
          <p>{asking.confirm.body}</p>
        </Confirm>
      )}
    </article>
  );
}

/** A tick for a check that passed and a yellow tag-coloured stop for one that did not. */
function CheckMark({ ok }: { ok: boolean }) {
  return (
    <svg viewBox="0 0 16 16" aria-hidden="true" className="mt-[3px] size-4 shrink-0">
      {ok ? (
        <path d="M3 8.5l3.2 3.2L13 4.8" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" className="text-soft" />
      ) : (
        <>
          <rect width="16" height="16" rx="3" fill="var(--color-attention)" />
          <path d="M8 3.8v5M8 11.6v.6" stroke="var(--color-tag-ink)" strokeWidth="1.9" strokeLinecap="round" />
        </>
      )}
    </svg>
  );
}
