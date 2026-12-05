import { useCallback, useEffect, useMemo, useState } from "react";
import type { Api } from "./api/client";
import type { Mode, Overview } from "./api/types";
import { Tag } from "./components/Tag";
import { Ago, Button, Confirm, Direction, cx } from "./components/ui";
import {
  HangarContext,
  errorText,
  href,
  tabs,
  useHangar,
  useNow,
  useOverview,
  useRoute,
  type Hangar,
  type Tab,
} from "./lib/hangar";
import { list, machineState, plural, type TargetRef } from "./lib/words";
import { Changes } from "./views/Changes";
import { History } from "./views/History";
import { Library } from "./views/Library";
import { Machines } from "./views/Machines";

const tabNames: Record<Tab, string> = {
  changes: "Changes",
  machines: "Machines",
  library: "Library",
  history: "History",
};

interface Notice {
  tone: "done" | "error";
  text: string;
}

function indexOf(overview: Overview) {
  const refs = overview.machines.flatMap((machine) =>
    machine.targets.map((target): [string, TargetRef] => [target.id, { target, machine }]),
  );
  return {
    machines: new Map(overview.machines.map((machine) => [machine.id, machine])),
    targets: new Map(refs),
  };
}

export function App({ api }: { api: Api }) {
  const { overview, error, apply, refresh } = useOverview(api);
  const route = useRoute();
  const now = useNow();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<Notice | null>(null);

  const act = useCallback<Hangar["act"]>(
    async (run, done) => {
      setBusy(true);
      try {
        const next = await run(api);
        apply(next);
        setNotice({ tone: "done", text: done(next) });
        return true;
      } catch (cause) {
        setNotice({ tone: "error", text: errorText(cause) });
        return false;
      } finally {
        setBusy(false);
      }
    },
    [api, apply],
  );

  const dismiss = useCallback(() => setNotice(null), []);

  const hangar = useMemo(
    () => overview && { api, overview, now, busy, act, ...indexOf(overview) },
    [api, overview, now, busy, act],
  );

  if (!hangar) {
    return error ? (
      <Direction title="Agent Hangar isn't answering">
        <p>
          This page is served by the Agent Hangar program on this machine, and it has stopped responding.
          Start Agent Hangar again. The page reconnects by itself within 5 seconds.
        </p>
        <Button onClick={refresh}>Try again now</Button>
      </Direction>
    ) : (
      <Direction title="Reading what each machine reported" />
    );
  }

  const view = {
    changes: <Changes selected={route.item} />,
    machines: <Machines />,
    library: <Library viewing={route.item} />,
    history: <History selected={route.item} />,
  }[route.tab];

  return (
    <HangarContext value={hangar}>
      <div className="flex min-h-dvh flex-col">
        <TopBar current={route.tab} />
        <TagStrip />
        {error && (
          <p role="alert" className="border-b border-line bg-attention-wash px-4 py-2.5 sm:px-6">
            Agent Hangar stopped answering, so this is what it last reported. Start Agent Hangar again on this
            machine. The page reconnects by itself.
          </p>
        )}
        <main className="flex flex-1 flex-col">{view}</main>
        {notice && <NoticeBar notice={notice} onDismiss={dismiss} />}
      </div>
    </HangarContext>
  );
}

function TopBar({ current }: { current: Tab }) {
  const { overview, act, busy } = useHangar();
  const waiting = overview.changes.length;
  return (
    <header className="flex flex-wrap items-end gap-x-8 px-4 pt-3 sm:px-6">
      <a href={href("changes")} className="pb-2.5 text-xl font-black font-stretch-[118%]">
        Agent Hangar
      </a>
      <nav aria-label="Views" className="order-last flex w-full gap-6 lg:order-none lg:w-auto">
        {tabs.map((tab) => (
          <a
            key={tab}
            href={href(tab)}
            aria-current={tab === current ? "page" : undefined}
            className="flex items-center gap-1.5 border-b-[3px] border-transparent pt-1 pb-2 font-medium text-soft hover:text-ink aria-[current]:border-ink aria-[current]:text-ink"
          >
            {tabNames[tab]}
            {tab === "changes" && waiting > 0 && (
              <span className="rounded-sm bg-attention px-1.5 text-sm font-bold text-tag-ink">
                {waiting}
                <span className="sr-only"> waiting</span>
              </span>
            )}
          </a>
        ))}
      </nav>
      <div className="ml-auto flex flex-col items-end gap-x-5 gap-y-1 pb-2 sm:flex-row sm:items-center">
        <ModeControl />
        <p className="flex items-center gap-3 text-sm text-soft">
          {overview.checkedAt ? (
            <span>
              Checked <Ago at={overview.checkedAt} />
            </span>
          ) : (
            "Not checked yet"
          )}
          <button
            type="button"
            disabled={busy}
            onClick={() => act((api) => api.sync(), () => "Checked. This is the newest state of every machine.")}
            className="font-medium text-ink underline decoration-edge underline-offset-4 hover:decoration-ink disabled:opacity-45"
          >
            Check now
          </button>
        </p>
      </div>
    </header>
  );
}

const modeNames: Record<Mode, string> = { review: "Review mode", auto: "Auto mode" };

function ModeControl() {
  const { overview, act } = useHangar();
  const [confirming, setConfirming] = useState(false);
  // The server's rule: an edit that passes every check and isn't stale. Files a machine had
  // of its own always wait for a person.
  const ready = overview.changes.filter(
    (change) =>
      change.origin === "edit" && !change.held && !change.stale && change.kind !== "manifest" && change.checks.every((check) => check.ok),
  );
  const setMode = (mode: Mode) =>
    act(
      (api) => api.setMode(mode),
      () =>
        mode === "auto"
          ? "Switched to auto. Changes that pass every check are accepted without you."
          : "Switched to review. Every change waits for you.",
    );
  return (
    <div role="group" aria-label="Mode" className="flex rounded-md border border-edge p-0.5 text-sm">
      {(["review", "auto"] as const).map((mode) => (
        <button
          key={mode}
          type="button"
          aria-pressed={overview.mode === mode}
          onClick={() => {
            if (overview.mode === mode) return;
            if (mode === "auto") setConfirming(true);
            else void setMode(mode);
          }}
          className={cx(
            "min-h-8 rounded-sm px-2.5 font-medium",
            overview.mode !== mode && "text-soft hover:text-ink",
            overview.mode === mode && (mode === "auto" ? "bg-attention text-tag-ink" : "bg-ink text-paper"),
          )}
        >
          {modeNames[mode]}
        </button>
      ))}
      {confirming && (
        <Confirm
          title="Switch to auto mode?"
          action="Switch to auto"
          onCancel={() => setConfirming(false)}
          onConfirm={() => void setMode("auto").then(() => setConfirming(false))}
        >
          <p>
            In auto mode, an edit that passes every check is accepted without you and reaches every
            machine within a minute. Edits that fail a check still wait here, and so do files a
            machine had before it joined.
          </p>
          {ready.length > 0 && (
            <p>
              {plural(ready.length, "change that waits now passes", "changes that wait now pass")} every check, so auto mode
              accepts {ready.length === 1 ? "it" : "them"} straight away: {list(ready.map((change) => change.name))}.
            </p>
          )}
          <p>You can roll back anything it accepts from History.</p>
        </Confirm>
      )}
    </div>
  );
}

/** Every machine's ear tag, hanging from the wire under the top bar, with its state in words. */
function TagStrip() {
  const { overview, now } = useHangar();
  if (overview.machines.length === 0) {
    return (
      <p className="border-t-[1.5px] border-ink px-4 py-3 text-soft sm:px-6">
        No machine has reported yet. Install Agent Hangar on a machine and it shows up here.
      </p>
    );
  }
  return (
    <ul
      aria-label="Machines"
      className="grid grid-cols-2 border-b border-line sm:grid-cols-[repeat(auto-fit,minmax(11.5rem,1fr))]"
    >
      {overview.machines.map((machine) => {
        const state = machineState(machine, overview.changes, now);
        return (
          <li key={machine.id} className="border-t-[1.5px] border-ink last:odd:col-span-2 sm:last:odd:col-span-1">
            <a
              href={href("machines")}
              className="flex h-full items-start gap-2.5 pr-3 pb-3.5 pl-4 -outline-offset-2 hover:bg-ink/4 sm:pl-6"
            >
              <Tag machine={machine} away={state.away} className="-mt-[7px]" />
              <span className="min-w-0 pt-1.5 leading-tight">
                <span className="block truncate font-semibold">{machine.name}</span>
                <span className={cx("text-sm", state.text === "in step" ? "text-soft" : "text-ink")}>
                  {state.waiting > 0 && (
                    <span aria-hidden="true" className="mr-1.5 inline-block size-2 rounded-xs bg-attention" />
                  )}
                  {state.text}
                </span>
              </span>
            </a>
          </li>
        );
      })}
    </ul>
  );
}

function NoticeBar({ notice, onDismiss }: { notice: Notice; onDismiss: () => void }) {
  useEffect(() => {
    if (notice.tone === "error") return;
    const timer = window.setTimeout(onDismiss, 7000);
    return () => window.clearTimeout(timer);
  }, [notice, onDismiss]);
  return (
    <div
      role={notice.tone === "error" ? "alert" : "status"}
      className="fixed inset-x-3 top-3 z-20 flex items-start gap-4 rounded-md bg-ink px-4 py-3 text-paper shadow-[0_8px_30px_rgb(0_0_0/0.25)] sm:left-auto sm:w-[30rem]"
    >
      <p className="flex-1">
        {notice.tone === "error" && <strong className="font-bold">That did not work. </strong>}
        {notice.text}
      </p>
      <button
        type="button"
        onClick={onDismiss}
        className="font-medium underline underline-offset-4 outline-paper"
      >
        Dismiss
      </button>
    </div>
  );
}
