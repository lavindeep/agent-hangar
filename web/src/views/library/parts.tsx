import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

export const fileLink = "font-medium text-fg underline decoration-transparent underline-offset-4 transition-colors hover:text-accent hover:decoration-current";

/** One part of the library as a card: an icon, a title, a line about it, and its table or form. */
export function Section({
  id,
  icon: Icon,
  title,
  intro,
  aside,
  children,
}: {
  id: string;
  icon: LucideIcon;
  title: string;
  intro?: ReactNode;
  aside?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section
      id={id}
      aria-labelledby={`${id}-title`}
      className="scroll-mt-20 overflow-hidden rounded-xl border border-line bg-panel shadow-(--shadow-card)"
    >
      <div className="flex flex-wrap items-start gap-3 p-4 sm:px-5">
        <span aria-hidden="true" className="grid size-8 shrink-0 place-items-center rounded-lg border border-line bg-raised text-muted">
          <Icon className="size-4" strokeWidth={1.75} />
        </span>
        <div className="min-w-0 flex-1">
          <h2 id={`${id}-title`} className="font-semibold">
            {title}
          </h2>
          {intro && <p className="max-w-[70ch] text-sm text-muted">{intro}</p>}
        </div>
        {aside}
      </div>
      <div className="border-t border-line">{children}</div>
    </section>
  );
}

/** Several short entries in one table cell, one to a line. */
export function Lines({ of }: { of: string[] }) {
  return (
    <span>
      {of.map((line) => (
        <span key={line} className="block">
          {line}
        </span>
      ))}
    </span>
  );
}
