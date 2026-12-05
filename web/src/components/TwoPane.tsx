import type { ReactNode } from "react";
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
    <div className="flex-1 lg:grid lg:grid-cols-[minmax(20rem,25rem)_minmax(0,1fr)]">
      {/* The inset shadow draws the divider under the rows, so the selected row can cover it. */}
      <section
        aria-label={label}
        className={cx("lg:shadow-[inset_-1px_0_0_var(--color-line)]", picked && "max-lg:hidden")}
      >
        <div className="lg:sticky lg:top-0 lg:max-h-dvh lg:overflow-y-auto">{list}</div>
      </section>
      <div className={cx("flex min-w-0 flex-col bg-surface", !picked && "max-lg:hidden")}>{detail}</div>
    </div>
  );
}

/** One selectable row in the list pane. */
export function PaneRow({ to, current, children }: { to: string; current: boolean; children: ReactNode }) {
  return (
    <li>
      <a
        href={to}
        aria-current={current ? "true" : undefined}
        className="flex items-start gap-3 border-b border-line py-3 pr-4 pl-4 -outline-offset-2 hover:bg-ink/4 sm:pl-6 lg:aria-[current]:bg-surface"
      >
        {children}
      </a>
    </li>
  );
}
