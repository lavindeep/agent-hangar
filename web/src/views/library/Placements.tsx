import { Fragment, useState } from "react";
import { tools } from "../../api/client";
import type { Selector, Skill } from "../../api/types";
import { Button } from "../../components/ui";
import { href, useHangar } from "../../lib/hangar";
import { futureInstalls, goesTo, places, toolNames } from "../../lib/words";
import { Lines, fileLink } from "./parts";

/** What skills and subagents share: a name, where it is limited to, and who has it. */
interface Placed {
  name: string;
  only: Selector[] | null;
  recipients: string[];
  description?: string;
  source?: Skill["source"];
}

type Kind = "skill" | "agent";

const filePath = (kind: Kind, name: string) =>
  kind === "skill" ? `skills/${name}/SKILL.md` : `agents/${name}.md`;

export function Placements({ kind, items, empty }: { kind: Kind; items: Placed[]; empty: string }) {
  const hangar = useHangar();
  const [editing, setEditing] = useState<string | null>(null);
  if (items.length === 0) return <p className="max-w-[70ch] text-soft">{empty}</p>;
  return (
    <table className="rows">
      <thead>
        <tr>
          <th scope="col" className="w-[36%]">Name</th>
          <th scope="col" className="w-[24%]">Goes to</th>
          <th scope="col" className="w-[22%]">Has it now</th>
          <th scope="col" className="w-[18%]">
            <span className="sr-only">Change</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {items.map((item) => (
          <Fragment key={item.name}>
            <tr>
              <td>
                <a href={href("library", filePath(kind, item.name))} className={fileLink}>
                  {item.name}
                </a>
                {item.description && <span className="mt-0.5 block text-sm text-soft">{item.description}</span>}
                {item.source && (
                  <span className="mt-0.5 block text-sm text-soft [overflow-wrap:anywhere]">
                    Imported from {item.source.url.replace(/^https?:\/\//, "")}, pinned at {item.source.commit}
                  </span>
                )}
              </td>
              <td data-label="Goes to">
                <span>
                  {goesTo(item.only, hangar)}
                  <span className="block text-sm text-soft">{futureInstalls(item.only, hangar)}</span>
                </span>
              </td>
              <td data-label="Has it now">
                <Lines of={places(item.recipients, hangar)} />
              </td>
              <td className="md:text-right">
                <Button
                  aria-expanded={editing === item.name}
                  onClick={() => setEditing(editing === item.name ? null : item.name)}
                  className="whitespace-nowrap max-md:mt-1.5"
                >
                  Change where it goes
                </Button>
              </td>
            </tr>
            {editing === item.name && (
              <tr>
                <td colSpan={4} className="bg-surface px-4!">
                  <LimitEditor kind={kind} item={item} onClose={() => setEditing(null)} />
                </td>
              </tr>
            )}
          </Fragment>
        ))}
      </tbody>
    </table>
  );
}

/** Tick the places an item may go, or send it everywhere again. */
function LimitEditor({ kind, item, onClose }: { kind: Kind; item: Placed; onClose: () => void }) {
  const hangar = useHangar();
  const { act, busy, overview, targets } = hangar;
  const [picked, setPicked] = useState<ReadonlySet<Selector>>(() => new Set(item.only));

  const toggle = (selector: Selector) =>
    setPicked((last) => {
      const next = new Set(last);
      if (!next.delete(selector)) next.add(selector);
      return next;
    });

  const groups = [
    {
      legend: "One tool, on every machine",
      options: tools.map((tool) => ({ selector: `tool:${tool}`, label: toolNames[tool] })),
    },
    {
      legend: "Every tool on one machine",
      options: overview.machines.map(({ id, name }) => ({ selector: `machine:${id}`, label: name })),
    },
    {
      legend: "One tool on one machine",
      options: [...targets.values()].map(({ target, machine }) => ({
        selector: `target:${target.id}`,
        label: `${target.name} on ${machine.name}`,
      })),
    },
  ];

  const only = [...picked];
  const save = (next: Selector[] | null) =>
    act(
      (api) => api.assignOnly({ kind, name: item.name, only: next }),
      () =>
        next
          ? `Limited. ${item.name} now goes ${goesTo(next, hangar).replace("Only", "only")}.`
          : `Sent everywhere. Every tool on every machine gets ${item.name}.`,
    ).then((saved) => saved && onClose());

  return (
    <div className="py-2">
      <p className="max-w-[70ch]">
        Tick the places {item.name} may go. It goes to anything that matches at least one tick.
      </p>
      <div className="mt-3 grid gap-x-8 gap-y-4 md:grid-cols-3">
        {groups.map((group) => (
          <fieldset key={group.legend}>
            <legend className="text-sm text-soft">{group.legend}</legend>
            {group.options.map(({ selector, label }) => (
              <label key={selector} className="flex min-h-8 items-center gap-2.5">
                <input
                  type="checkbox"
                  checked={picked.has(selector)}
                  onChange={() => toggle(selector)}
                  className="size-4 accent-ink"
                />
                {label}
              </label>
            ))}
          </fieldset>
        ))}
      </div>
      {only.length > 0 && <p className="mt-3 max-w-[70ch] text-soft">{futureInstalls(only, hangar)}</p>}
      <div className="mt-4 flex flex-wrap gap-2">
        <Button look="solid" disabled={busy || only.length === 0} onClick={() => void save(only)}>
          Limit to these
        </Button>
        <Button disabled={busy || item.only === null} onClick={() => void save(null)}>
          Send everywhere
        </Button>
        <Button look="quiet" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
