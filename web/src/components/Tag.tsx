import type { Machine } from "../api/types";
import { cx } from "./ui";

const widths = { sm: 22, md: 28, lg: 40 } as const;

// A cattle ear tag: a stud with a hole, a neck, and a flag that carries the print.
const outline =
  "M14 1A5 5 0 0 1 18.2 8.7C17.6 9.8 17.4 11 17.6 12L25.2 15.6Q27 16.5 27 18.6L27 31Q27 35 23 35L5 35Q1 35 1 31L1 18.6Q1 16.5 2.8 15.6L10.4 12C10.6 11 10.4 9.8 9.8 8.7A5 5 0 0 1 14 1ZM14 4a2 2 0 1 0 .01 0Z";

/** Two letters to print on the tag: "studio-mac" gives SM, "linuxbox" gives LI. */
function mark(name: string): string {
  const [first = "?", second] = name.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  return (second ? first.charAt(0) + second.charAt(0) : first.slice(0, 2)).toUpperCase();
}

/**
 * A machine's ear tag. It is decoration for sighted readers, so the machine's name must
 * appear in words beside it. A machine that is off gets a hollow tag.
 */
export function Tag({
  machine,
  size = "md",
  away = false,
  className,
}: {
  machine: Pick<Machine, "name" | "tag">;
  size?: keyof typeof widths;
  away?: boolean;
  className?: string;
}) {
  const colour = `var(--color-tag-${machine.tag % 6})`;
  return (
    <svg
      viewBox="0 0 28 36"
      width={widths[size]}
      height={(widths[size] * 36) / 28}
      aria-hidden="true"
      className={cx("shrink-0 overflow-visible", className)}
    >
      <path
        d={outline}
        fillRule="evenodd"
        fill={away ? "var(--color-paper)" : colour}
        stroke={colour}
        strokeWidth={away ? 1.5 : 0}
      />
      <text
        x="14"
        y="30"
        textAnchor="middle"
        fontSize="12.5"
        fill={away ? "currentColor" : "var(--color-tag-ink)"}
        className="font-extrabold font-stretch-[62%]"
      >
        {mark(machine.name)}
      </text>
    </svg>
  );
}
