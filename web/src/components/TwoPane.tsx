import type { ReactNode } from "react";
import { rowName } from "../lib/hangar";
import { cx } from "./ui";

/**
 * A list beside the selected item. On a phone there is room for one, so the list shows until
 * the owner picks something (`picked`), and the item shows after that.
 */
export function TwoPane({
  label,
  list,
  detail,
  picked,
}: {
  label: string;
  list: ReactNode;
  detail: ReactNode;
  picked: boolean;
}) {
  return (
    <div className="flex flex-1 flex-col lg:grid lg:grid-cols-[minmax(18rem,22rem)_minmax(0,1fr)]">
      <section aria-label={label} className={cx("lg:border-r lg:border-line", picked && "max-lg:hidden")}>
        <div data-list className="overflow-x-clip lg:sticky lg:top-0 lg:max-h-[100cqh] lg:overflow-y-auto">{list}</div>
      </section>
      <div className={cx("flex min-w-0 flex-1 flex-col", !picked && "max-lg:hidden")}>{detail}</div>
    </div>
  );
}

/** The heading row at the top of a list pane. */
export function PaneHeader({ children }: { children: ReactNode }) {
  return <div className="flex min-h-14 items-center gap-2 border-b border-line px-4">{children}</div>;
}

/**
 * One selectable row in the list pane. It slides into place when rows above it go. Below lg the list shows alone, so no row is marked.
 * A `lead`, such as a checkbox, sits at the row's start beside its link rather than in it.
 */
export function PaneRow({
  id,
  to,
  current,
  lead,
  children,
}: {
  id: string;
  to: string;
  current: boolean;
  lead?: ReactNode;
  children: ReactNode;
}) {
  return (
    <li data-row style={{ viewTransitionName: rowName(id) }} className="relative px-2 py-0.5">
      {lead !== undefined && <div className="absolute top-0.5 left-2 z-10 flex h-13 w-9">{lead}</div>}
      <a
        href={to}
        aria-current={current ? "true" : undefined}
        className={cx(
          "flex items-start gap-3 rounded-lg px-2.5 py-2.5 transition-colors duration-150 hover:bg-hover lg:aria-[current]:bg-selected",
          lead !== undefined && "pl-9.5",
        )}
      >
        {children}
      </a>
    </li>
  );
}
