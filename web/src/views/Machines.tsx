import { memo, useState } from "react";
import { Check, ChevronRight, CircleAlert, RotateCcw } from "lucide-react";
import type { Change, Machine, Target } from "../api/types";
import { Command } from "../components/Command";
import { kindIcons } from "../components/icons";
import { Page } from "../components/Page";
import { allMachines, MachineFilters, MachineSearch, MachineStatus } from "../components/MachineStatus";
import { Ago, Button } from "../components/ui";
import { href, useHangar } from "../lib/hangar";
import { sameCopies } from "../lib/review";
import { filterReports, isRemoval, kindNames, list, osNames, plural, toolPath, type Report } from "../lib/words";

export function Machines({ focused, showCheckedAt }: { focused: string | null; showCheckedAt: boolean }) {
  const { reports, overview } = useHangar();
  const [filter, setFilter] = useState(allMachines);
  const [search, setSearch] = useState("");
  const [expanded, setExpanded] = useState(false);
  if (focused === "add" || !reports.length) return <AddMachine />;
  const selected = reports.find(({ machine }) => machine.id === focused);
  if (selected) return <MachinePage key={focused} {...selected} />;

  const filtered = !!search.trim() || filter !== allMachines;
  const matches = filterReports(reports.filter(filter.matches), search);
  const current = reports.filter(({ state }) => state.status === "current");
  const group = !filtered && current.length > 7;
  const visible = group ? reports.filter(({ state }) => state.status !== "current") : matches;
  return (
    <Page tab="machines" add="Add machine" intro={showCheckedAt && (
      <span className="text-sm">{overview.checkedAt ? <>Checked <Ago at={overview.checkedAt} /></> : "Not checked yet"}</span>
    )}>
      <div className="flex flex-wrap items-center gap-x-2">
        {(reports.length > 7 || search) && <MachineSearch value={search} onChange={setSearch} />}
        <MachineFilters filter={filter} onFilter={setFilter} />
      </div>
      {filtered && (
        <div className="flex flex-wrap items-center justify-between gap-x-3 text-sm text-muted">
          <span role="status">{matches.length ? plural(matches.length, "result") : "No matches"}</span>
          <button type="button" className="min-h-10 px-1 font-medium hover:underline" onClick={() => {
            setFilter(allMachines);
            setSearch("");
          }}>Clear filters</button>
        </div>
      )}
      <ul className="divide-y divide-line border-y border-line empty:hidden">
        {visible.map((report) => <MachineRow key={report.machine.id} {...report} />)}
        {group && (
          <li>
            <button type="button" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}
              className="flex min-h-11 w-full items-center gap-2 px-1 text-sm hover:bg-hover">
              <Check aria-hidden="true" className="size-4 text-ok" />
              <span className="text-muted">{current.length} synced</span>
              <span className="ml-auto font-medium">{expanded ? "Hide" : "Show all"}</span>
              <ChevronRight aria-hidden="true" className={expanded ? "size-4 rotate-90" : "size-4"} />
            </button>
          </li>
        )}
        {group && expanded && current.map((report) => <MachineRow key={report.machine.id} {...report} />)}
      </ul>
    </Page>
  );
}

function MachineInfo({ machine }: { machine: Machine }) {
  return (
    <span className="flex flex-wrap gap-x-3">
      <span>{osNames[machine.os]} · <span className="whitespace-nowrap">{plural(machine.targets.length, "tool")}</span></span>
      {machine.self && <span>Runs this dashboard</span>}
    </span>
  );
}

const MachineRow = memo(function MachineRow({ machine, state }: Report) {
  return (
    <li>
      <a href={href("machines", machine.id)}
        className="grid min-h-11 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 px-1 py-2 hover:bg-hover md:grid-cols-[minmax(0,3fr)_minmax(0,4fr)_minmax(0,4fr)]">
        <span data-link-name className="font-medium">{machine.name}</span>
        <span className="col-start-1 text-caption text-muted md:col-start-2">
          <MachineInfo machine={machine} />
        </span>
        <div className="col-start-2 row-span-2 row-start-1 max-w-36 justify-self-end md:col-start-3 md:row-span-1 md:max-w-none">
          <MachineStatus state={state} machine={machine} row />
        </div>
      </a>
    </li>
  );
});

function AddMachine() {
  const { overview: { repo, machines }, reports } = useHangar();
  const [known] = useState(() => new Set(machines.map((machine) => machine.id)));
  const joined = reports.filter(({ machine }) => !known.has(machine.id));
  // Local paths and arbitrary repository text must not become shell commands.
  const remote = /^(?:https:\/\/|ssh:\/\/|git@)[\w./:@-]+$/.test(repo);
  const steps = (
    <ol className="max-w-[68ch] list-decimal space-y-4 pl-5 text-sm marker:font-medium">
      <li className="space-y-1 pl-1">
        <h2 className="text-base font-semibold">Install Hangar</h2>
        <p>On the new machine, follow the <a className="underline underline-offset-3" href="https://github.com/lavindeep/agent-hangar#install" target="_blank" rel="noreferrer">install guide</a> and sign in to Git.</p>
      </li>
      <li className="pl-1">
        <h2 className="text-base font-semibold">Open each tool once</h2>
        <p>This creates the tool folders.</p>
      </li>
      <li className="space-y-2 pl-1">
        <h2 className="text-base font-semibold">Connect to your library</h2>
        <p>Hangar uploads files to your private repository for review.</p>
        {remote ? <Command text={`hangar init ${repo}`} /> : (
          <p>Use your library's Git address in the <a className="underline underline-offset-3" href="https://github.com/lavindeep/agent-hangar#connect-your-machines" target="_blank" rel="noreferrer">connection guide</a>.</p>
        )}
      </li>
    </ol>
  );
  return (
    <Page tab="machines" title={joined.length ? joined.length === 1 ? "Machine connected" : "Machines connected" : known.size ? "Add a machine" : "Connect your first machine"}>
      <div role="status">
        {!joined.length && <p className="mb-5 text-sm text-muted">Waiting for the new machine…</p>}
        {joined.map(({ machine, state }) => (
          <a key={machine.id} href={href("machines", machine.id)} className="mb-3 flex min-h-11 items-center gap-2 font-medium hover:underline">
            <Check aria-hidden="true" className="size-4 shrink-0 text-ok" />
            <span>{machine.name} joined{state.waiting > 0 && ` · ${plural(state.waiting, "change")} to review`}</span>
            <ChevronRight aria-hidden="true" className="size-4 shrink-0" />
          </a>
        ))}
      </div>
      {joined.length ? (
        <details key={joined.length} className="group border-t border-line">
          <summary className="flex min-h-11 items-center gap-1.5 text-sm font-medium">
            <ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />Setup instructions
          </summary>
          {steps}
        </details>
      ) : steps}
    </Page>
  );
}

const sectionTitle = "mb-1 text-base font-semibold";

function MachinePage({ machine, state }: Report) {
  const { overview } = useHangar();
  const changes = overview.changes.filter((change) => change.machine === machine.id);
  const sent = changes.filter((change) => change.request);
  const automatic = state.automatic ? changes.filter((change) => !change.request && !state.review.includes(change)) : [];
  return (
    <Page tab="machines" title={machine.name} id={machine.id}
      intro={(
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
          <MachineInfo machine={machine} />
          <span>Last seen <Ago at={machine.seenAt} /></span>
          {state.status !== "away" && state.status !== "problem" && <MachineStatus state={state} machine={machine} detail />}
          {machine.problems.map((problem) => (
            <p key={problem} className="mt-2 flex w-full max-w-[76ch] items-start gap-2 text-bad">
              <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0" /> {problem}
            </p>
          ))}
        </div>
      )}
      action={state.waiting > 0 && (
        <a href={href("changes", undefined, machine.id)} className="inline-flex min-h-11 items-center gap-1 rounded-md bg-hover px-3 text-sm font-medium hover:bg-selected lg:min-h-9">
          Review {plural(state.waiting, "change")} <ChevronRight className="size-4" aria-hidden="true" />
        </a>
      )}>
      <div className="space-y-5">
        <div className="max-w-[76ch] space-y-2 text-sm empty:hidden">
          {state.status === "unknown" && <p>Choose Refresh to check for a newer report.</p>}
          {state.status === "away" && <p>Bring {machine.name} online to sync.</p>}
          {state.status === "updating" && machine.behind && <p>{machine.name} hasn't applied the latest library changes yet.</p>}
        </div>
        <ChangeList title="To review" changes={state.review} machine={machine} />
        <ChangeList title="Automatic updates" changes={automatic} machine={machine} />
        <ChangeList title="Requests sent" changes={sent} machine={machine} />
        <LocalFiles machine={machine} changes={changes} />
        {machine.leftAlone.length > 0 && (
          <section>
            <h2 className={sectionTitle}>Linked outside Hangar</h2>
            <p className="text-sm text-muted">To share a file, replace its link with a copy on {machine.name}.</p>
            <ul className="mt-2 space-y-1 font-mono text-caption">
              {machine.leftAlone.map((link) => <li key={link}>{link}</li>)}
            </ul>
          </section>
        )}
        <section>
          <h2 className={sectionTitle}>Tools</h2>
          {!machine.targets.length && <p className="text-sm">Open Claude Code, Codex or Antigravity on {machine.name}. Hangar checks again when it syncs.</p>}
          <ul className="divide-y divide-line">
            {machine.targets.map((target) => <ToolRow key={target.id} target={target} />)}
          </ul>
        </section>
      </div>
      <details className="mt-2 border-t border-line text-sm text-muted">
        <summary className="group flex min-h-11 items-center gap-1.5"><ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />Versions</summary>
        <p>Agent Hangar {machine.version} · Library <span className="font-mono">{machine.head}</span></p>
      </details>
    </Page>
  );
}

function changeStatus(change: Change, copies: Change[] = []) {
  if (change.request === "keep-local") return "Keep requested";
  if (change.request) return isRemoval(change) ? "Restore requested" : "Discard requested";
  if (change.held) return "Possible secret";
  if (isRemoval(change)) return "Deleted";
  if (copies.length > 1) return sameCopies(copies) ? "Matching copies" : "Different copies";
  if (change.origin === "found") return change.inLibrary ? "Different copies" : "New file";
  return change.inLibrary ? "Edited" : "Added";
}

function ChangeList({ title, changes, machine }: { title: string; changes: Change[]; machine: Machine }) {
  const { overview } = useHangar();
  if (!changes.length) return null;
  const copies = Map.groupBy(overview.changes.filter((change) => !change.held && !change.request), (change) => change.item.toLowerCase());
  const locations = (ids: string[]) => machine.targets.filter((target) => ids.includes(target.id));
  return (
    <section>
      <h2 className={sectionTitle}>{title}</h2>
      <ul className="divide-y divide-line text-sm">
        {changes.map((change) => {
          const Icon = kindIcons[change.kind];
          const all = machine.targets.length > 2 && change.liveOn.length === machine.targets.length;
          const live = locations(change.liveOn);
          const next = locations(change.next);
          return (
            <li key={change.id}>
              <a href={href("changes", change.id, machine.id)}
                className="grid min-h-11 grid-cols-[auto_minmax(0,1fr)_auto_auto] items-center gap-x-2 py-2.5 hover:bg-hover sm:grid-cols-[auto_minmax(0,3fr)_minmax(0,4fr)_minmax(0,2fr)_auto] sm:items-start sm:[&>svg]:mt-0.5">
                <Icon aria-hidden="true" className="size-4 text-muted" />
                <span data-link-name className="font-medium"><span className="sr-only">{kindNames[change.kind]} </span>{change.name}</span>
                <span className="text-caption text-muted max-sm:col-start-2 max-sm:col-end-5 max-sm:row-start-2">
                  {all ? `All ${machine.targets.length} tools` : list(live.map((target) => target.name))}
                  {(change.origin === "found" || change.held) && <LocalPaths item={change.item} targets={live} />}
                  {next.length > 0 && (
                    <span className="mt-1 block">
                      Then review {next.length === 1 ? "the copy" : "the copies"} in {list(next.map((target) => target.name))}
                      <LocalPaths item={change.item} targets={next} />
                    </span>
                  )}
                </span>
                <span className={change.held ? "text-right text-caption text-warn" : "text-right text-caption text-muted"}>{changeStatus(change, copies.get(change.item.toLowerCase()))}</span>
                <ChevronRight aria-hidden="true" className="size-4 text-faint" />
              </a>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

// A kept file and a pending copy can share a path on different tools.
function LocalFiles({ machine, changes }: { machine: Machine; changes: Change[] }) {
  const { act, busy, offline } = useHangar();
  const other = new Map<string, Target[]>();
  for (const target of machine.targets) {
    for (const item of target.own ?? []) {
      if (target.kept.includes(item)) continue;
      const change = changes.find((each) => each.item === item);
      if (change && ((change.origin === "found" && change.liveOn.includes(target.id)) || change.next.includes(target.id))) continue;
      other.set(item, [...(other.get(item) ?? []), target]);
    }
  }
  return (
    <>
      {machine.kept.length > 0 && (
        <section>
          <h2 className={sectionTitle}>Kept on this machine</h2>
          <ul className="divide-y divide-line text-sm">
            {machine.kept.map((item) => (
              <li key={item} className="flex min-h-11 flex-wrap items-center justify-between gap-x-2">
                <FileName item={item} targets={machine.targets.filter((target) => target.kept.includes(item))} />
                {machine.offered.includes(item) ? (
                  <span className="text-right text-caption text-muted">Review requested</span>
                ) : machine.targets.some((target) => target.offerable?.includes(item)) && (
                  <Button
                    look="ghost"
                    size="sm"
                    icon={RotateCcw}
                    disabled={busy || offline}
                    onClick={() => act(
                      (api) => api.offerAgain(machine.id, item),
                      () => machine.self ? `${itemName(item)} is back in Changes.` : `${itemName(item)} returns to Changes when ${machine.name} next checks in.`,
                    )}
                  >
                    Review again
                  </Button>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
      {other.size > 0 && (
        <section>
          <h2 className={sectionTitle}>{machine.kept.length ? "Other local copies" : "Local copies"}</h2>
          <p className="text-sm text-muted">These files are separate from the library. Nothing to review.</p>
          <ul className="divide-y divide-line text-sm">
            {[...other].map(([item, targets]) => <li key={item}><FileName item={item} targets={targets} /></li>)}
          </ul>
        </section>
      )}
    </>
  );
}

function LocalPaths({ item, targets }: { item: string; targets: Target[] }) {
  return targets.map((target) => {
    const path = toolPath(item, target);
    return path && <code key={target.id} className="block select-all [overflow-wrap:anywhere]">{path}</code>;
  });
}

function FileName({ item, targets }: { item: string; targets: Target[] }) {
  const kind = item.startsWith("skills/") ? "skill" : item.startsWith("agents/") ? "agent" : "instructions";
  const Icon = kindIcons[kind];
  return (
    <div className="grid min-w-0 flex-auto grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 py-1.5 sm:flex-1 sm:grid-cols-[auto_minmax(0,3fr)_minmax(0,5fr)]">
      <Icon aria-hidden="true" className="size-4 text-muted max-sm:row-span-2" />
      <span className="font-medium" title={item}><span className="sr-only">{kindNames[kind]} </span>{itemName(item)}</span>
      <span className="text-caption text-muted">
        {targets.length ? list(targets.map((target) => target.name)) : "No path reported"}
        <LocalPaths item={item} targets={targets} />
      </span>
    </div>
  );
}

function ToolRow({ target }: { target: Target }) {
  const summary = [plural(target.skills.length, "skill")];
  if (target.tool === "claude") summary.push(plural(target.agents.length, "subagent"));
  return (
    <li>
      <details className="group text-sm">
        <summary className="flex min-h-11 items-center gap-2 py-1.5 hover:bg-hover">
          <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-faint group-open:rotate-90" />
          <div className="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-3">
            <span className="font-medium">{target.name}{!target.standard && <span className="text-caption font-normal text-muted"> · Custom folder</span>}</span>
            <span className="text-caption text-muted">{summary.join(" · ")}</span>
          </div>
        </summary>
        <div className="space-y-3 pb-3 sm:pl-6">
          {target.dir && (
            <div className="max-w-[36rem] space-y-1">
              <h3 className="font-medium">Local folder</h3>
              <Command path text={target.dir} />
            </div>
          )}
          <div className="flex flex-wrap items-baseline gap-x-3">
            <h3 className="font-medium">Library instructions</h3>
            {target.instructions
              ? <a className="underline underline-offset-3" href={href("library", `instructions/${target.instructions}`)}>{target.instructions}</a>
              : <span className="text-muted">None</span>}
          </div>
          <Names names={target.skills} title="Skills" />
          {target.tool === "claude" && <Names names={target.agents} title="Subagents" />}
        </div>
      </details>
    </li>
  );
}

function Names({ names, title }: { names: string[]; title: "Skills" | "Subagents" }) {
  if (!names.length) return null;
  return (
    <div>
      <h3 className="font-medium">{title === "Skills" ? "Library skills" : "Library subagents"}</h3>
      <ul className="grid grid-cols-2 gap-x-3 sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]">
        {names.map((name) => (
          <li className="min-w-0" key={name}>
            <a href={href("library", title === "Skills" ? `skills/${name}/SKILL.md` : `agents/${name}.md`)}
              title={name} className="inline-flex min-h-11 max-w-full items-center underline decoration-line-strong underline-offset-4 hover:decoration-current lg:min-h-8">
              <span className="line-clamp-2">{name}</span>
            </a>
          </li>
        ))}
      </ul>
    </div>
  );
}

const itemName = (item: string) => item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1) ?? item;
