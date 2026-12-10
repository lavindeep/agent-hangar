import { Globe, Link2, SlidersHorizontal } from "lucide-react";
import { Fragment, useState } from "react";
import { tools } from "../../api/client";
import type { Selector, Skill, Tool } from "../../api/types";
import { Button, Chip } from "../../components/ui";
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
  if (items.length === 0) return <p className="max-w-[70ch] px-4 py-4 text-muted sm:px-5">{empty}</p>;
  return (
    <table className="rows">
      <thead>
        <tr>
          <th scope="col" className="w-[36%]">Name</th>
          <th scope="col" className="w-[24%]">Goes to</th>
          <th scope="col" className="w-[22%]">Has it now</th>
          <th scope="col" className="w-[13rem]">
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
                {item.description && <span className="mt-0.5 block text-sm text-muted">{item.description}</span>}
                {item.source && (
                  <span className="mt-1 flex items-start gap-1.5 text-xs text-faint [overflow-wrap:anywhere]">
                    <Link2 aria-hidden="true" className="mt-px size-3.5 shrink-0" />
                    <span>
                      {item.source.url.replace(/^https?:\/\//, "")} at{" "}
                      <span className="font-mono">{item.source.commit}</span>
                    </span>
                  </span>
                )}
              </td>
              <td data-label="Goes to">
                <span>
                  {item.only ? (
                    goesTo(item.only, hangar)
                  ) : (
                    <Chip icon={Globe}>Everywhere</Chip>
                  )}
                </span>
              </td>
              <td data-label="Has it now">
                {/* "Everywhere" that every tool already has needs no second list of places. */}
                {!item.only && item.recipients.length === hangar.targets.size ? (
                  <span className="text-muted">All of them</span>
                ) : (
                  <Lines of={places(item.recipients, hangar)} />
                )}
              </td>
              <td className="md:text-right">
                <Button
                  look="ghost"
                  size="sm"
                  icon={SlidersHorizontal}
                  aria-expanded={editing === item.name}
                  onClick={() => setEditing(editing === item.name ? null : item.name)}
                  className="aria-expanded:bg-selected aria-expanded:text-fg max-md:mt-1.5 max-md:-ml-2.5 md:-my-1.5"
                >
                  Change where it goes
                </Button>
              </td>
            </tr>
            {editing === item.name && (
              <tr>
                <td colSpan={4} className="bg-bg/60 px-4! sm:px-5!">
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
  // Only Claude Code reads subagents.
  const readers: readonly Tool[] = kind === "agent" ? ["claude"] : tools;

  const toggle = (selector: Selector) =>
    setPicked((last) => {
      const next = new Set(last);
      if (!next.delete(selector)) next.add(selector);
      return next;
    });

  const groups = [
    {
      legend: "One tool, on every machine",
      options: readers.map((tool) => ({ selector: `tool:${tool}`, label: toolNames[tool] })),
    },
    {
      legend: kind === "agent" ? "Claude Code on one machine" : "Every tool on one machine",
      options: overview.machines
        .filter((machine) => kind !== "agent" || machine.targets.some((target) => target.tool === "claude"))
        .map(({ id, name }) => ({ selector: `machine:${id}`, label: name })),
    },
    {
      legend: "One tool on one machine",
      options: [...targets.values()].filter(({ target }) => readers.includes(target.tool)).map(({ target, machine }) => ({
        selector: `target:${target.id}`,
        label: `${target.name} on ${machine.name}`,
      })),
    },
  ];

  // A subagent's old limit to a place Claude Code isn't, such as Codex, is dropped on save.
  const offered = new Set(groups.flatMap((group) => group.options.map(({ selector }) => selector)));
  const only = [...picked].filter((selector) => kind !== "agent" || offered.has(selector));
  const later = futureInstalls(only, hangar);
  const save = (next: Selector[] | null) =>
    act(
      (api) => api.assignOnly({ kind, name: item.name, only: next }),
      () =>
        next
          ? <>Limited. <strong>{item.name}</strong> now goes {goesTo(next, hangar).replace("Only", "only")}.</>
          : kind === "agent"
            ? <>Sent everywhere. Claude Code on every machine gets <strong>{item.name}</strong>.</>
            : <>Sent everywhere. Every tool on every machine gets <strong>{item.name}</strong>.</>,
    ).then((saved) => saved && onClose());

  return (
    <div className="py-2">
      <p className="max-w-[70ch]">
        Tick the places {item.name} may go. It goes to anything that matches at least one tick.
      </p>
      <div className="mt-3 grid gap-x-8 gap-y-4 md:grid-cols-3">
        {groups.map((group) => (
          <fieldset key={group.legend}>
            <legend className="mb-1 text-xs font-medium text-muted">{group.legend}</legend>
            {group.options.map(({ selector, label }) => (
              <label key={selector} className="-mx-1.5 flex min-h-10 items-center gap-2.5 rounded-md px-1.5 transition-colors hover:bg-hover sm:min-h-8">
                <input
                  type="checkbox"
                  checked={picked.has(selector)}
                  onChange={() => toggle(selector)}
                  className="size-4 rounded accent-accent"
                />
                {label}
              </label>
            ))}
          </fieldset>
        ))}
      </div>
      {only.length > 0 && (
        <p className="mt-3 max-w-[70ch] text-sm text-muted">
          {kind === "agent" ? later.replace("A tool you add to", "Another Claude Code install you add to") : later}
        </p>
      )}
      <div className="mt-4 flex flex-wrap gap-2">
        <Button look="primary" disabled={busy || only.length === 0} onClick={() => void save(only)}>
          Limit to these
        </Button>
        <Button disabled={busy || item.only === null} onClick={() => void save(null)}>
          Send everywhere
        </Button>
        <Button look="ghost" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </div>
  );
}
