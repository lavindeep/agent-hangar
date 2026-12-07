import { ChevronRight, CircleAlert, Clock, Cpu, HardDrive, Inbox, Link, Monitor, Moon, RotateCcw, Send, Tag as TagIcon } from "lucide-react";
import { useLayoutEffect } from "react";
import type { Machine } from "../api/types";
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
              <StepChip machine={machine} away={away} />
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

        {(away || machine.behind || waiting > 0 || machine.problems.length > 0) && (
          <div className="mt-4 space-y-2 sm:pl-[3.375rem]">
            {(away || machine.behind) && (
              <p className="max-w-[65ch] text-muted">
                <StepSentence machine={machine} away={away} head={overview.head} />
              </p>
            )}
            {first && (
              <a
                href={href("changes", first.id)}
                className="inline-flex items-center gap-2 rounded-lg border border-warn/25 bg-warn-wash px-3 py-1.5 font-medium text-warn transition-colors hover:border-warn/50"
              >
                <Inbox aria-hidden="true" className="size-4" />
                {plural(waiting, "change from this machine waits", "changes from this machine wait")} for you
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
            <p className="text-sm text-muted">Agent Hangar leaves these files alone and sends them nowhere.</p>
            <ul className="mt-2 space-y-1">
              {machine.kept.map((item) => (
                <li key={item} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                  <span className="font-mono text-[0.8125rem] [overflow-wrap:anywhere]">{item}</span>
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
                                <strong>{item}</strong> waits in Changes again.
                              </>
                            ) : (
                              <>
                                Asked. <strong>{item}</strong> shows up in Changes after {machine.name} next checks in.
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
              <th scope="col" className="w-[18%]">Reads</th>
              <th scope="col" className="w-[20%]">Skills</th>
              <th scope="col" className="w-[20%]">Subagents</th>
            </tr>
          </thead>
          <tbody>
            {machine.targets.map((target) => {
              // The items it reads its own copy of. A report from an older version names only the waiting ones.
              const waiting = overview.changes.filter((change) => change.origin === "found" && change.liveOn.includes(target.id));
              const items = [...new Set([...target.own, ...waiting.map((change) => change.item)])];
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
                  <td data-label="Reads">
                    {target.instructions ? (
                      <a href={href("library", `instructions/${target.instructions}`)} className="text-accent hover:underline">
                        {target.instructions}
                      </a>
                    ) : (
                      ownInstructions.length === 0 && <span className="text-faint">None</span>
                    )}
                    <Own items={ownInstructions} machine={machine} target={target.id} />
                  </td>
                  <td data-label="Skills">
                    {(target.skills.length > 0 || ownSkills.length === 0) && <Names names={target.skills} one="skill" />}
                    <Own items={ownSkills} machine={machine} target={target.id} />
                  </td>
                  <td data-label="Subagents">
                    {(target.agents.length > 0 || ownAgents.length === 0) && <Names names={target.agents} one="subagent" />}
                    <Own items={ownAgents} machine={machine} target={target.id} />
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

function StepChip({ machine, away }: { machine: Machine; away: boolean }) {
  if (away)
    return (
      <Chip icon={Moon}>
        Away
      </Chip>
    );
  if (machine.behind)
    return (
      <Chip tone="warn" icon={RotateCcw}>
        Catching up
      </Chip>
    );
  return <Chip tone="ok">In step</Chip>;
}

function StepSentence({ machine, away, head }: { machine: Machine; away: boolean; head: string }) {
  if (away) {
    return (
      <>
        Off or asleep. It catches up with the library when it is next switched on.
      </>
    );
  }
  if (machine.behind) {
    return (
      <>
        Behind. It has applied {machine.head}, and the library is at {head}. It catches up within a
        minute, or at the next agent session if the background program isn't running.
      </>
    );
  }
  return <>In step with the library.</>;
}

/** A tool's own copies, each marked as waiting for a decision, kept on this machine, or neither. */
function Own({ items, machine, target }: { items: string[]; machine: Machine; target: string }) {
  const { overview } = useHangar();
  if (items.length === 0) return null;
  return (
    <ul className="text-sm">
      {items.map((item) => {
        const change = overview.changes.find((each) => each.item === item && each.liveOn.includes(target));
        const name = change?.name ?? item.replace(/^agents\/(.+)\.md$/, "$1").split("/").at(-1);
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
              , own version{change ? " waiting" : machine.kept.includes(item) ? " kept here" : ""}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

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
