import { ChevronRight, CircleAlert, Clock, Cpu, HardDrive, Inbox, Link, Monitor, Moon, RotateCcw, Send, Tag as TagIcon } from "lucide-react";
import { useLayoutEffect } from "react";
import type { Machine, Target } from "../api/types";
import { Tag } from "../components/Tag";
import { PaneHeader } from "../components/TwoPane";
import { Ago, Button, Chip, Direction } from "../components/ui";
import { href, useHangar } from "../lib/hangar";
import { isAway, osNames, plural } from "../lib/words";

export function Machines({ focused }: { focused: string | null }) {
  const { overview } = useHangar();
  // A machine picked in the sidebar scrolls its card into view and takes focus, so Tab carries on
  // from there. The last cards can't reach the top on their own, so room is added below the list
  // until another machine is picked.
  useLayoutEffect(() => {
    const heading = focused ? document.getElementById(focused) : null;
    const card = heading?.closest("section");
    const list = card?.parentElement;
    if (!heading || !card || !list) return;
    const wide = window.matchMedia("(width >= 64rem)");
    const land = () => {
      const panel = document.querySelector("main");
      const covered = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
      const view = wide.matches && panel ? panel.clientHeight - 16 : window.innerHeight - covered;
      list.style.marginBottom = "";
      const rest = (list.lastElementChild?.getBoundingClientRect().bottom ?? 0) - card.getBoundingClientRect().top;
      list.style.marginBottom = `${Math.max(0, view - rest)}px`;
      card.scrollIntoView({ block: "start" });
    };
    land();
    heading.focus({ preventScroll: true });
    // Crossing into the other layout changes what scrolls, so the card is brought back.
    wide.addEventListener("change", land);
    return () => {
      wide.removeEventListener("change", land);
      list.style.marginBottom = "";
    };
  }, [focused]);
  if (overview.machines.length === 0) {
    return (
      <Direction icon={Monitor} title="No machine has reported yet">
        <p>
          Install Agent Hangar on each computer where you run agents and point it at {overview.repo}. A
          machine shows up here the first time it reports.
        </p>
      </Direction>
    );
  }
  return (
    <div>
      <PaneHeader>
        <h1 className="font-semibold">Machines</h1>
        <Chip>{overview.machines.length}</Chip>
      </PaneHeader>
      <div className="mx-auto max-w-[72rem] space-y-4 px-3 py-4 sm:px-6 sm:py-6">
        {overview.machines.map((machine) => (
          <MachineSection key={machine.id} machine={machine} />
        ))}
      </div>
    </div>
  );
}

function MachineSection({ machine }: { machine: Machine }) {
  const { overview, now, act, busy } = useHangar();
  const away = isAway(machine, now, overview.checkedAt);
  const own = overview.changes.filter((change) => change.machine === machine.id && !change.request);
  const waiting = own.length;
  const [first] = own;
  // A machine with a problem isn't also said to be catching up, as in the sidebar.
  const behind = machine.behind && machine.problems.length === 0;
  return (
    <section
      aria-labelledby={machine.id}
      className="overflow-hidden rounded-xl lg:scroll-mt-4 border border-line bg-panel shadow-(--shadow-card)"
    >
      <div className="p-4 sm:p-5">
        <div className="flex items-start gap-3.5">
          <Tag machine={machine} size="lg" away={away} />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
              <h2
                id={machine.id}
                tabIndex={-1}
                className="text-lg font-semibold tracking-[-0.01em] outline-none [overflow-wrap:anywhere]"
              >
                {machine.name}
              </h2>
              {machine.self && <Chip tone="accent">This machine</Chip>}
              <StepChip machine={machine} away={away} head={overview.head} />
            </div>
            <p className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted">
              <span className="flex items-center gap-1.5">
                <Cpu aria-hidden="true" className="size-3.5 text-faint" />
                {osNames[machine.os]}
              </span>
              <span className="flex items-center gap-1.5">
                <TagIcon aria-hidden="true" className="size-3.5 text-faint" />
                Agent Hangar {machine.version}
              </span>
              <span className="flex items-center gap-1.5">
                <Clock aria-hidden="true" className="size-3.5 text-faint" />
                <span>
                  Reported <Ago at={machine.seenAt} />
                </span>
              </span>
            </p>
          </div>
        </div>

        {(behind || waiting > 0 || machine.problems.length > 0) && (
          <div className="mt-4 space-y-2 sm:pl-[3.375rem]">
            {behind && (
              <p className="max-w-[65ch] text-muted">
                {away
                  ? "Off or asleep. It catches up when it is next switched on."
                  : "It gets the newest library changes within a minute, or at its next agent session if Agent Hangar doesn't run in the background there."}
              </p>
            )}
            {first && (
              <a
                href={href("changes", first.id)}
                className="inline-flex items-center gap-2 rounded-lg border border-warn/25 bg-warn-wash px-3 py-1.5 font-medium text-warn transition-colors hover:border-warn/50"
              >
                <Inbox aria-hidden="true" className="size-4" />
                {waiting} waiting
                <ChevronRight aria-hidden="true" className="size-4" />
              </a>
            )}
            {machine.problems.map((problem) => (
              <p key={problem} className="flex max-w-[65ch] items-start gap-2">
                <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-bad" />
                {problem}
              </p>
            ))}
          </div>
        )}

        {machine.kept.length > 0 && (
          <div className="mt-4 rounded-lg border border-line p-3 sm:ml-[3.375rem]">
            <h3 className="flex items-center gap-2 font-medium">
              <HardDrive aria-hidden="true" className="size-4 text-faint" />
              Kept on {machine.name} only
            </h3>
            <ul className="mt-2 space-y-1">
              {machine.kept.map((item) => (
                <li key={item} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                  <span className="[overflow-wrap:anywhere]">{itemName(item)}</span>
                  {machine.offered.includes(item) ? (
                    <Chip icon={Send}>Offer sent</Chip>
                  ) : (
                    <Button
                      look="ghost"
                      size="sm"
                      icon={RotateCcw}
                      disabled={busy}
                      onClick={() =>
                        act(
                          (api) => api.offerAgain(machine.id, item),
                          () =>
                            machine.self ? (
                              <>
                                <strong>{itemName(item)}</strong> waits in Changes again.
                              </>
                            ) : (
                              <>
                                Sent. <strong>{itemName(item)}</strong> comes back to Changes when {machine.name} next reports.
                              </>
                            ),
                        )
                      }
                    >
                      Offer again
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )}

        {machine.leftAlone.length > 0 && (
          <div className="mt-4 rounded-lg border border-line p-3 sm:ml-[3.375rem]">
            <h3 className="flex items-center gap-2 font-medium">
              <Link aria-hidden="true" className="size-4 text-faint" />
              Linked from outside Agent Hangar
            </h3>
            <p className="text-sm text-muted">
              Agent Hangar leaves these links in place. A real file in a link's place is treated like any other file on this machine.
            </p>
            <ul className="mt-2 space-y-1">
              {machine.leftAlone.map((link) => (
                <li key={link} className="font-mono text-[0.8125rem] [overflow-wrap:anywhere]">
                  {link}
                </li>
              ))}
            </ul>
          </div>
        )}
      </div>

      {machine.targets.length === 0 ? (
        <p className="border-t border-line px-5 py-4 text-muted">
          Agent Hangar found no agent tool here. Install Claude Code, Codex or Antigravity on {machine.name} and it appears after the next report.
        </p>
      ) : (
        <div className="border-t border-line">
        <table className="rows">
          <thead>
            <tr>
              <th scope="col" className="w-[22%]">Tool</th>
              <th scope="col" className="w-[20%]">Folder</th>
              <th scope="col" className="w-[18%]">Instructions</th>
              <th scope="col" className="w-[20%]">Skills</th>
              <th scope="col" className="w-[20%]">Subagents</th>
            </tr>
          </thead>
          <tbody>
            {machine.targets.map((target) => {
              // The items it reads its own copy of. A report from an older version names only the waiting ones.
              const items =
                target.own ??
                overview.changes
                  .filter((change) => change.origin === "found" && change.liveOn.includes(target.id))
                  .map((change) => change.item);
              const own = (root: string) => items.filter((item) => item.startsWith(`${root}/`));
              const [ownInstructions, ownSkills, ownAgents] = [own("instructions"), own("skills"), own("agents")];
              return (
                <tr key={target.id}>
                  <td className="font-medium">
                    {target.name}
                    {!target.standard && <span className="block text-xs font-normal text-faint">Added by folder</span>}
                  </td>
                  <td data-label="Folder" className="font-mono text-[0.8125rem] text-muted [overflow-wrap:anywhere]">
                    {target.dir}
                  </td>
                  <td data-label="Instructions">
                    {target.instructions ? (
                      <a href={href("library", `instructions/${target.instructions}`)} className="text-accent hover:underline">
                        {target.instructions}
                      </a>
                    ) : (
                      ownInstructions.length === 0 && <span className="text-faint">None</span>
                    )}
                    <Own items={ownInstructions} target={target} />
                  </td>
                  <td data-label="Skills">
                    {(target.skills.length > 0 || ownSkills.length === 0) && <Names names={target.skills} one="skill" />}
                    <Own items={ownSkills} target={target} />
                  </td>
                  <td data-label="Subagents">
                    {(target.agents.length > 0 || ownAgents.length === 0) && <Names names={target.agents} one="subagent" />}
                    <Own items={ownAgents} target={target} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        </div>
      )}
    </section>
  );
}

function StepChip({ machine, away, head }: { machine: Machine; away: boolean; head: string }) {
  if (machine.problems.length > 0)
    return (
      <Chip tone="bad" icon={CircleAlert}>
        Problem
      </Chip>
    );
  if (away) return <Chip icon={Moon}>Away</Chip>;
  if (machine.behind)
    return (
      <span title={`Has ${machine.head}. The library is at ${head}.`} className="inline-flex">
        <Chip tone="warn" icon={RotateCcw}>
          Catching up
        </Chip>
      </span>
    );
  return <Chip tone="ok">In step</Chip>;
}

/** A tool's own copies, each marked as waiting for a decision, kept on this machine, or neither. */
function Own({ items, target }: { items: string[]; target: Target }) {
  const { overview } = useHangar();
  if (items.length === 0) return null;
  return (
    <ul className="text-sm">
      {items.map((item) => {
        const change = overview.changes.find(
          (each) =>
            each.origin === "found" &&
            each.item === item &&
            (each.liveOn.includes(target.id) || each.next.includes(target.id)) &&
            !each.request,
        );
        const name = change?.name ?? itemName(item);
        return (
          <li key={item}>
            {change ? (
              <a href={href("changes", change.id)} className="text-accent hover:underline">
                {name}
              </a>
            ) : (
              name
            )}
            <span className="text-faint">
              , {change ? "waiting" : target.kept.includes(item) ? "kept here" : "own version"}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

/** The name the rest of the dashboard uses for a library item: skills/x is x, agents/x.md is x. */
const itemName = (item: string) => item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1) ?? item;

/** A count that opens to the names behind it. */
function Names({ names, one }: { names: string[]; one: string }) {
  if (names.length === 0) return <span className="text-faint">None</span>;
  return (
    <details>
      <summary className="-ml-1 inline-flex items-center gap-1 rounded-md px-1 hover:bg-hover">
        {plural(names.length, one)}
        <ChevronRight aria-hidden="true" className="size-3.5 text-faint transition-transform duration-200 in-open:rotate-90" />
      </summary>
      <ul className="mt-1 text-sm text-muted">
        {names.map((name) => (
          <li key={name}>{name}</li>
        ))}
      </ul>
    </details>
  );
}
