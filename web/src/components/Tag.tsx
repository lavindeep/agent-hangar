import type { Machine } from "../api/types";
import { cx } from "./ui";

const sizes = { xs: "size-4 rounded", sm: "size-5 rounded-[5px]", md: "size-7 rounded-md", lg: "size-10 rounded-lg" } as const;

// A tail fin seen from the side, nose to the left: a swept leading edge, an upright trailing
// edge, and a wide root.
export const fin = "M1.5 36H30.5V31L28.4 5.5Q28 2 24.6 2H17.8Q15 2 13.6 4.4L1.5 31Z";

/**
 * A machine's avatar: its tail fin on a tile in its own colour. It is decoration for sighted
 * readers, so the machine's name must appear in words beside it. A machine that is off or
 * asleep turns grey with a dashed edge.
 */
export function Tag({
  machine,
  size = "md",
  away = false,
  className,
}: {
  machine: Pick<Machine, "name" | "tag">;
  size?: keyof typeof sizes;
  away?: boolean;
  className?: string;
}) {
  const colour = away ? "var(--color-faint)" : `var(--color-tag-${machine.tag % 6})`;
  return (
    <span
      aria-hidden="true"
      style={{
        backgroundColor: `color-mix(in oklab, ${colour} ${away ? 10 : 18}%, transparent)`,
        borderColor: `color-mix(in oklab, ${colour} ${away ? 45 : 30}%, transparent)`,
      }}
      className={cx(
        "inline-grid shrink-0 place-items-center overflow-hidden border",
        away && "border-dashed",
        sizes[size],
        className,
      )}
    >
      <svg viewBox="0 0 32 36" className="h-[58%] w-auto translate-y-[6%]">
        <path d={fin} fill={colour} />
      </svg>
    </span>
  );
}
