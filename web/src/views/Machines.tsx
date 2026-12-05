import type { Change, Machine } from "../api/types";
import { Tag } from "../components/Tag";
import { Ago, Button, Direction, Flag } from "../components/ui";
import { href, useHangar } from "../lib/hangar";
import { isAway, osNames, plural } from "../lib/words";

export function Machines() {
  const { overview } = useHangar();
  if (overview.machines.length === 0) {
    return (
      <Direction title="No machine has reported yet">
        <p>
          Install Agent Hangar on each computer where you run agents and point it at {overview.repo}. A
          machine shows up here the first time it reports.
        </p>
      </Direction>
    );
  }
  return (
    <div className="max-w-[72rem] px-4 pb-12 sm:px-6">
      <h1 className="sr-only">Machines</h1>
      {overview.machines.map((machine) => (
        <MachineSection key={machine.id} machine={machine} />
      ))}
    </div>
  );
}

function MachineSection({ machine }: { machine: Machine }) {
  const { overview, now, act, busy } = useHangar();
  const away = isAway(machine, now);
  const waiting = overview.changes.filter((change) => change.machine === machine.id).length;
  return (
    <section aria-labelledby={machine.id} className="border-b border-line py-7 last:border-b-0">
      <div className="flex items-start gap-3.5">
        <Tag machine={machine} size="lg" away={away} />
        <div className="min-w-0 flex-1">
          <h2 id={machine.id} className="text-xl font-bold [overflow-wrap:anywhere]">
            {machine.name}
            {machine.self && <span className="ml-2.5 text-base font-normal text-soft">this machine</span>}
          </h2>
          <p className="text-soft">
            {osNames[machine.os]}, Agent Hangar {machine.version}, reported <Ago at={machine.seenAt} />
          </p>
        </div>
      </div>

      <div className="mt-4 max-w-[70ch] space-y-1.5">
        {(away || machine.behind || waiting === 0) && (
          <p className={away || machine.behind ? "font-medium" : undefined}>
            <StepSentence machine={machine} away={away} head={overview.head} />
          </p>
        )}
        {waiting > 0 && (
          <Flag>
            <span className="text-base">
              <a href={href("changes")} className="underline decoration-edge underline-offset-4 hover:decoration-ink">
                {plural(waiting, "change from this machine waits", "changes from this machine wait")} for you
              </a>
              {!away && !machine.behind && ". Everything else here matches the library."}
            </span>
          </Flag>
        )}
        {machine.problems.map((problem) => (
          <Flag key={problem}>
            <span className="text-base">{problem}</span>
          </Flag>
        ))}
      </div>

      {machine.kept.length > 0 && (
        <div className="mt-4 max-w-[70ch]">
          <h3 className="font-semibold">Kept on {machine.name} only</h3>
          <p className="text-soft">Agent Hangar leaves these files alone and sends them nowhere.</p>
          <ul className="mt-1">
            {machine.kept.map((item) => (
              <li key={item} className="flex flex-wrap items-baseline gap-x-3">
                <span className="font-mono text-sm [overflow-wrap:anywhere]">{item}</span>
                <Button
                  look="quiet"
                  disabled={busy}
                  onClick={() =>
                    act(
                      (api) => api.offerAgain(machine.id, item),
                      () =>
                        machine.self
                          ? `${item} waits in Changes again.`
                          : `Asked. ${item} shows up in Changes after ${machine.name} next checks in.`,
                    )
                  }
                >
                  Offer again
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}

      {machine.targets.length === 0 ? (
        <p className="mt-5 text-soft">
          Agent Hangar found no agent tool here. Install Claude Code, Codex or Antigravity on {machine.name} and it appears after the next report.
        </p>
      ) : (
        <table className="rows mt-5">
          <thead>
            <tr>
              <th scope="col" className="w-[30%]">Tool</th>
              <th scope="col" className="w-[22%]">Folder</th>
              <th scope="col" className="w-[20%]">Reads</th>
              <th scope="col" className="w-[14%]">Skills</th>
              <th scope="col" className="w-[14%]">Subagents</th>
            </tr>
          </thead>
          <tbody>
            {machine.targets.map((target) => {
              const own = (kind: Change["kind"]) =>
                overview.changes.filter(
                  (change) => change.origin === "found" && change.kind === kind && change.liveOn.includes(target.id),
                );
              const [ownInstructions, ownSkills, ownAgents] = [own("instructions"), own("skill"), own("agent")];
              return (
                <tr key={target.id}>
                  <td className="font-semibold">
                    {target.name}
                    {!target.standard && <span className="block text-sm font-normal text-soft">An extra copy you added by folder</span>}
                  </td>
                  <td data-label="Folder" className="font-mono text-sm leading-[1.375rem] [overflow-wrap:anywhere]">
                    {target.dir}
                  </td>
                  <td data-label="Reads">
                    {target.instructions ? (
                      <a href={href("library", `instructions/${target.instructions}`)} className="underline decoration-edge underline-offset-4 hover:decoration-ink">
                        {target.instructions}
                      </a>
                    ) : (
                      ownInstructions.length === 0 && <span className="text-soft">No instructions file</span>
                    )}
                    <Own changes={ownInstructions} />
                  </td>
                  <td data-label="Skills">
                    {(target.skills.length > 0 || ownSkills.length === 0) && <Names names={target.skills} one="skill" />}
                    <Own changes={ownSkills} />
                  </td>
                  <td data-label="Subagents">
                    {(target.agents.length > 0 || ownAgents.length === 0) && <Names names={target.agents} one="subagent" />}
                    <Own changes={ownAgents} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}

function StepSentence({ machine, away, head }: { machine: Machine; away: boolean; head: string }) {
  if (away) {
    return (
      <>
        Not seen since <Ago at={machine.seenAt} />. It is off or asleep, and catches up with the
        library when it is next switched on.
      </>
    );
  }
  if (machine.behind) {
    return (
      <>
        Behind. It has applied {machine.head}, and the library is at {head}. It catches up the next
        time it checks. That is within a minute where Agent Hangar's background program runs. Where it
        doesn't, it is at the next agent session or <code className="font-mono text-sm">hangar sync</code>.
      </>
    );
  }
  return <>In step with the library.</>;
}

/** Files a tool folder had before the machine joined, which still wait for a decision. */
function Own({ changes }: { changes: Change[] }) {
  if (changes.length === 0) return null;
  return (
    <ul className="text-sm">
      {changes.map((change) => (
        <li key={change.id}>
          <a href={href("changes", change.id)} className="underline decoration-edge underline-offset-4 hover:decoration-ink">
            {change.name}
          </a>
          <span className="text-soft">, its own, waiting</span>
        </li>
      ))}
    </ul>
  );
}

/** A count that opens to the names behind it. */
function Names({ names, one }: { names: string[]; one: string }) {
  if (names.length === 0) return <span className="text-soft">None</span>;
  return (
    <details>
      <summary className="underline decoration-edge underline-offset-4 marker:content-none hover:decoration-ink">
        {plural(names.length, one)}
      </summary>
      <ul className="mt-1 text-sm text-soft">
        {names.map((name) => (
          <li key={name}>{name}</li>
        ))}
      </ul>
    </details>
  );
}
