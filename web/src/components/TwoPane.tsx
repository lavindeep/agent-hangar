import { type ReactNode, useLayoutEffect, useRef } from "react";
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
        <div data-list className="overflow-x-clip lg:sticky lg:top-0 lg:max-h-[calc(100cqh-var(--selection-room,0px))] lg:overflow-y-auto">{list}</div>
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
 * One selectable row in the list pane. Below lg the list shows alone, so no row is marked.
 * A `lead`, such as a checkbox, sits at the row's start beside its link rather than in it.
 */
export function PaneRow({
  to,
  current,
  lead,
  children,
}: {
  to: string;
  current: boolean;
  lead?: ReactNode;
  children: ReactNode;
}) {
  const row = useRef<HTMLLIElement>(null);
  useLayoutEffect(() => {
    const selected = row.current;
    if (!current || !selected) return;
    const reveal = () => {
      if (matchMedia("(width >= 64rem)").matches) selected.scrollIntoView({ block: "nearest" });
    };
    reveal();
    // A new font size can move an open entry out of view after navigation.
    const observer = new ResizeObserver(reveal);
    observer.observe(selected);
    return () => observer.disconnect();
  }, [current]);
  return (
    <li ref={row} data-row className="relative">
      {lead != null && <div className="absolute inset-y-0 left-0 z-10 flex w-11">{lead}</div>}
      <a
        href={to}
        aria-current={current ? "true" : undefined}
        className={cx(
          "flex min-h-11 items-center gap-3 px-4 py-2 hover:bg-hover focus-visible:bg-hover lg:aria-[current]:bg-selected",
          lead !== undefined && "pl-11",
        )}
      >
        {children}
      </a>
    </li>
  );
}
