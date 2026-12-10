import {
  ArrowLeft,
  Check,
  CircleCheck,
  CircleX,
  Clock,
  Copy,
  FilePlus2,
  HardDrive,
  ListPlus,
  PartyPopper,
  Send,
  ShieldAlert,
  Trash2,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import type { Api } from "../api/client";
import type { Change, Overview } from "../api/types";
import { DiffView } from "../components/DiffView";
import { isMainKey, kindIcons, mainKey } from "../components/icons";
import { Tag } from "../components/Tag";
import { PaneHeader, PaneRow, TwoPane } from "../components/TwoPane";
import { Ago, Button, Callout, Chip, Confirm, cx, Direction } from "../components/ui";
import { currentRoute, href, moveOn, useFocusWhenLost, useHangar, useLoaded, useMedia } from "../lib/hangar";
import {
  ago,
  choiceWords,
  filesOnDisk,
  foundBy,
  isAway,
  isRemoval,
  kindNames,
  list,
  machineName,
  places,
  plural,
  readersOf,
  whereSentence,
  type Index,
} from "../lib/words";

const wideQuery = "(width >= 64rem)";

/**
 * After a decision here takes the open change out of the list, the address moves on: to the next
 * change on a wide screen, or to the list where only one pane fits. It moves only while it still
 * names a decided change, so an owner who opened another one meanwhile stays there.
 */
function moveOnFrom(decided: Change[], next: Overview) {
  const { tab, item } = currentRoute();
  if (tab !== "changes" || !decided.some((change) => change.id === item)) return;
  if (next.changes.some((change) => change.id === item)) return;
  const first = next.changes[0];
  moveOn(first && window.matchMedia(wideQuery).matches ? href("changes", first.id) : href("changes"));
}

export function Changes({ selected }: { selected: string | null }) {
  const hangar = useHangar();
  const { changes, mode, machines } = hangar.overview;
  const open = changes.filter((change) => !change.request);
  const waiting = open.length;
  const picked = changes.find((change) => change.id === selected);
  // The last copy of the named change seen here, to tell a request its machine carried out.
  const lastSeen = useRef<Change>(undefined);
  useEffect(() => {
    if (picked) lastSeen.current = picked;
  });
  // Decisions made here move the address on, so a change it still names that left the list was
  // decided elsewhere, or carried out by its machine. It leaves no buttons behind, so nothing is
  // decided under them unseen.
  const gone = selected !== null && !picked ? goneTitle(selected, hangar) : null;
  const sent = gone && lastSeen.current?.id === selected && lastSeen.current.request ? lastSeen.current : null;
  const reason = sent ? requestSent(sent, hangar) : decidedElsewhere;
  const shown = picked ?? (gone ? undefined : changes[0]);
  // The address names the change on screen, so the page moves on from it and tells when it goes.
  const wide = useMedia(wideQuery);
  useEffect(() => {
    if (!wide || !shown || picked) return;
    const now = currentRoute();
    if (now.tab === "changes" && now.item === null) moveOn(href("changes", shown.id));
  }, [wide, shown, picked]);

  if (changes.length === 0) {
    const behind = machines.filter((machine) => machine.behind).length;
    return (
      <Direction icon={PartyPopper} title="Nothing waits for you">
        {behind > 0 && (
          <p className="text-fg">
            {plural(behind, "machine hasn't", "machines haven't")} caught up with the library yet.{" "}
            <a href={href("machines")} className="text-accent hover:underline">
              Machines
            </a>{" "}
            shows where each one is.
          </p>
        )}
        {gone && (
          <p className="text-fg">
            {gone}. {reason}
          </p>
        )}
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
          <PaneHeader>
            <h1 tabIndex={-1} className="font-semibold outline-none">
              {mode === "auto"
                ? `Auto mode left ${plural(waiting, "change")} for you`
                : waiting === 0
                  ? "Nothing waits for you"
                  : open.every((change) => change.origin === "found")
                    ? plural(waiting, "file from a machine waits for you", "files from your machines wait for you")
                    : plural(waiting, "change waits for you", "changes wait for you")}
            </h1>
          </PaneHeader>
          {gone && (
            <div className="border-b border-line px-4 py-3 lg:hidden">
              <Callout icon={CircleCheck}>
                <p>
                  <strong className="font-medium">{gone}.</strong> {reason}
                </p>
              </Callout>
            </div>
          )}
          <AddAll />
          <ul className="py-1.5">
            {changes.map((change) => (
              <ChangeRow key={change.id} change={change} current={change === shown} />
            ))}
          </ul>
        </>
      }
      detail={
        shown ? (
          <ChangeDetail key={shown.id} change={shown} picked={picked !== undefined} />
        ) : (
          gone && (
            <Direction icon={CircleCheck} title={gone}>
              <p>{reason} Pick another change from the list.</p>
            </Direction>
          )
        )
      }
    />
  );
}

const goneTitle = (id: string, index: Index) => {
  const at = id.indexOf(":");
  const [machine, item] = at < 0 ? ["", id] : [id.slice(0, at), id.slice(at + 1)];
  // Named as the list names it: a subagent goes without its .md.
  const name = item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1);
  return `${name} from ${machineName(machine, index)} no longer waits`;
};

const decidedElsewhere = "It was decided somewhere else, such as another dashboard, a terminal or auto mode.";

// The page knows only that the request went out. The machine may still be off.
const requestSent = (change: Change, index: Index) => {
  const origin = machineName(change.machine, index);
  return change.request === "discard"
    ? `A discard was sent to ${origin}.`
    : `${origin} was asked to keep this to itself.`;
};

const isNewFile = (change: Change) =>
  change.origin === "found" && !change.inLibrary && !change.held && !change.request;

const isOpenEdit = (change: Change) => change.origin === "edit" && !change.held && !change.request;

// The first part of a version names the content, so two machines with the same copy share it.
const content = (change: Change) => change.version.split(":")[0];

/**
 * The same item waiting the same way from other machines with different content. Deciding one
 * turns the others into a choice, so the owner hears of it first. One with a sent decision is
 * already settled, and the same content simply links once the first is decided.
 */
function twinsOf(change: Change, changes: Change[]) {
  const open = change.origin === "edit" ? isOpenEdit : isNewFile;
  if (!open(change)) return [];
  return changes.filter(
    (other) =>
      other.item === change.item && other.machine !== change.machine && open(other) && content(other) !== content(change),
  );
}

const twinNames = (twins: Change[], index: Index) => list(twins.map((twin) => machineName(twin.machine, index)));

function twinChip(change: Change, twins: Change[], index: Index) {
  const names = twinNames(twins, index);
  if (change.origin === "edit") return `Also changed on ${names}`;
  return twins.length === 1 ? `${names} has its own too` : `${names} have their own too`;
}

function twinSentence(change: Change, twins: Change[], index: Index) {
  const names = twinNames(twins, index);
  const one = twins.length === 1;
  if (change.origin === "edit") {
    return `${names} changed ${change.name} too. Accept one, and the ${one ? "other is" : "others are"} marked Newer version in library.`;
  }
  return `${names} ${one ? "has its" : "have their"} own ${change.name} too. Add one to the library, and the ${
    one ? "other then waits as a choice between the two" : "others then each wait as a choice between their own and the library's"
  }.`;
}

/** A machine that just joined brings many files of its own. This adds them in one decision. */
function AddAll() {
  const { overview, machines, act, busy } = useHangar();
  // The rows the owner is asked about stay fixed, so a newer version that arrives while the
  // dialog is open is refused rather than added unseen.
  const [asked, setAsked] = useState<[string, Change[]] | null>(null);
  const groups = [...Map.groupBy(overview.changes.filter(isNewFile), (change) => change.machine)].filter(
    ([, found]) => found.length > 1,
  );

  return (
    <>
      {groups.map(([machine, found]) => (
        <p key={machine} className="border-b border-line px-4 py-2.5">
          <Button size="sm" icon={ListPlus} disabled={busy} onClick={() => setAsked([machine, found])} className="w-full">
            <Squeezed
              label={`Add all ${found.length} from ${machines.get(machine)?.name ?? machine}`}
              name={machines.get(machine)?.name ?? machine}
            />
          </Button>
        </p>
      ))}
      {asked && (
        <AddAllConfirm
          origin={machines.get(asked[0])?.name ?? asked[0]}
          found={asked[1]}
          onCancel={() => setAsked(null)}
          onConfirm={() =>
            void act(
              (api) => api.accept(asked[1]),
              (next) => {
                moveOnFrom(asked[1], next);
                return `Added. ${plural(asked[1].length, "file")} from ${machines.get(asked[0])?.name ?? asked[0]} are in the library.`;
              },
            ).then(() => setAsked(null))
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
  const hangar = useHangar();
  const spreads = found.some((change) => change.reaches.some((id) => id !== change.machine));
  // Names each other machine that has its own copy of something listed here.
  const twins = found.flatMap((change) => twinsOf(change, hangar.overview.changes).map((twin) => [twin, change] as const));
  const byMachine = Map.groupBy(twins, ([twin]) => machineName(twin.machine, hangar));
  return (
    <Confirm
      title={`Add ${plural(found.length, "file")} from ${origin} to the library?`}
      action={`Add all ${found.length}`}
      onCancel={onCancel}
      onConfirm={onConfirm}
    >
      <p>{spreads ? "These go into the library and on to your other machines:" : "These go into the library:"}</p>
      <p className="font-medium text-fg">{found.map((change) => change.name).join(", ")}</p>
      {twins.length > 0 && (
        <p>
          {[...byMachine]
            .map(([machine, pairs]) => `${machine} has its own ${list(pairs.map(([, change]) => change.name))}.`)
            .join(" ")}{" "}
          {twins.length === 1
            ? "After this, it waits as a choice between the two versions."
            : "After this, each of those waits as a choice between its own version and the library's."}
        </p>
      )}
      <p>Open one first if you want to read it. Each can be rolled back from History.</p>
    </Confirm>
  );
}

/** "Skill · new on macbook": what kind of item it is and what happened to it, in a few words. */
function originWords(change: Change, index: Index) {
  const origin = machineName(change.machine, index);
  if (change.origin === "found") {
    return `${kindNames[change.kind]} · ${change.inLibrary ? `${origin}'s copy differs` : `new on ${origin}`}`;
  }
  // An import, an upload or a file an agent made is an edit to something the library doesn't have yet.
  const verb = isRemoval(change) ? "deleted" : change.inLibrary ? "edited" : "new";
  return `${kindNames[change.kind]} · ${verb} on ${origin}`;
}

/** A found instructions file goes by its library name, so the detail names the files on disk too. */
const detailWords = (change: Change, index: Index) =>
  change.origin === "found" && change.kind === "instructions"
    ? `${filesOnDisk(change, index)} on ${machineName(change.machine, index)}`
    : originWords(change, index);

/** The kind's icon on a tile, with the machine's avatar tucked into its corner. */
function KindTile({ change, size = "md" }: { change: Change; size?: "md" | "lg" }) {
  const { machines, now, overview } = useHangar();
  const machine = machines.get(change.machine);
  const Icon = kindIcons[change.kind];
  return (
    <span aria-hidden="true" className="relative shrink-0">
      <span
        className={
          size === "lg"
            ? "grid size-11 place-items-center rounded-xl border border-line bg-raised text-muted shadow-(--shadow-card)"
            : "grid size-8 place-items-center rounded-lg border border-line bg-raised text-muted"
        }
      >
        <Icon className={size === "lg" ? "size-5" : "size-4"} strokeWidth={1.75} />
      </span>
      {machine && (
        <Tag
          machine={machine}
          size={size === "lg" ? "sm" : "xs"}
          away={isAway(machine, now, overview.checkedAt)}
          className="absolute -right-1 -bottom-1 ring-2 ring-panel"
        />
      )}
    </span>
  );
}

function ChangeRow({ change, current }: { change: Change; current: boolean }) {
  const hangar = useHangar();
  const twins = twinsOf(change, hangar.overview.changes);
  return (
    <PaneRow id={change.id} to={href("changes", change.id)} current={current}>
      <KindTile change={change} />
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline justify-between gap-3">
          <span className="truncate font-medium">{change.name}</span>
          <Ago at={change.since} className="shrink-0 text-xs text-faint" />
        </span>
        <span className="block truncate text-sm text-muted">{originWords(change, hangar)}</span>
        {(change.request || change.held || change.stale || twins.length > 0) && (
          <span className="mt-1.5 flex flex-wrap gap-1">
            {/* Sent decisions wait on the machine, not the owner, so they aren't marked amber. */}
            {change.request === "discard" && <Chip icon={Send}>Discard sent</Chip>}
            {change.request === "keep-local" && <Chip icon={Send}>Keep sent</Chip>}
            {change.held && (
              <Chip tone="warn" icon={ShieldAlert}>
                Holds a secret
              </Chip>
            )}
            {change.stale && (
              <Chip tone="warn" icon={Clock}>
                Newer version in library
              </Chip>
            )}
            {twins.length > 0 && (
              <Chip tone="warn" icon={Copy}>
                {twinChip(change, twins, hangar)}
              </Chip>
            )}
          </span>
        )}
      </span>
    </PaneRow>
  );
}

interface Action {
  label: string;
  icon: LucideIcon;
  solid?: boolean;
  run: (api: Api) => Promise<Overview>;
  done: (overview: Overview) => ReactNode;
  /** Set when the action should ask first. */
  confirm?: { title: string; body: ReactNode };
  /** What the button does, listed above the diff when the buttons are a choice between versions. */
  says?: string;
}

/** The decisions open for a change, worded for what each one does to it. */
function actionsFor(change: Change, origin: string, index: Index, defaultFile: string): Action[] {
  const decided = [change];
  const removal = isRemoval(change);
  const name = <strong>{change.name}</strong>;
  const stillWaiting = (overview: Overview) => overview.changes.some((other) => other.id === change.id);

  const accept = (label: string, done: ReactNode, confirm?: Action["confirm"]): Action => ({
    label,
    icon: Check,
    solid: true,
    run: (api) => api.accept(decided),
    done: () => done,
    confirm:
      confirm ??
      (change.stale
        ? removal
          ? {
              title: `${label} and delete the newer version?`,
              body: (
                <>
                  The library's version of {name} changed after {origin} deleted it. Accepting deletes that newer
                  version too. You can roll it back from History.
                </>
              ),
            }
          : {
              title: `${label} and replace the newer version?`,
              body: (
                <>
                  The library's version of {name} changed after this edit was made on {origin}. Accepting replaces that
                  newer version with this one. You can roll it back from History.
                </>
              ),
            }
        : undefined),
  });

  const discard = (label: string, icon: LucideIcon, confirm: Action["confirm"]): Action => ({
    label,
    icon,
    run: (api) => api.discard(decided),
    done: (overview) =>
      stillWaiting(overview)
        ? `Sent to ${origin}.`
        : removal
          ? <>Restored. {origin} has the library's version of {name} again.</>
          : <>Discarded. {origin} is back on the library's version of {name}.</>,
    confirm,
  });

  const keepLocal: Action = {
    label: `Keep on ${origin} only`,
    icon: HardDrive,
    run: (api) => api.keepLocal(decided),
    done: (overview) =>
      stillWaiting(overview)
        ? <>Sent. {origin} keeps {name} to itself once it next reports.</>
        : <>Kept. {name} stays on {origin} only.</>,
  };

  if (change.request) return [];
  if (change.origin === "edit") {
    const discardEdit = removal
      ? discard("Discard deletion", Undo2, {
          title: "Discard this deletion?",
          body: <>{origin} gets the library's version of {name} back.</>,
        })
      : discard("Discard edit", Trash2, {
          title: "Discard this edit?",
          body: (
            <>
              {origin} goes back to the library's version of {name}. The edit is removed from {origin}.
            </>
          ),
        });
    const accepted = removal ? <>Deleted. {name} is out of the library.</> : <>Accepted. {name} is in the library.</>;
    return change.held ? [discardEdit] : [accept("Accept change", accepted), discardEdit];
  }
  if (change.held) return [keepLocal];
  if (!change.inLibrary) {
    return [accept("Add to library", <>Added. {name} is in the library.</>), keepLocal];
  }
  const says = choiceWords(change, index, defaultFile);
  const separate: Action = {
    label: "Add as a separate file",
    says: says.separate,
    icon: FilePlus2,
    run: (api) => api.acceptSeparate(decided),
    done: () => `Added. The library holds ${origin}'s file under its own name, for that tool alone.`,
  };
  // An instructions file other tools read would change under them, so the owner hears who first.
  const readers = change.kind === "instructions" ? readersOf(change, index) : [];
  const replace =
    readers.length > 0
      ? {
          title: `Replace ${change.name} for every tool that reads it?`,
          body: (
            <>
              These read {name} now: {places(readers, index).join("; ")}. Using {origin}'s version puts the text from{" "}
              {foundBy(change, index)} on {origin} in {name}, so they read that instead. To keep it for{" "}
              {foundBy(change, index)} on {origin} alone, choose Add as a separate file. You can roll it back from History.
            </>
          ),
        }
      : undefined;
  return [
    { ...accept(`Use ${origin}'s version`, <>Accepted. The library now has {origin}'s version of {name}.</>, replace), says: says.use },
    { ...discard("Use the library's version", Undo2, undefined), says: says.library },
    ...(change.kind === "instructions" ? [separate] : []),
    { ...keepLocal, says: says.keep },
  ];
}

/** A label with a long machine name in it. The name gives way first, so the rest of the label still shows on a phone. */
function Squeezed({ label, name }: { label: string; name: string }) {
  const at = label.indexOf(name);
  if (at < 0) return <span className="truncate">{label}</span>;
  // Screen readers get the label whole: they put a space between the pieces of a split one.
  return (
    <>
      <span className="sr-only">{label}</span>
      <span aria-hidden="true" className="flex min-w-0 whitespace-pre">
        {label.slice(0, at)}
        <span className="truncate">{name}</span>
        {label.slice(at + name.length)}
      </span>
    </>
  );
}

function ChangeDetail({ change, picked }: { change: Change; picked: boolean }) {
  const hangar = useHangar();
  const { api, act, busy, machines, now } = hangar;
  const machine = machines.get(change.machine);
  const origin = machine?.name ?? change.machine;
  // Keyed on the version too, so an edit made while the owner reads brings the new diff.
  const diff = useLoaded(change.held ? "" : `${change.id}@${change.version}`, () =>
    change.held ? Promise.resolve({ files: [] }) : api.changeDiff(change),
  );
  const [asking, setAsking] = useState<Action | null>(null);
  const defaultFile = hangar.overview.library.assignment.default;
  const actions = actionsFor(change, origin, hangar, defaultFile);
  const twins = twinsOf(change, hangar.overview.changes);
  const run = (action: Action) =>
    act(action.run, (next) => {
      moveOnFrom([change], next);
      return action.done(next);
    }).then(() => setAsking(null));
  // On a wide screen the next change opens under the same buttons, so a double tap would decide it unseen.
  const [opening, setOpening] = useState(true);
  useEffect(() => {
    const timer = window.setTimeout(() => setOpening(false), 400);
    return () => window.clearTimeout(timer);
  }, []);
  const lastSeen = machine ? ago(machine.seenAt, now) : "a while ago";
  // Sending a request empties the action bar, so its pressed button goes too.
  // Picking the change that already shows doesn't open it again, so being picked is checked too.
  const heading = useFocusWhenLost(`${change.request} ${picked}`);
  const failed = change.checks.filter((check) => !check.ok);
  const passed = change.checks.filter((check) => check.ok);
  const sided = change.origin === "found" && change.inLibrary && !change.held;

  // ⌘↵ or Ctrl+↵ takes the main action, the same as pressing its button.
  const main = actions.find((action) => action.solid);
  useEffect(() => {
    if (!main) return;
    const onKey = (event: KeyboardEvent) => {
      if (!isMainKey(event) || event.repeat || busy || opening || diff.status !== "ready") return;
      // A focused link opens in a new tab on these keys, so it keeps them. The row of the open change is
      // where focus rests after picking it, so there the keys take the action.
      const link = event.target instanceof Element ? event.target.closest("a[href]") : null;
      if (link && !link.matches("[data-row] a[aria-current]")) return;
      // Only a change the owner can see is decided: a tablet showing the list keeps the pane hidden.
      const button = document.querySelector<HTMLButtonElement>("[data-main-action]");
      if (!button?.checkVisibility()) return;
      event.preventDefault();
      button.click();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [main, busy, opening, diff.status]);

  return (
    <article className="flex flex-1 flex-col">
      <div className="mx-auto w-full max-w-[60rem] flex-1 px-4 pt-4 pb-[calc(2.5rem+var(--toast-over,0px))] sm:px-8 sm:pt-7">
        <a
          href={href("changes")}
          className="-ml-1 mb-4 inline-flex h-8 items-center gap-1.5 rounded-md px-1.5 text-sm text-muted hover:bg-hover hover:text-fg lg:hidden"
        >
          <ArrowLeft aria-hidden="true" className="size-4" />
          All changes
        </a>
        <header className="flex items-start gap-4">
          <KindTile change={change} size="lg" />
          <div className="min-w-0 pt-0.5">
            <h2
              ref={heading}
              tabIndex={-1}
              className="text-xl font-semibold tracking-[-0.01em] outline-none [overflow-wrap:anywhere]"
            >
              {change.name}
            </h2>
            <p className="text-muted">
              {detailWords(change, hangar)}
              <span className="text-faint">
                {" · "}
                <Ago at={change.since} />
              </span>
            </p>
          </div>
        </header>

        <div className="mt-6 space-y-4">
          {change.request === "discard" && (
            <Callout icon={Send}>
              <p>
                Discard sent to {origin}. It goes back to the library's version the next time it reports. It last
                reported {lastSeen}.
              </p>
            </Callout>
          )}
          {change.request === "keep-local" && (
            <Callout icon={Send}>
              <p>
                {origin} has been told to keep this to itself. The change leaves this list the next time it reports. It
                last reported {lastSeen}.
              </p>
            </Callout>
          )}
          {change.held && (
            <Callout tone="warn" icon={ShieldAlert}>
              <p>
                Agent Hangar did not upload this, because it looks like it holds a secret. Remove the secret from the
                file on {origin}. The change then comes back here with its diff.
              </p>
            </Callout>
          )}
          {!change.request && !change.held && sided && (
            <div className="max-w-[65ch] text-pretty">
              <p>{choiceWords(change, hangar, defaultFile).lead}</p>
              <ul className="mt-2 space-y-1">
                {actions.map(
                  (action) =>
                    action.says && (
                      <li key={action.label}>
                        <strong className="font-medium">{action.label}</strong>: {action.says}
                      </li>
                    ),
                )}
              </ul>
            </div>
          )}
          {!change.request && !change.held && !sided && (
            <p className="max-w-[65ch] text-pretty">
              {whereSentence(change, hangar, now, hangar.overview.checkedAt, defaultFile)}
              {twins.length > 0 && ` ${twinSentence(change, twins, hangar)}`}
            </p>
          )}

          {/* A failed check is what the owner decides on, so it gets a row. Passed ones fold away. */}
          {(failed.length > 0 || passed.length > 0) && (
            <div className="space-y-1.5">
              {failed.map((check) => (
                <p key={check.name} className="flex items-start gap-2">
                  <CircleX aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-bad" />
                  <span>
                    <span className="sr-only">Failed: </span>
                    {check.detail}
                  </span>
                </p>
              ))}
              {passed.length > 0 && (
                <details className="group text-muted">
                  <summary className="inline-flex items-center gap-2 rounded-md py-0.5 pr-1.5 hover:text-fg">
                    <CircleCheck aria-hidden="true" className="size-4 shrink-0 text-ok" />
                    {plural(passed.length, "check passed", "checks passed")}
                  </summary>
                  <ul className="mt-1 space-y-1 pl-6 text-sm">
                    {passed.map((check) => (
                      <li key={check.name}>{check.detail}</li>
                    ))}
                  </ul>
                </details>
              )}
            </div>
          )}
        </div>

        {!change.held && (
          <div className="mt-8">
            <DiffView diff={diff} empty="This change has no file differences to show." />
          </div>
        )}
      </div>

      {actions.length > 0 && (
        <div
          data-action-bar
          className="sticky bottom-0 z-10 flex flex-wrap justify-end gap-2 border-t border-line bg-panel/85 px-4 py-3 backdrop-blur-md sm:px-8 lg:rounded-b-xl"
        >
          {actions.map((action) => (
            <Button
              key={action.label}
              look={action.solid ? "primary" : "secondary"}
              icon={action.icon}
              hint={action.solid ? mainKey : undefined}
              data-main-action={action.solid || undefined}
              // A decision waits for the diff of the version it sends, so it lands on what is shown.
              disabled={busy || diff.status !== "ready"}
              onClick={() => {
                if (opening) return;
                if (action.confirm) setAsking(action);
                else void run(action);
              }}
              className={cx("max-w-full", action.solid && "sm:order-last")}
            >
              <Squeezed label={action.label} name={origin} />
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
