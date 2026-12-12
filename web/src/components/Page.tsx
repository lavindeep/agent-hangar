import { ArrowLeft, Plus } from "lucide-react";
import type { ReactNode } from "react";
import { href, useFocusWhenLost } from "../lib/hangar";
import { cx } from "./ui";

const titles = { machines: "Machines", library: "Library", settings: "Settings" };

export function Page({ tab, title, add, action, intro, id, icon, children }: {
  tab: keyof typeof titles;
  title?: string;
  add?: string;
  action?: ReactNode;
  intro?: ReactNode;
  id?: string;
  icon?: ReactNode;
  children: ReactNode;
}) {
  const heading = useFocusWhenLost(title);
  return (
    <div className="mx-auto w-full max-w-[60rem] px-4 pt-5 pb-16 [overflow-wrap:anywhere] sm:px-8 sm:pt-9">
      {title && (
        <a href={href(tab)} className="-ml-1 mb-4 inline-flex min-h-11 items-center gap-1 rounded-md px-1.5 text-sm text-muted hover:bg-hover hover:text-fg">
          <ArrowLeft aria-hidden="true" className="size-4" />
          {titles[tab]}
        </a>
      )}
      <header className="mb-5 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 sm:mb-6">
        <div className="flex min-w-0 items-center gap-3">
          {icon}
          <h1 id={id} tabIndex={-1} ref={heading} className="min-w-0 text-[1.5rem] leading-8 font-semibold tracking-tight outline-none">
            {title ?? titles[tab]}
          </h1>
        </div>
        {add && (
          <a href={href(tab, "add")} className="inline-flex min-h-11 items-center gap-1.5 rounded-md border border-line-strong px-3 font-medium hover:bg-hover max-[375px]:px-2.5 max-[375px]:text-sm lg:min-h-9">
            <Plus aria-hidden="true" className="size-4" />
            {tab === "machines" ? <>Add<span className="-ml-0.5 max-[375px]:sr-only"> machine</span></> : add}
          </a>
        )}
        {intro && <div className={cx("col-span-full text-muted", !!icon && "pl-13", !!action && "sm:col-span-1")}>{intro}</div>}
        {action && <div className="col-span-full mt-3 sm:col-start-2 sm:row-span-2 sm:row-start-1 sm:mt-0">{action}</div>}
      </header>
      {children}
    </div>
  );
}
