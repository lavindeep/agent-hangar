import {
  ChevronRight, Eye, Laptop, Moon, Sun, Zap,
} from "lucide-react";
import { useState, type ReactNode } from "react";
import type { Dashboard, Mode } from "../api/types";
import { Page } from "../components/Page";
import { Ago, Button, Confirm, cx } from "../components/ui";
import { Command } from "../components/Command";
import { mainKey, sidebarKey } from "../components/icons";
import { setAppearance, useAppearance, type Appearance } from "../lib/appearance";
import { href, useHangar, useLoaded } from "../lib/hangar";
import { isReady, isRemoval, kindNames, plural, stamp } from "../lib/words";

const themes = [
  { id: "system", title: "System", icon: Laptop },
  { id: "light", title: "Light", icon: Sun },
  { id: "dark", title: "Dark", icon: Moon },
] as const;

const modes = [
  { id: "review", title: "Review", icon: Eye },
  { id: "auto", title: "Auto", icon: Zap },
] as const;

const segment = "flex min-h-11 items-center justify-center gap-1.5 rounded-md px-2 text-sm font-medium text-muted hover:text-fg aria-pressed:bg-segment aria-pressed:text-fg sm:px-4 lg:min-h-9";

const automatic = "Auto accepts edits and deletions once checks pass and the file stays unchanged for 30 seconds. Machines using it update at their next sync.";

function StillReviewed({ count }: { count?: number }) {
  return (
    <details className="group mt-1 text-sm text-muted">
      <summary className="flex min-h-10 w-fit items-center gap-1 font-medium text-fg">
        <ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />
        {count ? `${count} ${count === 1 ? "stays" : "stay"} in Changes` : "Still needs review"}
      </summary>
      <ul className="ml-5 list-disc space-y-1 pl-4">
        <li>Files found on a machine and skills added by link</li>
        <li>Shared settings and library setup</li>
        <li>Edits made before a newer version arrived</li>
      </ul>
    </details>
  );
}

function ReviewMode() {
  const { overview, act, busy, machines, offline } = useHangar();
  const [confirming, setConfirming] = useState(false);
  const waiting = overview.changes.filter((change) => !change.request);
  const ready = waiting.filter(isReady);
  const switchMode = async (mode: Mode) => {
    await act((api) => api.setMode(mode), () => mode === "review" ? "Review mode is on." : "Auto mode is on.");
    setConfirming(false);
  };
  return (
    <section aria-labelledby="review-setting">
      <h2 id="review-setting" className="text-lg font-semibold">Mode</h2>
      <div role="group" aria-labelledby="review-setting" className="mt-2 inline-grid grid-cols-2 rounded-lg bg-fg/[0.065] p-1 max-sm:w-full">
        {modes.map(({ id, title, icon: Icon }) => (
          <button key={id} type="button" aria-pressed={overview.mode === id}
            disabled={busy || offline}
            aria-haspopup={id === "auto" && overview.mode === "review" ? "dialog" : undefined}
            className={cx(segment, "disabled:opacity-60")}
            onClick={(event) => {
              if (overview.mode === id) return;
              event.currentTarget.focus({ preventScroll: true });
              if (id === "auto") setConfirming(true);
              else void switchMode(id);
            }}>
            <Icon aria-hidden="true" className="size-4" />
            {title}
          </button>
        ))}
      </div>
      <p className="mt-2 max-w-[72ch] text-sm text-muted">
        {offline ? "Reconnect to change the mode." : overview.mode === "review" ? "You choose which changes to accept." : automatic}
      </p>
      {overview.mode === "auto" && <StillReviewed />}
      {confirming && overview.mode === "review" && (
        <Confirm title="Turn on Auto for all machines?" action="Turn on Auto"
          onCancel={() => setConfirming(false)} onConfirm={() => void switchMode("auto")}>
          <p>{automatic} You can undo each in History.</p>
          {ready.length > 0 ? (
            <div>
              <p className="font-medium text-fg">{ready.length} of {plural(waiting.length, "change")} {ready.length === 1 ? "qualifies" : "qualify"} for Auto</p>
              <ul className="mt-1 max-h-36 space-y-1 overflow-auto text-sm">
                {ready.map((change) => (
                  <li key={change.id}>
                    <code className="text-fg">{change.name}</code> {kindNames[change.kind].toLowerCase()} · {isRemoval(change) ? "deleted" : !change.inLibrary ? "added" : "edited"} on {machines.get(change.machine)?.name ?? change.machine}
                  </li>
                ))}
              </ul>
            </div>
          ) : <p>No waiting changes qualify right now.</p>}
          <StillReviewed count={waiting.length - ready.length} />
        </Confirm>
      )}
    </section>
  );
}

function Display() {
  const choice = useAppearance();
  const [saved, setSaved] = useState(true);
  const change = (next: Partial<Appearance>) => setSaved(setAppearance({ ...choice, ...next }));
  return (
    <section aria-labelledby="display-setting">
      <h2 id="display-setting" className="text-lg font-semibold">Appearance</h2>
      <p className="mt-1 text-sm text-muted" role="status">
        {saved ? "Saved in this browser only." : "This browser blocks saving. Your choices last until you reload."}
      </p>
      <div className="mt-3 flex flex-wrap items-center gap-x-6 gap-y-2">
        <div role="group" aria-label="Theme" className="inline-grid min-w-0 grid-cols-3 rounded-lg bg-fg/[0.065] p-1 max-sm:w-full">
          {themes.map(({ id, title, icon: Icon }) => (
            <button key={id} aria-pressed={choice.theme === id} onClick={() => change({ theme: id })}
              className={segment}>
              <Icon aria-hidden="true" className="size-4 shrink-0 max-[360px]:hidden" /> {title}
            </button>
          ))}
        </div>
        <label className="inline-flex min-h-11 items-center gap-2.5">
          <input type="checkbox" checked={choice.large} className="size-4.5" onChange={(event) => change({ large: event.target.checked })} />
          Larger text
        </label>
      </div>
    </section>
  );
}

function Location({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid items-baseline gap-1 py-1 sm:grid-cols-[9rem_1fr]">
      <dt className="text-sm text-muted">{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </div>
  );
}

const link = "inline-flex min-h-11 items-center gap-1 rounded-md font-medium hover:underline";

function Access({ host, info }: { host: string; info: Dashboard }) {
  const { shared, devices } = info;
  return (
    <>
      <p className="mt-1 text-sm text-muted">
        {shared ? `${host} and paired browsers can accept changes for all machines.`
          : `Sharing is off. Only ${host} has access.`}
      </p>
      {devices.length ? (
        <ul className="mt-2 max-w-[42rem] divide-y divide-line">
          {devices.map(({ name, paired, current }) => (
            <li key={name} className="py-1">
              <details className="group">
                <summary className="flex min-h-11 items-center gap-1.5 py-1.5">
                  <ChevronRight aria-hidden="true" className="size-4 shrink-0 group-open:rotate-90" />
                  <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3">
                    <span className="font-medium">{name}</span>
                    {current && <span className="whitespace-nowrap text-sm text-muted">This browser</span>}
                    <span className="text-sm text-muted">Paired <Ago at={paired} /></span>
                  </span>
                  <span className="shrink-0 text-sm font-medium">How to unpair</span>
                </summary>
                <div className="max-w-[42rem] space-y-2 pb-3 text-sm">
                  <p>Run on {host}. {current && "This browser will lose access."}</p>
                  {/^[A-Za-z]+(-[0-9]+)?$/.test(name)
                    ? <Command text={`hangar unpair ${name}`} />
                    : <p>Run <code>hangar devices</code>, then <code>hangar unpair</code> followed by the device number.</p>}
                </div>
              </details>
            </li>
          ))}
        </ul>
      ) : shared && <p className="mt-3 text-sm">No browsers paired yet.</p>}
      <details className="group mt-1 max-w-[42rem]">
        <summary className={cx(link, "text-sm")}>
          <ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />
          {shared ? "Pair another browser" : "Open on another device"}
        </summary>
        <div className="space-y-2 text-sm">
          <p>Connect both devices to Tailscale. Run this on {host}.</p>
          <Command text={shared ? "hangar pair" : "hangar share"} />
          <p>On the new device, open the address it prints and enter the code within 10 minutes.</p>
        </div>
      </details>
      {shared && (
        <details className="group max-w-[42rem]">
          <summary className={cx(link, "text-sm")}>
            <ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />
            Stop sharing
          </summary>
          <p className="text-sm">Run <code>hangar share --off</code> on {host}. All paired browsers lose access.</p>
        </details>
      )}
    </>
  );
}

export function Settings() {
  const { overview, machines, api, offline } = useHangar();
  const host = machines.get(overview.self);
  const name = host?.name ?? "the computer running Agent Hangar";
  const result = useLoaded(`dashboard-${offline}`, async () => offline ? null : api.dashboard(), overview.checkedAt);
  const info = result.status === "ready" ? result.value : null;
  return (
    <Page tab="settings">
      <div className="divide-y divide-line [&>section]:py-5 [&>section:first-child]:pt-0">
        <ReviewMode />
        <section aria-labelledby="dashboard-setting">
          <h2 id="dashboard-setting" className="text-lg font-semibold">Dashboard access</h2>
          {offline && <p className="mt-2 text-sm text-muted">Reconnect to {name} to see paired browsers.</p>}
          {info && <Access host={name} info={info} />}
          {!offline && result.status === "loading" && <p role="status" className="appear-late text-muted">Checking access…</p>}
          {result.status === "error" && (
            <div role="alert" className="mt-2 flex flex-wrap items-center gap-2 text-bad">
              {result.message} <Button size="sm" onClick={result.retry}>Try again</Button>
            </div>
          )}
        </section>
        <Display />
        <section>
          <h2 className="text-lg font-semibold">Library and backups on {name}</h2>
          <dl className="mt-2">
            <Location label="Repository"><code className="text-sm select-all">{overview.repo}</code></Location>
            {info && (
              <>
                <Location label="Library folder"><code className="text-sm select-all">{info.libraryDir}</code></Location>
                <Location label="Backup">
                  {info.backedUpAt ? (
                    <>
                      <code className="text-sm select-all">{info.backup}</code>
                      <p className="mt-1 text-sm text-muted">Original files, last saved {stamp(info.backedUpAt)}.</p>
                    </>
                  ) : `No backups on ${name} yet.`}
                </Location>
              </>
            )}
          </dl>
          <div className="mt-1 flex flex-wrap gap-x-5 text-sm">
            <a className={link} href={href("library", "rules")}>Instruction rules <ChevronRight aria-hidden="true" className="size-4" /></a>
            <a className={link} href={href("library", "settings")}>Shared tool settings <ChevronRight aria-hidden="true" className="size-4" /></a>
          </div>
        </section>
        <section>
          <h2 className="mb-2 text-lg font-semibold">Help</h2>
          {host?.version && <p className="mb-3 text-sm text-muted">Agent Hangar {host.version} on {name}</p>}
          <dl className="hidden sm:block">
            <Location label={sidebarKey}>Show or hide the sidebar</Location>
            <Location label={mainKey}>Accept the open change if eligible</Location>
            <Location label="Shift + click">Select a range of changes</Location>
          </dl>
          <a className={link} href="https://github.com/lavindeep/agent-hangar/blob/main/docs/guide.md" target="_blank" rel="noreferrer">Open the guide</a>
        </section>
      </div>
    </Page>
  );
}
