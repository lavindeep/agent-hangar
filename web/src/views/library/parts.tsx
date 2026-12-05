import type { ReactNode } from "react";

export const fileLink = "font-semibold underline decoration-edge underline-offset-4 hover:decoration-ink";

export function Section({ title, intro, children }: { title: string; intro?: string; children: ReactNode }) {
  return (
    <section className="mt-11">
      <h2 className="text-xl font-bold">{title}</h2>
      {intro && <p className="mt-1 max-w-[70ch] text-soft">{intro}</p>}
      <div className="mt-4">{children}</div>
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
