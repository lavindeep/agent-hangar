import { Check, CircleAlert, Clock, ChevronDown, ListFilter, Search } from "lucide-react";
import { useHangar } from "../lib/hangar";
import { type Report, plural } from "../lib/words";
import { Ago, cx } from "./ui";

export type Filter = { name: string; matches: (report: Report) => boolean };
export const allMachines: Filter = { name: "All machines", matches: () => true };

const filters: Filter[] = [
  allMachines,
  { name: "Problems", matches: ({ state }) => state.status === "problem" || state.status === "no-tools" },
  { name: "Not seen recently", matches: ({ state }) => state.away },
  { name: "To review", matches: ({ state }) => state.waiting > 0 },
  { name: "Waiting for sync", matches: ({ state }) => state.status === "unknown" || state.status === "updating" },
  { name: "Synced", matches: ({ state }) => state.status === "current" },
];
type FilterControl = { filter: Filter; onFilter: (filter: Filter) => void };

export function MachineFilters({ filter, onFilter }: FilterControl) {
  const { reports } = useHangar();
  const choices = filters.map((option) => ({ option, count: reports.filter(option.matches).length }))
    .filter(({ count, option }) => count > 0 || option === filter);
  if (choices.length < 2) return null;
  return (
    <label className="relative mb-2 inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-2 rounded-md px-2 text-sm text-muted hover:bg-hover focus-within:bg-selected lg:min-h-9">
      <ListFilter aria-hidden="true" className="size-4" />
      {filter === allMachines && reports.length > 7 && <span aria-hidden="true" className="sm:hidden">Filter</span>}
      <span aria-hidden="true" className={filter !== allMachines ? "font-medium text-fg" : reports.length > 7 ? "max-sm:hidden" : ""}>{filter.name}</span>
      <ChevronDown aria-hidden="true" className={reports.length > 7 ? "size-4 max-sm:hidden" : "size-4"} />
      <select className="absolute inset-0 size-full opacity-0" aria-label="Filter machines" value={filter.name}
        onChange={(event) => onFilter(filters.find((option) => option.name === event.currentTarget.value) ?? allMachines)}>
        {choices.map(({ option, count }) => <option key={option.name} value={option.name}>{option.name} ({count})</option>)}
      </select>
    </label>
  );
}

export function MachineStatus({ machine, state, compact = false, detail = false, row = false }: Report & { compact?: boolean; detail?: boolean; row?: boolean }) {
  const { status } = state;
  const waiting = detail ? 0 : state.waiting;
  const problems = machine.problems.length;
  const local = status === "current" && machine.targets.some((target) => target.own?.length);
  const label = {
    problem: plural(problems, "problem"),
    "no-tools": "No tools found",
    unknown: "No recent report",
    away: <>{!compact && (row ? "Seen " : "Last seen ")}<Ago at={machine.seenAt} plain short={compact || row} /></>,
    updating: state.sent || machine.behind ? "Waiting for sync" : "Updating",
    review: "",
    current: local && (row || detail) ? "Library synced" : "Synced",
  }[status];
  if (!label && !waiting) return null;
  const Icon = status === "current" ? Check : status === "problem" || status === "no-tools" ? CircleAlert : Clock;
  return (
    <span className={cx("flex flex-wrap items-center gap-x-2 text-muted", row && "flex-col items-end text-right md:flex-row md:justify-end md:gap-x-4", compact ? "text-caption leading-5" : "text-sm")}>
      {label && (
        <span className={cx("inline-flex min-w-0 items-center gap-1", status === "problem" && "font-medium text-bad",
          (status === "unknown" || status === "no-tools") && "text-warn")}>
          {(!detail || status === "current") && <Icon aria-hidden="true" className={cx("size-3.5 shrink-0", status === "current" && "text-ok")} />}
          {label}
        </span>
      )}
      {waiting > 0 && (
        <span className="whitespace-nowrap font-medium text-fg tabular-nums">{waiting} to review</span>
      )}
    </span>
  );
}

export function MachineSearch({ value, onChange, compact = false }: {
  value: string; onChange: (value: string) => void; compact?: boolean;
}) {
  return (
    <label className={cx("relative mb-2 block min-w-0", compact ? "shrink-0" : "flex-[1_1_12rem]")}>
      <Search aria-hidden="true" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted" />
      <input type="search" aria-label="Search machines" value={value} onChange={(event) => onChange(event.currentTarget.value)}
        className={cx("w-full min-w-0 rounded-md border border-line-strong bg-panel pr-2 pl-9 placeholder:text-faint", compact ? "h-9 text-sm" : "h-11 lg:h-9 lg:text-sm")}
        placeholder={compact ? "Jump to machine" : "Name, system or tool"} />
    </label>
  );
}
