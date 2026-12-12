import {
  Check,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  Clock,
  Copy,
  Eye,
  History as HistoryIcon,
  Inbox,
  KeyRound,
  Library as LibraryIcon,
  LoaderCircle,
  Menu,
  Monitor,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  RotateCw,
  Unplug,
  X,
  Zap,
  type LucideIcon,
} from "lucide-react";
import { createPortal } from "react-dom";
import { createContext, type CSSProperties, Fragment, type MouseEvent, type ReactNode, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { type Api, unpaired, unreachable } from "./api/client";
import type { Change, Machine, Mode, Overview } from "./api/types";
import { copyKey, isSidebarKey, sidebarKey, sidebarShortcut } from "./components/icons";
import { fin, Tag } from "./components/Tag";
import { Ago, Button, Confirm, Direction, IconButton, WithTip, cx, fieldLook, useTip } from "./components/ui";
import {
  HangarContext,
  errorText,
  href,
  noteDecision,
  noteFollow,
  tabs,
  tookMoveOn,
  transition,
  useHangar,
  useMedia,
  useNow,
  useOverview,
  useRoute,
  type Hangar,
  type Tab,
} from "./lib/hangar";
import { ago, isAway, kindNames, list, machineState, plural, type TargetRef } from "./lib/words";
import { Changes } from "./views/Changes";
import { History } from "./views/History";
import { Library } from "./views/Library";
import { Machines } from "./views/Machines";

const tabNames: Record<Tab, string> = {
  changes: "Changes",
  machines: "Machines",
  library: "Library",
  history: "History",
};

const tabIcons: Record<Tab, LucideIcon> = {
  changes: Inbox,
  machines: Monitor,
  library: LibraryIcon,
  history: HistoryIcon,
};

interface Notice {
  tone: "done" | "error";
  text: ReactNode;
  /** Tells two notices with the same text apart, so the second one starts its own timer. */
  id: number;
  /** An action that got no answer, which stops being true once the connection is back. */
  unanswered?: boolean;
  /** A check's findings: each row links what it names, and the list stays until dismissed. */
  findings?: boolean;
}

function indexOf(overview: Overview) {
  const refs = overview.machines.flatMap((machine) =>
    machine.targets.map((target): [string, TargetRef] => [target.id, { target, machine }]),
  );
  return {
    machines: new Map(overview.machines.map((machine) => [machine.id, machine])),
    targets: new Map(refs),
  };
}

export function App({ api }: { api: Api }) {
  const { overview, error, apply, refresh, during } = useOverview(api);
  const route = useRoute();
  const now = useNow();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<Notice | null>(null);
  const noticeNow = useRef(notice);
  noticeNow.current = notice;
  // What the status region says, set when it happens. A done notice and a newly opened view are
  // announced; following a link in the sidebar moves no focus, so the view's name is the only cue.
  const [spoken, setSpoken] = useState<ReactNode>("");
  const shownTab = useRef(route.tab);
  useEffect(() => {
    if (shownTab.current === route.tab) return;
    shownTab.current = route.tab;
    setSpoken(tabNames[route.tab]);
  }, [route.tab]);

  // A new view, a newly opened change or entry, and a list returned to all start at the top.
  // A picked machine scrolls its own card into view, and a library file opens and closes over the page.
  const shownView = useRef(route);
  useLayoutEffect(() => {
    const before = shownView.current;
    shownView.current = route;
    const opened = route.item !== null && route.item !== before.item && (route.tab === "changes" || route.tab === "history");
    const backToList = route.item === null && before.item !== null && route.tab !== "library";
    const machinePicked = route.tab === "machines" && route.item !== null;
    if (!machinePicked && (route.tab !== before.tab || opened || backToList)) {
      document.querySelector("main")?.scrollTo(0, 0);
      window.scrollTo(0, 0);
    }
    // A list keeps its place while its items open, and starts at the top in a view just arrived at.
    if (route.tab !== before.tab) document.querySelector("[data-list]")?.scrollTo(0, 0);
  }, [route]);

  // Following a link to the page already shown changes nothing in the address, so it is taken as a
  // request for that page's top.
  useEffect(() => {
    const onClick = (event: globalThis.MouseEvent) => {
      const link = event.target instanceof Element ? event.target.closest("a[href^='#/']") : null;
      if (!link || event.defaultPrevented || isNewTabClick(event) || link.getAttribute("href") !== location.hash) return;
      document.querySelector("main")?.scrollTo({ top: 0 });
      document.querySelector("[data-list]")?.scrollTo({ top: 0 });
      window.scrollTo({ top: 0 });
    };
    document.addEventListener("click", onClick);
    return () => document.removeEventListener("click", onClick);
  }, []);

  // A done notice is about what was just decided, so it goes when another item opens. It stays
  // when the page itself moved the address on.
  const shownItem = useRef(route.item);
  useEffect(() => {
    const movedOn = tookMoveOn();
    if (shownItem.current === route.item) return;
    shownItem.current = route.item;
    if (movedOn) return;
    setNotice((current) => (current?.tone === "done" && !current.findings ? null : current));
  }, [route.item]);

  const act = useCallback<Hangar["act"]>(
    async (run, done, options) => {
      // An action started in the phone menu reports back on the page, so the menu makes way after.
      // The menu is modal, so an action that starts while it is open was started in it. Focus can't
      // tell: Safari doesn't focus a button that is clicked.
      const fromDrawer = document.querySelector("dialog[data-drawer][open]");
      let keepMenu = false;
      // Emptying the live region first lets a repeated message be announced again.
      setNotice(null);
      setSpoken("");
      noteDecision();
      setBusy(true);
      try {
        const next = await during(run(api));
        apply(next, options?.still);
        const result = done(next);
        const quiet = result !== null && typeof result === "object" && "quiet" in result;
        // A quiet result is shown and announced by the control that asked, so the menu stays open.
        // If the owner closed the menu while it ran, the result has nowhere to show but a notice.
        const unseen = fromDrawer instanceof HTMLDialogElement && !fromDrawer.open;
        if (quiet && !unseen) keepMenu = true;
        else if (result !== null && typeof result === "object" && "findings" in result) {
          setNotice({ tone: "done", text: result.findings, id: performance.now(), findings: true });
          setSpoken(result.spoken);
        } else {
          const text = quiet ? result.quiet : result;
          setNotice({ tone: "done", text, id: performance.now() });
          setSpoken(text);
        }
        return true;
      } catch (cause) {
        const text = errorText(cause);
        setNotice({ tone: "error", text, id: performance.now(), unanswered: text === unreachable || undefined });
        return false;
      } finally {
        const drawer = fromDrawer instanceof HTMLDialogElement && fromDrawer.open && !keepMenu ? fromDrawer : null;
        if (drawer) {
          // A confirm dialog opened from the menu is modal, which would keep the menu button inert.
          for (const inner of drawer.querySelectorAll("dialog[open]")) (inner as HTMLDialogElement).close();
          drawer.close();
          document.querySelector<HTMLElement>("[data-menu-button]")?.focus();
        }
        setBusy(false);
      }
    },
    [api, apply],
  );

  // Only the notice that asked goes, so one that left as a newer one arrived can't take it along.
  const dismiss = useCallback((id: number) => setNotice((current) => (current?.id === id ? null : current)), []);

  // The owner's choice to hide the sidebar for a wider panel, kept across visits where the browser allows.
  const [sidebarHidden, setSidebarHidden] = useState(() => {
    try {
      return localStorage.getItem("hangar.sidebar") === "hidden";
    } catch {
      return false;
    }
  });
  const hadFocus = useRef<Element | null>(null);
  const reading = useRef<{ at: Element; top: number } | null>(null);
  const toggleSidebar = useCallback((hide: boolean) => {
    hadFocus.current = document.activeElement;
    reading.current = readingLine();
    // The panel grows or shrinks into place instead of jumping.
    transition(() => setSidebarHidden(hide), "sidebar");
    try {
      localStorage.setItem("hangar.sidebar", hide ? "hidden" : "shown");
    } catch {
      // Private windows can refuse storage; the choice then lasts for this visit.
    }
  }, []);
  // Whatever had focus may have gone with its layout: a view link moves to the same view in the other
  // layout, and a toggle to the one that undoes it.
  const laidOut = useRef(sidebarHidden);
  useLayoutEffect(() => {
    if (laidOut.current === sidebarHidden) return;
    laidOut.current = sidebarHidden;
    const had = hadFocus.current;
    if (had && had !== document.body) carryFocus("[data-sidebar-toggle]", had);
    // The panel's text reflows to the new width and the panel itself moves, so the line being read is
    // put back at the same depth in the panel.
    const line = reading.current;
    reading.current = null;
    const main = document.querySelector("main");
    if (line?.at.isConnected && main) {
      main.scrollTop += line.at.getBoundingClientRect().top - main.getBoundingClientRect().top - line.top;
    }
  }, [sidebarHidden]);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!isSidebarKey(event) || !window.matchMedia("(width >= 64rem)").matches) return;
      event.preventDefault();
      toggleSidebar(!sidebarHidden);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [sidebarHidden, toggleSidebar]);

  const down = error !== null && overview === null;

  // Below lg the page scrolls, so once the offline banner's words have gone up past the bar a strip
  // under the bar keeps saying so.
  const bannerText = useRef<HTMLSpanElement>(null);
  const [bannerGone, setBannerGone] = useState(false);
  useEffect(() => {
    const shown = bannerText.current;
    if (!shown) return setBannerGone(false);
    const observer = new IntersectionObserver(([entry]) => {
      setBannerGone(entry !== undefined && !entry.isIntersecting && entry.boundingClientRect.top < 57);
    }, { rootMargin: "-57px 0px 0px 0px" });
    observer.observe(shown);
    return () => observer.disconnect();
  }, [error]);
  useEffect(() => {
    document.title = error === unpaired ? "Pair this device · Agent Hangar" : down ? "Can't reach · Agent Hangar" : `${tabNames[route.tab]} · Agent Hangar`;
  }, [route.tab, down, error]);

  // When the program answers again after an error, say so, and pick up focus the down page dropped.
  // A page that kept its last report dropped nothing, so Tab still starts at the top.
  const wasDown = useRef<"screen" | "report" | null>(null);
  useEffect(() => {
    if (error) {
      if (wasDown.current !== "screen") wasDown.current = down ? "screen" : "report";
      return;
    }
    if (!wasDown.current || !overview) return;
    const fromScreen = wasDown.current === "screen";
    wasDown.current = null;
    // An action's own result, done or failed, matters more than the reconnect, so it stays, unless it
    // only said the connection was gone.
    if (noticeNow.current === null || noticeNow.current.unanswered) {
      setNotice({ tone: "done", text: "Reconnected to Agent Hangar.", id: performance.now() });
      setSpoken("Reconnected to Agent Hangar.");
    }
    if (fromScreen && (!document.activeElement || document.activeElement === document.body)) {
      document.querySelector<HTMLElement>("main")?.focus({ preventScroll: true });
    }
  }, [error, overview, down]);

  // Mounted in every state, so screen readers announce what is put in it.
  const status = (
    <p role="status" className="sr-only">
      {spoken}
    </p>
  );

  const hangar = useMemo(
    () => overview && { api, overview, now, busy, act, ...indexOf(overview) },
    [api, overview, now, busy, act],
  );

  // A device that isn't paired, or was unpaired while this page was open, sees nothing else.
  if (!hangar || error === unpaired) {
    return (
      <>
        {status}
        <div className="flex min-h-dvh flex-col">
          <header className="flex h-14 items-center px-5 lg:h-18 lg:px-[1.125rem]">
            <Wordmark />
          </header>
          <main className="grid flex-1 place-items-center pb-14 [@media(height<32rem)]:pb-4">
            {error === unpaired ? (
              <Pair api={api} />
            ) : error ? (
              <Down retry={refresh} />
            ) : (
              <Direction level="h1" title="Reading what each machine reported" className="appear-late">
                <span aria-hidden="true" className="mx-auto mt-3 block h-1 w-32 overflow-hidden rounded-full skeleton" />
              </Direction>
            )}
          </main>
        </div>
      </>
    );
  }

  const view = {
    changes: <Changes selected={route.item} />,
    machines: <Machines focused={route.item} />,
    library: <Library viewing={route.item} />,
    history: <History selected={route.item} />,
  }[route.tab];

  return (
    <>
      {status}
      <HangarContext value={hangar}>
        <CheckProvider>
          <a
            href="#main"
            onClick={(event) => {
              event.preventDefault();
              const main = document.querySelector("main");
              // Below lg the page scrolls, so the content's start is brought into view as well.
              main?.scrollTo({ top: 0 });
              main?.scrollIntoView({ block: "start" });
              main?.focus({ preventScroll: true });
            }}
            className="fixed top-2 left-3 z-50 flex h-10 leading-5 -outline-offset-2 -translate-y-20 lg:top-5 lg:h-8 items-center rounded-md bg-raised px-4 font-medium focus:translate-y-0 focus:shadow-(--shadow-pop)"
          >
            Skip to content
          </a>
          {/* From lg up the frame stays put and only the panel scrolls. With the sidebar hidden, the
              tablet bar takes its place, so the panel gets the full width. */}
          <div
            className={cx(
              "min-h-dvh lg:grid lg:h-dvh lg:overflow-hidden",
              sidebarHidden ? "lg:grid-cols-[minmax(0,1fr)]" : "lg:grid-cols-[14rem_minmax(0,1fr)] xl:grid-cols-[15.5rem_minmax(0,1fr)]",
            )}
          >
            {!sidebarHidden && (
              <aside className="h-dvh bg-bg [view-transition-name:sidebar] max-lg:hidden">
                <Sidebar current={route.tab} item={route.item} onHide={() => toggleSidebar(true)} />
              </aside>
            )}
            <div className="flex min-h-dvh min-w-0 flex-col lg:h-dvh lg:min-h-0">
              <MobileBar
                current={route.tab}
                item={route.item}
                sidebarHidden={sidebarHidden}
                onShowSidebar={() => toggleSidebar(false)}
              />
              {error && bannerGone && (
                <p
                  aria-hidden="true"
                  className="appear fixed inset-x-0 top-[57px] z-10 flex h-8 items-center gap-2 border-b border-warn/25 [background:linear-gradient(var(--color-warn-wash),var(--color-warn-wash)),var(--color-bg)] px-4 text-xs/4 font-medium text-warn lg:hidden"
                >
                  <Unplug className="size-3.5 shrink-0" strokeWidth={2} />
                  <span className="truncate">
                    {navigator.onLine ? "Can't reach Agent Hangar. Showing its last report." : "Offline. Showing the last report."}
                  </span>
                </p>
              )}
              {error && (
                <p
                  role="alert"
                  data-offline
                  className={cx(
                    "mx-2 mt-2 flex items-start gap-x-2.5 rounded-lg border border-warn/25 bg-warn-wash px-3.5 py-2.5 leading-5 max-lg:mb-2 md:min-h-10 md:items-center md:px-4 md:py-1.5 lg:mx-0 lg:mr-2 lg:rounded-xl",
                    // One line on the brand's line, so the panel starts where it does with the bar.
                    sidebarHidden ? "lg:mb-2 lg:ml-2" : "lg:mt-4",
                    // Its last rows would peek out under the strip that took over from it. Only its look
                    // goes, so screen readers still find the full message.
                    bannerGone && "max-lg:pointer-events-none max-lg:opacity-0",
                  )}
                >
                  <Unplug aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warn md:mt-0" />
                  {/* A browser with no network needs a network, not a service restart on the host. */}
                  {/* The message and the command each keep their own line when both don't fit. */}
                  <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
                    <span ref={bannerText} className="min-w-0 grow basis-auto text-pretty [overflow-wrap:anywhere]">
                      {navigator.onLine ? "Can't reach Agent Hangar." : "You're offline."} Last report from{" "}
                      {host(overview?.machines)}.
                    </span>
                    {navigator.onLine && (
                      <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-muted [overflow-wrap:anywhere]">
                        Not running? On {host(overview?.machines)}, run
                        {/* Hidden under the strip, so Tab doesn't scroll the page back up to it. */}
                        <CopyChip text="hangar service install" tabIndex={bannerGone ? -1 : undefined} />
                      </span>
                    )}
                  </span>
                </p>
              )}
              {/* Fixed above the page, but read before it, so its links come right after the bar's. */}
              {notice && <NoticeBar key={notice.id} notice={notice} onDismiss={dismiss} />}
              <main
                id="main"
                tabIndex={-1}
                className={cx(
                  "flex flex-1 flex-col bg-panel outline-none [view-transition-name:panel] lg:relative lg:[container-type:size] lg:my-2 lg:mr-2 lg:min-h-0 lg:overflow-y-auto lg:rounded-xl lg:border lg:border-line lg:shadow-(--shadow-card) lg:[scrollbar-color:var(--color-line-strong)_transparent] lg:[scrollbar-width:thin]",
                  // The bar above already leaves the gap a sidebar-less panel needs.
                  sidebarHidden && "lg:mt-0 lg:ml-2",
                )}
              >
                {view}
              </main>
            </div>
          </div>
        </CheckProvider>
      </HangarContext>
    </>
  );
}

/**
 * Puts focus back in sight after a layout change hid the element that had it: on a visible link to
 * the same place, or else on the first visible match of `fallback`.
 */
function carryFocus(fallback: string, had: Element | null) {
  const now = document.activeElement;
  if (now instanceof HTMLElement && now !== document.body && now.checkVisibility()) return;
  const to = had instanceof HTMLAnchorElement ? had.getAttribute("href") : null;
  const key = had instanceof HTMLElement ? had.dataset.focusKey : undefined;
  const visible = (selector: string) =>
    [...document.querySelectorAll<HTMLElement>(selector)].find((element) => element.checkVisibility());
  // A twin control first, then a view link in a nav, so Changes isn't mistaken for the brand, which
  // goes to the same place.
  const same = key
    ? visible(`[data-focus-key="${CSS.escape(key)}"]`)
    : to
      ? (visible(`nav a[href="${CSS.escape(to)}"]`) ?? visible(`a[href="${CSS.escape(to)}"]`))
      : undefined;
  const target = same ?? visible(fallback);
  target?.focus({ preventScroll: true });
}

/** The text at the top of what the panel shows, below its pinned header, and how far down the panel it sits. */
function readingLine() {
  const main = document.querySelector("main");
  if (!main || main.scrollTop === 0) return null;
  const box = main.getBoundingClientRect();
  const at = document
    .elementsFromPoint(box.left + box.width * 0.75, box.top + 72)
    .find((element) => main.contains(element) && element !== main);
  return at ? { at, top: at.getBoundingClientRect().top - box.top } : null;
}

/** A click meant for a new tab or window, which a link should leave to the browser. */
const isNewTabClick = (event: Pick<MouseEvent, "button" | "metaKey" | "ctrlKey" | "shiftKey" | "altKey">) =>
  event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;

/** Brings an already open machine's card back into view, as following its link again would. */
function revisitMachine(id: string) {
  const heading = document.getElementById(id);
  heading?.closest("section")?.scrollIntoView({ block: "start" });
  heading?.focus({ preventScroll: true });
}

/**
 * The machine serving this page: its name from the last report, which the owner knows it by even
 * when the page is open under another address, or else the address.
 */
const host = (machines: Machine[] = []) =>
  machines.find((machine) => machine.self)?.name ??
  (["localhost", "127.0.0.1", "[::1]"].includes(location.hostname) ? "this machine" : location.hostname);

/** The app's mark: a tail fin on a blue-to-violet tile. */
function BrandMark() {
  return (
    <span
      aria-hidden="true"
      className="grid size-6 shrink-0 place-items-center rounded-[6px] bg-[linear-gradient(135deg,var(--color-tag-0),var(--color-tag-4))] shadow-[inset_0_1px_0_rgb(255_255_255/0.25),0_1px_2px_rgb(0_0_0/0.15)]"
    >
      <svg viewBox="0 0 32 36" className="h-3 w-auto translate-y-px">
        <path d={fin} fill="white" />
      </svg>
    </span>
  );
}

function Wordmark() {
  return (
    <span className="flex items-center gap-2 leading-5 font-semibold tracking-[-0.01em] whitespace-nowrap">
      <BrandMark />
      Agent Hangar
    </span>
  );
}

/**
 * The sidebar. On a tall enough window the brand, views and footer stay put and only the machines
 * list scrolls; on a short one the whole column scrolls. In the phone menu, `action` is the close
 * button at the end of the brand row, and on a tablet the views are left to the bar above.
 */
function Sidebar({
  current,
  item,
  action,
  onHide,
}: {
  current: Tab;
  item: string | null;
  action?: ReactNode;
  onHide?: () => void;
}) {
  const { overview, now, machines } = useHangar();
  const machinesId = useId();
  const inMenu = action !== undefined;
  const waiting = overview.changes.filter((change) => !change.request).length;
  return (
    <div className={cx(
        "flex h-full flex-col overflow-y-auto overscroll-contain px-3 pb-2 [scrollbar-color:var(--color-line-strong)_transparent] [scrollbar-width:thin] tall:overflow-hidden",
        // In the drawer the brand row lines up with the bar it covers. The list's scroll cover
        // matches what it sits on.
        inMenu ? "pt-0 [--list-bg:var(--color-panel)]" : "pt-2 [--list-bg:var(--color-bg)]",
      )}>
      {/* As tall as the panel's header row, so the brand and the view's title share a centre line. */}
      {/* Top-aligned rather than centred, so the 40px link lands on a whole pixel. */}
      <div className="flex h-[57px] shrink-0 items-start gap-1 pt-2 lg:pt-3">
        {/* The tile sits on the icon column, so the name starts where the nav labels do. */}
        <a
          href={href("changes")}
          className={cx(
            "flex h-10 min-w-0 flex-1 items-center gap-2 rounded-md px-1.5 leading-5 font-semibold tracking-[-0.01em] -outline-offset-2 max-lg:hover:bg-hover lg:h-8",
            !inMenu && "lg:[view-transition-name:brand]",
          )}
        >
          <BrandMark />
          Agent Hangar
        </a>
        {onHide && (
          <IconButton
            icon={PanelLeftClose}
            label="Hide sidebar"
            keys={sidebarKey}
            aria-keyshortcuts={sidebarShortcut}
            data-sidebar-toggle
            className="-outline-offset-2 lg:[view-transition-name:toggle]"
            onClick={onHide}
          />
        )}
        {action}
      </div>

      <nav aria-label="Views" className={cx("mt-2 shrink-0", inMenu && "md:hidden")}>
        <ul className="space-y-0.5">
          {tabs.map((tab) => {
            const Icon = tabIcons[tab];
            return (
              <li key={tab}>
                <a
                  href={href(tab)}
                  aria-current={tab === current ? (item ? "true" : "page") : undefined}
                  className={cx(
                    "group flex h-8 items-center gap-2.5 rounded-md px-2 leading-5 text-muted -outline-offset-2 transition-colors duration-150 hover:bg-hover hover:text-fg focus-visible:text-fg aria-[current]:font-medium aria-[current]:text-fg max-lg:h-10",
                    // With a machine open, its own row below is the one filled in.
                    !(tab === "machines" && item && machines.has(item)) && "aria-[current]:bg-selected",
                  )}
                >
                  {/* As wide as a machine's avatar, so nav labels and machine names line up. */}
                  <span className="grid size-5 shrink-0 place-items-center">
                    <Icon aria-hidden="true" className="size-4" strokeWidth={2} />
                  </span>
                  {tabNames[tab]}
                  {tab === "changes" && <Count count={waiting} tone="warn" />}
                </a>
              </li>
            );
          })}
        </ul>
      </nav>

      <nav aria-labelledby={machinesId} className={cx("mt-6 flex flex-col tall:min-h-0 tall:flex-1", inMenu && "md:mt-2")}>
        <MachinesHeading id={machinesId} />
        {overview.machines.length === 0 ? (
          <p className="px-2 text-faint">No machine has reported yet.</p>
        ) : (
          <ul className="space-y-0.5 pb-3 tall:relative tall:-mx-3 tall:min-h-0 tall:[background:linear-gradient(var(--list-bg),var(--list-bg))_top/100%_2px_no-repeat_local,linear-gradient(var(--color-line),var(--color-line))_12px_0/calc(100%-24px)_1px_no-repeat_scroll] tall:overflow-y-auto tall:overscroll-contain tall:px-3 tall:[scrollbar-color:var(--color-line-strong)_transparent] tall:[scrollbar-width:thin]">
            {overview.machines.map((machine) => (
              <MachineLink
                key={machine.id}
                machine={machine}
                open={current === "machines" && item === machine.id}
                state={machineState(machine, overview.changes, now, overview.checkedAt)}
              />
            ))}
          </ul>
        )}
      </nav>

      {/* As tall as the open change's action bar, so the two top rules form one line. A phone
          can't hover for the tip, so the drawer says what the mode does under the switch. */}
      <div className="mt-auto shrink-0 border-t border-line pt-3.5 max-lg:py-2 lg:h-[62px]">
        <ModeControl />
        <p className="mt-1.5 px-1 text-sm text-muted lg:hidden">{modeSentences[overview.mode]}</p>
      </div>
    </div>
  );
}

/** Amber on Changes for the whole queue, neutral on a machine for its own waiting changes. */
function Count({ count, tone }: { count: number; tone: "warn" | "neutral" }) {
  if (count === 0) return null;
  return (
    <span
      className={cx(
        "ml-auto inline-grid h-5 min-w-5 shrink-0 place-items-center rounded-full px-1.5 text-xs tabular-nums not-dark:group-aria-[current]:bg-raised",
        tone === "warn"
          ? "bg-warn-wash font-semibold text-warn"
          : "bg-hover font-medium text-muted",
      )}
    >
      <span className="sr-only">, </span>
      {count}
      <span className="sr-only"> waiting</span>
    </span>
  );
}

function MachineLink({
  machine,
  open,
  state,
}: {
  machine: Machine;
  open: boolean;
  state: ReturnType<typeof machineState>;
}) {
  const problem = machine.problems.join(" ");
  return (
    <li>
      {/* A machine with a problem gives the fix on hover and keyboard focus. */}
      <WithTip text={problem} beside>
        {(tip) => (
          <a
            {...(problem && tip)}
            href={href("machines", machine.id)}
            aria-current={open ? "page" : undefined}
            aria-description={problem || undefined}
            onClick={(event) => {
              // The address doesn't change, so take the owner back to the card by hand.
              if (!open || isNewTabClick(event)) return;
              event.preventDefault();
              event.currentTarget.closest<HTMLDialogElement>("dialog[data-drawer]")?.close();
              revisitMachine(machine.id);
            }}
            className="group flex items-start gap-2.5 rounded-md px-2 py-1.5 -outline-offset-2 transition-colors duration-150 hover:bg-hover aria-[current]:bg-selected max-lg:py-2.5"
          >
            <Tag machine={machine} size="sm" away={state.away} />
            <span className="min-w-0 flex-1">
              <span
                className="block leading-5 text-balance text-muted [overflow-wrap:anywhere] group-hover:text-fg group-focus-visible:text-fg group-aria-[current]:font-medium group-aria-[current]:text-fg"
              >
                {machine.name}
              </span>
              {state.phrases.length > 0 && (
                <span className="block text-xs/4 text-faint group-aria-[current]:text-muted">
                  <span className="sr-only">, </span>
                  {state.phrases.map((phrase, index) => (
                    <Fragment key={phrase.text}>
                      {index > 0 && ", "}
                      <span
                        className={cx("whitespace-nowrap", phrase.tone === "bad" && "font-medium text-bad")}
                      >
                        {phrase.tone === "bad" && (
                          <CircleAlert aria-hidden="true" className="mr-1 inline size-3 -translate-y-px" strokeWidth={2} />
                        )}
                        {phrase.text}
                      </span>
                    </Fragment>
                  ))}
                </span>
              )}
            </span>
            <Count count={state.waiting} tone="neutral" />
          </a>
        )}
      </WithTip>
    </li>
  );
}

/** Show the last check time once it is more than ten minutes old. */
const staleCheckMs = 10 * 60 * 1000;

/** One check, shared by the sidebar, the drawer and the bar, so it carries across a layout change. */
const CheckContext = createContext<ReturnType<typeof useCheckNow> | null>(null);

function CheckProvider({ children }: { children: ReactNode }) {
  return <CheckContext value={useCheckNow()}>{children}</CheckContext>;
}

function useCheck() {
  const check = useContext(CheckContext);
  if (!check) throw new Error("useCheck needs a CheckProvider above it");
  return check;
}

/** Reads the library now and says what came in. A check that found nothing is shown for 5 seconds. */
function useCheckNow() {
  const { overview, act, busy } = useHangar();
  const [syncing, setSyncing] = useState(false);
  // The check that found nothing, by when it ran, so a later check that finds something replaces it.
  const [emptyAt, setEmptyAt] = useState<string | null>(null);
  // Also true before the page has taken the check's overview, so the button doesn't blink back meanwhile.
  const nothingNew = emptyAt !== null && Date.parse(overview.checkedAt ?? "") <= Date.parse(emptyAt);
  useEffect(() => {
    if (!nothingNew) return;
    const timer = window.setTimeout(() => setEmptyAt(null), 5000);
    return () => window.clearTimeout(timer);
  }, [nothingNew]);
  // A revised edit keeps its id, so each waiting change is told apart by its content too.
  const waitingKeys = (from: Overview) =>
    from.changes.filter((change) => !change.request).map((change) => `${change.id}@${change.version}`);
  const check = () => {
    if (busy || syncing) return Promise.resolve();
    setSyncing(true);
    setEmptyAt(null);
    // Counted by key, so a change that arrives as another is decided still counts.
    const before = new Set(waitingKeys(overview));
    const beforeIds = new Set(overview.changes.map((change) => change.id));
    const listedBefore = overview.changes;
    const historyBefore = new Set(overview.history.map((entry) => entry.commit));
    const problemsBefore = new Map(overview.machines.map((machine) => [machine.id, machine.problems]));
    const awayBefore = new Set(overview.machines.filter((machine) => isAway(machine, Date.now(), overview.checkedAt)).map((machine) => machine.id));
    const behindBefore = new Set(overview.machines.filter((machine) => machine.behind).map((machine) => machine.id));
    // The spinner shows for at least 600ms, so a fast check doesn't flash through three labels. The
    // result waits for it too, so it goes where the owner is looking by then.
    return act(
      async (api) => (await Promise.all([api.sync(), new Promise((done) => setTimeout(done, 600))]))[0],
      (next) => {
        // Everything the check turned up, worst first: the owner may have checked to see whether a
        // fix worked, or whether a new machine has reported. Problems are compared one by one.
        const found: Finding[] = [];
        for (const machine of next.machines) {
          const was = problemsBefore.get(machine.id);
          const about = { name: machine.name, to: href("machines", machine.id), machine: machine.id };
          if (!was) {
            const troubled = machine.problems.length > 0;
            found.push({
              ...about,
              tone: troubled ? "bad" : "new",
              rest: troubled ? "reported for the first time, with a problem" : "reported for the first time",
            });
            continue;
          }
          const added = machine.problems.filter((problem) => !was.includes(problem)).length;
          const cleared = was.filter((problem) => !machine.problems.includes(problem)).length;
          if (added > 0) found.push({ ...about, tone: "bad", rest: added === 1 ? "has a new problem" : `has ${added} new problems` });
          // A machine's good news is one row: it was back, clear of problems, or in step with the library.
          const back = awayBefore.has(machine.id) && !isAway(machine, Date.now(), next.checkedAt);
          const good: string[] = [];
          if (back) good.push("reported again");
          if (cleared > 0) {
            const gone = machine.problems.length === 0;
            good.push(gone ? `cleared its ${cleared === 1 ? "problem" : `${cleared} problems`}` : `cleared ${cleared} of ${was.length} problems`);
          }
          // The sidebar doesn't call a machine with a problem catching up, so it isn't said to catch up.
          const clear = machine.problems.length === 0;
          if (behindBefore.has(machine.id) && !machine.behind && clear) good.push("caught up");
          else if (back && machine.behind && clear) good.push("is catching up");
          if (good.length > 0) found.push({ ...about, tone: "ok", rest: list(good) });
        }
        const changeLocation = (change: Change) => {
          const machine = next.machines.find((each) => each.id === change.machine)?.name ?? change.machine;
          return `${kindNames[change.kind].toLowerCase()} on ${machine}`;
        };
        // An edit still waiting that the library moved past: accepting it now replaces the newer version.
        const staleBefore = new Set(listedBefore.filter((change) => change.stale).map((change) => change.id));
        for (const change of next.changes) {
          // One row for it, also when it arrives already behind the library.
          if (!change.request && change.stale && !staleBefore.has(change.id)) {
            const where = changeLocation(change);
            found.push({
              tone: "stale",
              name: change.name,
              to: href("changes", change.id),
              change: change.id,
              rest: beforeIds.has(change.id)
                ? `${where} has a newer version in the library`
                : `${where} waits for you, but the library has a newer version`,
              gone: `${where} is no longer waiting`,
            });
            continue;
          }
          // Decided on another device since: it no longer waits for the owner.
          const sentBefore = listedBefore.some((each) => each.id === change.id && each.request);
          if (change.request && beforeIds.has(change.id) && !sentBefore) {
            const sent = change.request === "discard" ? "discard sent" : "keep sent";
            found.push({ tone: "warn", name: change.name, rest: `${changeLocation(change)} stopped waiting: ${sent}` });
          }
          if (change.request || before.has(`${change.id}@${change.version}`)) continue;
          const where = changeLocation(change);
          found.push({
            tone: "warn",
            name: change.name,
            to: href("changes", change.id),
            change: change.id,
            rest: `${where} ${beforeIds.has(change.id) ? "was updated" : "waits for you"}`,
            gone: `${where} is no longer waiting`,
          });
        }
        // A change can leave the list during a check: Auto mode accepted it, its machine carried out a
        // decision, or it was decided elsewhere. Which one isn't known here, so only that it left is said.
        const nextIds = new Set(next.changes.map((change) => change.id));
        for (const change of listedBefore) {
          if (nextIds.has(change.id)) continue;
          // Said as what happened, so it stays true if the same item comes back as a new edit.
          const left = `${changeLocation(change)} stopped waiting`;
          found.push({ tone: "warn", name: change.name, rest: left });
        }
        // The library can move on without any edit here changing: an import or a decision elsewhere.
        const recorded = next.history.filter((entry) => !historyBefore.has(entry.commit));
        const [newest] = recorded;
        if (newest) {
          found.push({ tone: "library", name: "The library", to: href("history", newest.commit), rest: `has ${plural(recorded.length, "new entry", "new entries")} in History` });
        }
        if (found.length === 0) {
          setEmptyAt(next.checkedAt);
          return { quiet: "No new changes." };
        }
        found.sort((a, b) => findingOrder.indexOf(a.tone) - findingOrder.indexOf(b.tone));
        return {
          findings: <Findings found={found} />,
          // A long list is read from the list itself, not all at once.
          spoken:
            found.length > 3
              ? `Check now found ${found.length} results, listed under Check results.`
              : found.map((finding) => `${finding.name} ${finding.rest}.`).join(" "),
        };
      },
      // A check mostly changes nothing on the page, and the owner's next click comes right after it.
      { still: true },
    ).finally(() => setSyncing(false));
  };
  return { syncing, nothingNew, check };
}

/** One thing a check turned up, about a machine or an edit, with a link to it. */
interface Finding {
  tone: "bad" | "stale" | "warn" | "ok" | "new" | "library";
  name: string;
  rest: string;
  /** Where the row's link goes. A change that left the list during the check has no link. */
  to?: string;
  /** The machine a finding is about, which its link brings back into view if it is already open. */
  machine?: string;
  /** The change a finding is about, and what the row says once it no longer waits. */
  change?: string;
  gone?: string;
}

const findingOrder: Finding["tone"][] = ["bad", "stale", "warn", "ok", "new", "library"];

const findingIcons = {
  bad: [CircleAlert, "text-bad"],
  // The queue's mark for an edit the library moved past.
  stale: [Clock, "text-warn"],
  warn: [Inbox, "text-warn"],
  ok: [CircleCheck, "text-ok"],
  new: [Monitor, "text-muted"],
  library: [LibraryIcon, "text-muted"],
} as const;

/**
 * A check's findings, one row each, marked by what they mean for the owner and linking what they
 * name. A change decided since, here or elsewhere, is no longer linked. A long list scrolls.
 */
function Findings({ found }: { found: Finding[] }) {
  const { overview } = useHangar();
  const waiting = new Set(overview.changes.filter((change) => !change.request).map((change) => change.id));
  return (
    <ul aria-label="Check results" className="-my-0.5 -ml-1.5 flex max-h-[40dvh] flex-col gap-1.5 overflow-y-auto overscroll-contain max-lg:gap-0 max-lg:pr-8">
      {found.map((finding) => {
        const [Icon, tone] = findingIcons[finding.tone];
        const key = `${finding.tone} ${finding.name} ${finding.rest}`;
        if (!finding.to || (finding.change && !waiting.has(finding.change))) {
          return (
            <li key={key} className="flex gap-3 px-1.5 py-0.5 leading-5 text-muted first:pr-8 max-lg:py-2.5">
              <Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" strokeWidth={2} />
              <span className="min-w-0 text-pretty [overflow-wrap:anywhere]">
                <span className="font-medium text-fg">{finding.name}</span> {finding.to ? finding.gone : finding.rest}
              </span>
            </li>
          );
        }
        return (
          <li key={key} className="first:pr-8">
            <a
              href={finding.to}
              onClick={(event) => {
                if (isNewTabClick(event)) return;
                const here = location.hash === finding.to;
                if (finding.change) {
                  // The change's heading takes focus as it opens, or now if it is already open.
                  if (here) document.querySelector<HTMLElement>("main article h2[tabindex]")?.focus({ preventScroll: true });
                  else noteFollow();
                } else if (finding.machine && here) {
                  // The address doesn't change, so take the owner back to the card by hand.
                  event.preventDefault();
                  revisitMachine(finding.machine);
                }
              }}
              className="group/f flex gap-3 rounded-md px-1.5 py-0.5 leading-5 -outline-offset-2 hover:bg-hover max-lg:py-2.5"
            >
              <Icon aria-hidden="true" className={cx("mt-0.5 size-4 shrink-0", tone)} strokeWidth={2} />
              <span className="min-w-0 text-pretty text-muted [overflow-wrap:anywhere]">
                <span className="font-medium text-fg underline decoration-faint underline-offset-[3px] group-hover/f:decoration-current">
                  {finding.name}
                </span>{" "}
                {finding.rest}
              </span>
            </a>
          </li>
        );
      })}
    </ul>
  );
}

/**
 * The machines list's heading, with a button to check for new reports now. The last check time is
 * shown only once it is old enough to mean something is wrong. A check that finds nothing says so on
 * the button for a few seconds; new changes get a notice on the page.
 */
function MachinesHeading({ id }: { id: string }) {
  const { overview, busy, now } = useHangar();
  const timeId = useId();
  const { syncing, nothingNew, check } = useCheck();
  const checkedAt = overview.checkedAt;
  const stale = !checkedAt || now - Date.parse(checkedAt) > staleCheckMs;
  const tip = useTip(checkedAt ? `Last checked at ${checkedTime(checkedAt)}` : "Not checked yet");
  const ResultIcon = nothingNew && !syncing ? Check : RefreshCw;
  return (
    <div className="mb-1 shrink-0 px-2">
      <div className="flex h-8 items-center justify-between gap-2 max-lg:h-10">
        <p id={id} className="text-xs/4 font-medium text-muted">
          Machines
        </p>
        <button
          type="button"
          data-focus-key="check-now"
          aria-describedby={timeId}
          aria-disabled={busy || syncing || undefined}
          aria-busy={syncing || undefined}
          {...tip.on}
          onClick={() => void check()}
          className={cx(
            "-mr-2 flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-xs font-medium whitespace-nowrap -outline-offset-2 transition-colors duration-150 max-lg:h-10",
            // A stale check is the one time this matters, so the fix then stands out beside the warning.
            stale && (!busy || syncing) ? "bg-hover text-fg" : "text-faint",
            busy || syncing
              ? syncing
                ? "cursor-progress"
                : "cursor-not-allowed dim-late"
              : cx("hover:text-fg focus-visible:text-fg", stale ? "hover:bg-selected" : "hover:bg-hover"),
          )}
        >
          <ResultIcon
            aria-hidden="true"
            className={cx("size-3.5", syncing && "spin", nothingNew && !syncing && "text-ok")}
            strokeWidth={2}
          />
          {syncing ? "Checking…" : nothingNew ? "No new changes" : "Check now"}
        </button>
        {tip.shown}
      </div>
      {/* Hidden while fresh, and still read as the button's description. */}
      <p id={timeId} hidden={!stale} className="-mt-0.5 mb-1 text-xs/4 text-warn max-lg:mt-0">
        {checkedAt ? (
          <span>
            Last checked <Ago at={checkedAt} plain />
            <span className="sr-only">, at {checkedTime(checkedAt)}</span>
          </span>
        ) : (
          "Not checked yet"
        )}
      </p>
      <span role="status" className="sr-only">
        {nothingNew && !syncing && "No new changes."}
      </span>
    </div>
  );
}

/**
 * Check now for the bar that stands in for a hidden sidebar: a quiet button while the last check is
 * recent, and the stale-check warning with its fix in one once it is old.
 */
function BarCheck({ syncing, nothingNew, check, stale }: ReturnType<typeof useCheckNow> & { stale: boolean }) {
  const { overview, busy } = useHangar();
  const checkedAt = overview.checkedAt;
  const when = checkedAt ? `Last checked at ${checkedTime(checkedAt)}` : "Not checked yet";
  const tip = useTip(stale ? `Check now. ${when}` : when);
  const done = nothingNew && !syncing;
  const timeId = useId();
  return (
    <>
      <button
        type="button"
        data-focus-key="check-now"
        aria-describedby={stale ? undefined : timeId}
        aria-disabled={busy || syncing || undefined}
        aria-busy={syncing || undefined}
        {...tip.on}
        onClick={() => void check()}
        className={cx(
          "ml-auto inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full px-3 text-xs whitespace-nowrap -outline-offset-2 transition-colors duration-150 max-lg:hidden",
          // Quiet like the sidebar's Check now, except as the stale warning.
          stale && !done ? "bg-warn-wash font-semibold text-warn" : "font-medium text-faint",
          busy && !syncing
            ? "cursor-not-allowed dim-late"
            : syncing
              ? "cursor-progress"
              : stale && !done
                ? "hover:bg-warn-wash-strong"
                : "hover:bg-hover hover:text-fg focus-visible:text-fg",
        )}
      >
        {done ? (
          <Check aria-hidden="true" className="size-3.5 text-ok" strokeWidth={2} />
        ) : (
          <RefreshCw aria-hidden="true" className={cx("size-3.5", syncing && "spin")} strokeWidth={2} />
        )}
        {syncing ? (
          "Checking…"
        ) : done ? (
          "No new changes"
        ) : !stale ? (
          "Check now"
        ) : checkedAt ? (
          <span>
            Last checked <span aria-hidden="true"><Ago at={checkedAt} short plain /></span>
            <span className="sr-only">
              <Ago at={checkedAt} plain />, at {checkedTime(checkedAt)}. Check now
            </span>
          </span>
        ) : (
          <span>
            Not checked yet<span className="sr-only">. Check now</span>
          </span>
        )}
      </button>
      {checkedAt && (
        <span id={timeId} hidden>
          Last checked <Ago at={checkedAt} plain />, at {checkedTime(checkedAt)}
        </span>
      )}
      {tip.shown}
    </>
  );
}

/** When the last check ran, to the minute, with the day when it wasn't today: "12:40 PM". */
function checkedTime(checkedAt: string) {
  const at = new Date(checkedAt);
  return at.toDateString() === new Date().toDateString()
    ? at.toLocaleTimeString(undefined, { timeStyle: "short" })
    : at.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

const modeOn: Record<Mode, string> = {
  review: "Review mode is on.",
  auto: "Auto mode is on.",
};

const modeSentences: Record<Mode, string> = {
  review: "Every change waits for you.",
  auto: "Edits that pass every check are accepted once they sit unchanged for 30 seconds.",
};

const modes: { mode: Mode; name: string; icon: LucideIcon }[] = [
  { mode: "review", name: "Review", icon: Eye },
  { mode: "auto", name: "Auto", icon: Zap },
];

function ModeControl() {
  const { overview, act, busy, machines } = useHangar();
  const [confirming, setConfirming] = useState(false);
  const [switching, setSwitching] = useState(false);
  // Announced here, since a page notice would sit behind the open menu and repeat what the switch shows.
  const [said, setSaid] = useState("");
  const describedBy = useId();
  const named = (change: Change) => (
    <>
      the <strong className="font-semibold text-fg [overflow-wrap:anywhere]">{change.name}</strong>{" "}
      {kindNames[change.kind].toLowerCase()} on{" "}
      <span className="[overflow-wrap:anywhere]">{machines.get(change.machine)?.name ?? change.machine}</span>
    </>
  );
  // The server's rule: an edit that passes every check, isn't stale and has no discard or keep
  // already sent. Files found on a machine always wait for a person.
  const ready = overview.changes.filter(
    (change) =>
      change.origin === "edit" &&
      !change.request &&
      !change.held &&
      !change.stale &&
      change.kind !== "manifest" &&
      change.checks.every((check) => check.ok),
  );
  const left = overview.changes.filter((change) => !change.request).length - ready.length;
  const stillWait =
    left === 0
      ? null
      : ready.length === 0
        ? left === 1
          ? "Auto mode wouldn't accept the waiting change."
          : `Auto mode wouldn't accept any of the ${left} waiting changes.`
        : left === 1
          ? "The other change needs your review."
          : `The other ${left} changes need your review.`;
  const setMode = (mode: Mode) => {
    setSaid("");
    return act(
      (api) => api.setMode(mode),
      () => {
        setSaid(modeOn[mode]);
        return { quiet: modeOn[mode] };
      },
    );
  };
  const confirm = confirming && (
    <Confirm
      title="Switch to auto mode?"
      action="Switch to auto"
      onCancel={() => setConfirming(false)}
      onConfirm={() => void setMode("auto").then(() => setConfirming(false))}
    >
      {ready.length > 0 && ready.length <= 3 && (
        <p>
          Auto mode can accept{" "}
          {ready.map((change, index) => (
            <Fragment key={change.id}>
              {index > 0 && (index === ready.length - 1 ? " and " : ", ")}
              {named(change)}
            </Fragment>
          ))}
          .{stillWait && ` ${stillWait}`}
        </p>
      )}
      {/* A long list would bury the question, so it folds away behind its count. */}
      {ready.length > 3 && (
        <div>
          <p>
            Auto mode can accept {ready.length} waiting edits.{stillWait && ` ${stillWait}`}
          </p>
          <details className="group/list">
            <summary className="-ml-1 inline-flex min-h-10 items-center gap-1 rounded-md px-1 text-fg hover:bg-hover">
              <ChevronRight aria-hidden="true" className="size-4 text-faint transition-transform duration-200 group-open/list:rotate-90" />
              <span className="group-open/list:hidden">Show edits</span>
              <span className="hidden group-open/list:inline">Hide edits</span>
            </summary>
            <ul className="max-h-40 space-y-0.5 overflow-y-auto pl-6">
              {ready.map((change) => (
                <li key={change.id}>{named(change)}</li>
              ))}
            </ul>
          </details>
        </div>
      )}
      {ready.length === 0 && stillWait && <p>{stillWait}</p>}
      <p>
        Each machine accepts its own edits once they pass every check and sit unchanged for 30 seconds. These
        always wait for you: files found on a machine, skills imported from a link, shared settings, library setup,
        and edits made to an older version. You can roll back any accepted edit in History.
      </p>
    </Confirm>
  );
  return (
    <>
      <div role="group" aria-label="Mode" className="grid grid-cols-2 gap-0.5 rounded-lg bg-hover p-0.5">
        {modes.map(({ mode, name, icon: Icon }) => (
          <WithTip key={mode} text={modeSentences[mode]}>
            {(tip) => (
              <button
                {...tip}
                type="button"
                aria-pressed={overview.mode === mode}
                aria-describedby={`${describedBy}-${mode}`}
                aria-haspopup={mode === "auto" && overview.mode !== "auto" ? "dialog" : undefined}
                aria-disabled={busy || undefined}
                aria-busy={(switching && mode === "review") || undefined}
                onClick={(event) => {
                  // Safari doesn't focus a clicked button, and the dialog gives focus back to what had it.
                  event.currentTarget.focus();
                  if (busy || overview.mode === mode) return;
                  if (mode === "auto") setConfirming(true);
                  else {
                    setSwitching(true);
                    void setMode(mode).finally(() => setSwitching(false));
                  }
                }}
                className={cx(
                  "flex h-7 items-center justify-center gap-1.5 rounded-[0.625rem] leading-5 text-muted transition-[background-color,color,box-shadow] duration-200 -outline-offset-2 not-aria-disabled:hover:text-fg focus-visible:text-fg not-aria-disabled:not-aria-pressed:hover:bg-hover aria-disabled:cursor-not-allowed aria-disabled:not-aria-busy:not-aria-pressed:dim-late aria-pressed:font-medium aria-pressed:text-fg max-lg:h-10",
                  // Auto is the riskier mode, so when it is on it reads as on from across the room.
                  mode === "auto"
                    ? "aria-pressed:bg-[color-mix(in_oklab,var(--color-accent)_14%,var(--color-segment))] aria-pressed:shadow-[0_1px_2px_rgb(0_0_0/0.08),0_0_0_1px_color-mix(in_oklab,var(--color-accent)_35%,transparent)]"
                    : "aria-pressed:bg-segment aria-pressed:shadow-[0_1px_2px_rgb(0_0_0/0.08),0_0_0_1px_var(--color-segment-ring)]",
                )}
              >
                {switching && mode === "review" ? (
                  <LoaderCircle aria-hidden="true" className="spin size-3.5" strokeWidth={2} />
                ) : (
                  <Icon
                    aria-hidden="true"
                    className={cx("size-3.5", mode === "auto" && overview.mode === "auto" && "fill-current text-accent")}
                    strokeWidth={2}
                  />
                )}
                {name}
                <span className="sr-only"> mode</span>
                <span id={`${describedBy}-${mode}`} hidden>
                  {modeSentences[mode]}
                </span>
              </button>
            )}
          </WithTip>
        ))}
      </div>
      {/* If the mode changed elsewhere since, such as by the phone badge, the old news would be wrong. */}
      <span role="status" className="sr-only">
        {said === modeOn[overview.mode] ? said : ""}
      </span>
      {confirm}
    </>
  );
}

/**
 * Below lg: a bar with the menu and the brand, and on a tablet the views too. The menu opens the
 * sidebar as a drawer.
 */
function MobileBar({
  current,
  item,
  sidebarHidden,
  onShowSidebar,
}: {
  current: Tab;
  item: string | null;
  sidebarHidden: boolean;
  onShowSidebar: () => void;
}) {
  const { overview, act, now } = useHangar();
  const drawer = useRef<HTMLDialogElement>(null);
  const checkNow = useCheck();
  const [leavingAuto, setLeavingAuto] = useState(false);
  const [said, setSaid] = useState("");
  // Read by the resize handler, which is set up once.
  const barStays = useRef(sidebarHidden);
  barStays.current = sidebarHidden;
  // Set when the chip switched to review, so focus can move off the chip once it has gone.
  const leftAuto = useRef(false);
  useLayoutEffect(() => {
    if (!leftAuto.current || overview.mode !== "review" || leavingAuto) return;
    leftAuto.current = false;
    // Show sidebar when the bar stands in for it on a desktop, the menu button otherwise.
    const targets = document.querySelectorAll<HTMLElement>("header [data-sidebar-toggle], [data-menu-button]");
    [...targets].find((target) => target.checkVisibility())?.focus({ preventScroll: true });
  }, [overview.mode, leavingAuto]);
  // What the drawer hides that the owner should know about, shown as a dot on the menu button.
  const troubledMachines = overview.machines.filter((machine) => machine.problems.length > 0);
  const troubled = troubledMachines.length;
  const [firstTroubled] = troubledMachines;
  const tabsShown = useMedia("(width >= 48rem)");
  const stale = !overview.checkedAt || now - Date.parse(overview.checkedAt) > staleCheckMs;
  // Auto is the riskier mode, so on a small screen it stays in sight, one tap from switching back.
  // It sits by the brand below lg and after the views from lg up, each copy in its own reading order.
  const autoChip = (className: string) =>
    overview.mode === "auto" && (
      <button
        type="button"
        aria-haspopup="dialog"
        aria-label="Auto mode is on. Switch to review"
        data-focus-key="auto-chip"
        onClick={(event) => {
          event.currentTarget.focus();
          setLeavingAuto(true);
        }}
        className={cx("inline-flex h-10 shrink-0 items-center rounded-full -outline-offset-2 lg:h-8", className)}
      >
        <span className="inline-flex h-8 items-center gap-1.5 rounded-full bg-[color-mix(in_oklab,var(--color-accent)_14%,var(--color-segment))] px-2.5 text-xs font-semibold text-fg shadow-[0_0_0_1px_color-mix(in_oklab,var(--color-accent)_35%,transparent)]">
          <Zap aria-hidden="true" className="size-3.5 fill-current text-accent" strokeWidth={2} />
          Auto
        </span>
      </button>
    );
  // The bar's Machines tab shows a problem from md up, so there the dot is left to a stale check.
  const dot = (troubled > 0 || stale) && (
    <span
      aria-hidden="true"
      className={cx(
        "pointer-events-none absolute top-2.5 right-[5px] size-2 rounded-full ring-2 ring-bg",
        troubled > 0 ? cx("bg-bad", stale ? "md:bg-warn" : "md:hidden") : "bg-warn",
      )}
    />
  );
  // Says what the dot shows: from md up the Machines tab carries problems, so the dot is only a stale check.
  const problemCount = troubled > 0 && !tabsShown && plural(troubled, "machine has a problem", "machines have problems");
  const notice = [
    problemCount,
    stale && "the last check is old",
  ]
    .filter((part) => part !== false)
    .map((part) => `, ${part}`)
    .join("");
  // The same news for a pointer, worded as it reads in the drawer.
  const menuNews = [
    problemCount,
    stale && (overview.checkedAt ? `Last checked ${ago(overview.checkedAt, now)}` : "Not checked yet"),
  ].filter((part) => part !== false);
  const waiting = overview.changes.filter((change) => !change.request).length;
  const openMenu = (event: MouseEvent<HTMLButtonElement>) => {
    // Safari doesn't focus a tapped button, and closing the menu gives focus back to it.
    event.currentTarget.focus();
    drawer.current?.showModal();
    // Start on Close, not on the brand link, where Enter would leave the view.
    drawer.current?.querySelector<HTMLElement>("[data-close-menu]")?.focus();
  };
  // Following a link in the drawer closes it.
  useEffect(() => {
    drawer.current?.close();
  }, [current, item]);
  // Widening the window to the desktop layout hides this bar, so an open menu would trap the page.
  useEffect(() => {
    const wide = window.matchMedia("(width >= 64rem)");
    // A dialog left open in the layout that just hid stays modal and blocks the other one.
    const onChange = () => {
      // With the sidebar hidden the bar stays on a desktop, and only the drawer goes.
      const hidden = wide.matches ? (barStays.current ? drawer.current : drawer.current?.closest("header")) : document.querySelector("aside");
      // Innermost first, so each close hands focus to a dialog that is still open.
      const open = [...(hidden?.querySelectorAll<HTMLDialogElement>("dialog[open]") ?? [])].reverse();
      if (hidden instanceof HTMLDialogElement && hidden.open) open.push(hidden);
      for (const dialog of open) dialog.close();
      // Checked a frame later, once the layout that just hid has stopped drawing. The browser may
      // already have dropped focus from it, so the last element focused is the one carried.
      requestAnimationFrame(() =>
        carryFocus(wide.matches ? "aside [aria-current], [data-sidebar-toggle]" : "[data-menu-button]", lastFocused),
      );
    };
    // At md the bar's views appear and the drawer's go, or the other way round.
    const tablet = window.matchMedia("(width >= 48rem)");
    const onTablet = () =>
      requestAnimationFrame(() => {
        const was = lastFocused;
        // A view link that went from the open drawer has its twin in the bar, behind the drawer.
        if (was instanceof HTMLElement && !was.checkVisibility() && drawer.current?.contains(was)) {
          drawer.current.close();
          // Closing hands focus back to the menu button; the twin link is the better place.
          if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
        }
        carryFocus("[data-menu-button]", was);
      });
    let lastFocused = document.activeElement;
    const onFocus = (event: FocusEvent) => {
      if (event.target instanceof Element) lastFocused = event.target;
    };
    document.addEventListener("focusin", onFocus);
    wide.addEventListener("change", onChange);
    tablet.addEventListener("change", onTablet);
    return () => {
      document.removeEventListener("focusin", onFocus);
      wide.removeEventListener("change", onChange);
      tablet.removeEventListener("change", onTablet);
    };
  }, []);
  return (
    // 57px with its rule, so the 40px controls sit on whole pixels. From lg up the panel's own border
    // is the edge, so the rule goes.
    <header
      data-bar
      className={cx(
        "sticky top-0 z-20 flex h-[57px] items-center gap-2 border-b border-line bg-bg/85 pr-4 pl-1 backdrop-blur-md lg:h-16 lg:items-start lg:border-b-0 lg:pt-5 lg:pr-2 lg:pl-0",
        !sidebarHidden && "lg:hidden",
      )}
    >
      <span className="relative shrink-0 lg:hidden">
        <IconButton
          icon={Menu}
          label={`Open menu${notice}`}
          tip={
            <span className="flex flex-col items-start">
              Menu
              {menuNews.map((news) => (
                <span key={news} className="font-normal text-bg/70">
                  {news}
                </span>
              ))}
            </span>
          }
          data-menu-button
          className="!text-fg -outline-offset-2"
          aria-haspopup="dialog"
          onClick={openMenu}
        />
        {dot}
      </span>
      {/* From lg up this matches the sidebar's brand row, so Show sidebar sits where Hide sidebar was. */}
      <div className="flex items-center gap-1 lg:w-[14rem] lg:shrink-0 lg:px-3 xl:w-[15.5rem]">
        <span className="lg:flex-1 lg:pl-1.5 lg:[view-transition-name:brand]">
          <Wordmark />
        </span>
        {sidebarHidden && (
          <span className="relative shrink-0 [view-transition-name:toggle] max-lg:hidden">
            <IconButton
              icon={PanelLeftOpen}
              label="Show sidebar"
              keys={sidebarKey}
              aria-keyshortcuts={sidebarShortcut}
              data-sidebar-toggle
              className="-outline-offset-2"
              onClick={onShowSidebar}
            />
          </span>
        )}
      </div>
      {autoChip("ml-1 md:hidden")}
      {/* A tablet has room for the views themselves, after the brand as on a wide screen; a phone gets
          a shortcut to what waits. */}
      <nav aria-label="Views" className="hidden items-center gap-0.5 md:ml-4 md:flex lg:ml-0">
        {tabs.map((tab) => {
          const Icon = tabIcons[tab];
          // With its problem link beside it, the Machines tab gives up its end padding to keep the
          // count as close as the Changes count is to its label.
          const paired = tab === "machines" && firstTroubled !== undefined;
          const problemOpen = paired && current === "machines" && item === firstTroubled.id;
          const link = (
            <a
              key={tab}
              href={href(tab)}
              // While its problem link's machine is open, that link alone is the current one.
              aria-current={tab === current && !problemOpen ? (item ? "true" : "page") : undefined}
              className={cx(
                "group relative flex h-8 items-center gap-2 rounded-md text-base/5 -outline-offset-2 transition-colors duration-150 before:absolute before:inset-x-0 before:-inset-y-1 hover:text-fg focus-visible:text-fg aria-[current]:font-medium aria-[current]:text-fg lg:gap-2.5 lg:before:hidden",
                // Paired, the hover and selected fills go on the pair, so they take in the count.
                paired ? "pr-0 pl-3 lg:pl-2.5" : "px-3 hover:bg-hover aria-[current]:bg-selected lg:px-2.5",
                problemOpen ? "font-medium text-fg" : "text-muted",
              )}
            >
              <Icon aria-hidden="true" className="size-4" strokeWidth={2} />
              {tabNames[tab]}
              {tab === "changes" && <Count count={waiting} tone="warn" />}
            </a>
          );
          if (!paired) return link;
          // The count goes straight to the machine that needs the owner, the first one if several do.
          const label =
            troubled === 1
              ? `Open ${firstTroubled.name}, which has a problem`
              : `Open ${firstTroubled.name}, the first of ${troubled} machines with problems`;
          // Where it goes, then the fix: the pill already says there is a problem.
          const problemTip = (
            <span className="flex flex-col items-start gap-0.5">
              <span className="font-semibold">Open {firstTroubled.name}</span>
              <span className="font-normal text-bg/70">
                {troubled === 1
                  ? firstTroubled.problems.join(" ")
                  : `${troubled} machines have problems: ${list(troubledMachines.map((machine) => machine.name))}.`}
              </span>
            </span>
          );
          return (
            <span
              key={tab}
              className="group/pair flex items-center rounded-md transition-colors duration-150 hover:bg-hover has-[[aria-current]]:bg-selected"
            >
              {link}
              <WithTip text={problemTip}>
                {(tip) => (
                  <a
                    {...tip}
                    href={href("machines", firstTroubled.id)}
                    aria-label={label}
                    aria-description={troubled === 1 ? firstTroubled.problems.join(" ") : undefined}
                    aria-current={problemOpen ? "page" : undefined}
                    onClick={(event) => {
                      // The address doesn't change, so take the owner back to the card by hand.
                      if (!problemOpen || isNewTabClick(event)) return;
                      event.preventDefault();
                      revisitMachine(firstTroubled.id);
                    }}
                    className="group/count relative grid h-8 items-center rounded-md pr-3 pl-2 -outline-offset-2 transition-colors duration-150 before:absolute before:inset-x-0 before:-inset-y-1 lg:pr-2.5 lg:before:hidden"
                  >
                    {/* The alert marks it as a way to the problem, not a count like the one on Changes. */}
                    <span
                      aria-hidden="true"
                      className="inline-flex h-5 items-center gap-1 rounded-full bg-bad-wash px-1.5 text-xs font-semibold tabular-nums text-bad ring-bad/35 ring-inset group-hover/count:ring-1 not-dark:group-has-[[aria-current]]/pair:bg-raised group-has-[[aria-current]]/pair:ring-1 group-has-[[aria-current]]/pair:ring-bad/30"
                    >
                      <CircleAlert className="size-3" strokeWidth={2} />
                      {troubled}
                    </span>
                  </a>
                )}
              </WithTip>
            </span>
          );
        })}
      </nav>
      {sidebarHidden && <BarCheck {...checkNow} stale={stale} />}
      <span role="status" className="sr-only max-lg:hidden">
        {sidebarHidden && checkNow.nothingNew && !checkNow.syncing && "No new changes."}
      </span>
      {autoChip("max-md:hidden md:ml-auto lg:ml-2")}
      {current !== "changes" && waiting > 0 && (
        <a
          href={href("changes")}
          className="ml-auto inline-flex h-10 shrink-0 items-center rounded-full -outline-offset-2 md:hidden"
        >
          <span className="inline-flex h-8 items-center gap-1 rounded-full bg-warn-wash px-3 text-xs font-semibold whitespace-nowrap text-warn max-[22.5rem]:px-2">
            <Inbox aria-hidden="true" className="hidden size-3.5 max-[22.5rem]:block" strokeWidth={2} />
            {waiting}
            <span className="max-[22.5rem]:sr-only"> waiting</span>
            <span className="sr-only"> {waiting === 1 ? "change" : "changes"}</span>
          </span>
        </a>
      )}
      <span role="status" className="sr-only">
        {said === modeOn[overview.mode] ? said : ""}
      </span>
      {leavingAuto && (
        <Confirm
          title="Switch to review mode?"
          action="Switch to review"
          onCancel={() => setLeavingAuto(false)}
          onConfirm={() =>
            void act(
              (api) => api.setMode("review"),
              () => ({ quiet: modeOn.review }),
            ).then((switched) => {
              leftAuto.current = switched;
              setLeavingAuto(false);
              setSaid("");
              // Set once the dialog has gone, while the bar is no longer inert.
              requestAnimationFrame(() => switched && setSaid(modeOn.review));
            })
          }
        >
          <p>Every change will wait for you again. Edits already accepted stay accepted.</p>
        </Confirm>
      )}
      <dialog
        ref={drawer}
        data-drawer
        aria-label="Menu"
        onClick={(event) => {
          if (event.target === event.currentTarget || (event.target as Element).closest("a")) event.currentTarget.close();
        }}
        className="m-0 h-dvh max-h-dvh w-[17.5rem] overscroll-contain max-w-[85vw] -translate-x-full border-r border-line bg-panel p-0 text-fg shadow-(--shadow-pop) transition-[translate,display,overlay] transition-discrete duration-150 ease-in open:translate-x-0 open:duration-200 open:ease-out starting:open:-translate-x-full backdrop:opacity-0 backdrop:transition-[opacity,display,overlay] backdrop:transition-discrete backdrop:duration-200 open:backdrop:opacity-100 starting:open:backdrop:opacity-0"
      >
        <Sidebar
          current={current}
          item={item}
          action={<IconButton icon={X} label="Close menu" data-close-menu className="-outline-offset-2" onClick={() => drawer.current?.close()} />}
        />
      </dialog>
    </header>
  );
}

/** The page a device gets from a shared dashboard until the owner pairs it. */
function Pair({ api }: { api: Api }) {
  const [code, setCode] = useState("");
  const [sending, setSending] = useState(false);
  const [refusal, setRefusal] = useState("");
  return (
    <Direction level="h1" icon={KeyRound} title="Pair this device">
      <p>This dashboard is shared, and this device isn't paired with it yet. For a code, run this at a terminal on the machine that shares it:</p>
      <Command text="hangar pair" />
      <form
        className="mx-auto flex max-w-sm flex-col gap-3 pt-1"
        onSubmit={(event) => {
          event.preventDefault();
          setSending(true);
          setRefusal("");
          api.pair(code).then(
            // The server sends the paired page with its token.
            () => location.reload(),
            (cause: unknown) => {
              setSending(false);
              setRefusal(cause instanceof Error ? cause.message : "This device couldn't be paired.");
            },
          );
        }}
      >
        <label className="flex flex-col gap-1 text-left">
          <span className="font-medium text-fg">Code</span>
          <input
            required
            autoFocus
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            value={code}
            onChange={(event) => setCode(event.target.value)}
            placeholder="ABCD-EFGH"
            className={cx(fieldLook, "font-mono tracking-widest uppercase placeholder:tracking-widest")}
          />
        </label>
        <Button type="submit" look="primary" icon={KeyRound} disabled={sending || !code.trim()}>
          Pair this device
        </Button>
        <span role="alert" className="min-h-5 text-sm">
          {refusal}
        </span>
      </form>
    </Direction>
  );
}

/** The page when the program stops answering before the first report arrived. */
function Down({ retry }: { retry: () => Promise<void> }) {
  const [retrying, setRetrying] = useState(false);
  const [still, setStill] = useState("");
  return (
    <Direction level="h1" icon={Unplug} title={navigator.onLine ? `Can't reach Agent Hangar` : "You're offline"}>
      {/* A browser with no network needs a network, not a service restart on the host. */}
      {navigator.onLine ? (
        <div role="alert" className="space-y-3">
          <p>If it isn't running, start it on {host()} with:</p>
          <Command text="hangar service install" />
          <p>This page retries every 5&nbsp;seconds.</p>
        </div>
      ) : (
        <div role="alert" className="space-y-3">
          <p>Reconnect to load your machines' reports. This page retries every 5&nbsp;seconds.</p>
        </div>
      )}
      <div className="flex flex-col items-center gap-2 pt-1">
        <Button
          icon={RotateCw}
          disabled={retrying}
          onClick={() => {
            setRetrying(true);
            setStill("");
            // Long enough to see that it tried, even when the answer is instant. If this
            // page is still here afterwards, the program is still down.
            void Promise.all([retry(), new Promise((done) => setTimeout(done, 600))]).then(() => {
              setRetrying(false);
              setStill(navigator.onLine ? "Still can't reach Agent Hangar." : "Still offline.");
            });
          }}
        >
          Try again
        </Button>
        <span role="status" className="min-h-5 text-sm">
          {still}
        </span>
      </div>
    </Direction>
  );
}

/**
 * Copies a command, or selects it on the page where the browser won't let the page copy. A copy is
 * confirmed for a moment; a selection's next step shows until the selection goes.
 */
function useCopy(text: string) {
  const [done, setDone] = useState<"copied" | "selected" | null>(null);
  useEffect(() => {
    if (done === "copied") {
      const timer = window.setTimeout(() => setDone(null), 2000);
      return () => window.clearTimeout(timer);
    }
    if (done !== "selected") return;
    const onChange = () => {
      if (getSelection()?.isCollapsed ?? true) setDone(null);
    };
    document.addEventListener("selectionchange", onChange);
    return () => document.removeEventListener("selectionchange", onChange);
  }, [done]);
  const copy = (shown: Element | null) => {
    const copying = navigator.clipboard?.writeText(text) ?? Promise.reject(new Error("No clipboard"));
    copying.then(
      () => setDone("copied"),
      () => {
        if (shown) getSelection()?.selectAllChildren(shown);
        setDone("selected");
      },
    );
  };
  // A touch screen copies from the selection's own menu; a keyboard uses the copy keys.
  const keys = matchMedia("(pointer: coarse)").matches ? null : copyKey;
  const next = keys ? `Press ${keys} to copy it.` : "Touch and hold the command, then tap Copy.";
  // Outside the control, which may sit in the outage alert, so the result is announced once.
  const said = createPortal(
    <span role="status" className="sr-only">
      {done === "copied" ? "Command copied." : done === "selected" ? `Command selected. ${next}` : ""}
    </span>,
    document.body,
  );
  return { done, copy, said, keys, next };
}

/** A shell command on its own line, with a button that copies it. */
function Command({ text }: { text: string }) {
  const code = useRef<HTMLElement>(null);
  const { done, copy, said, keys, next } = useCopy(text);
  return (
    <div>
      <div className="mx-auto flex max-w-sm items-center gap-2 rounded-lg border border-line bg-panel py-1 pr-1 pl-3.5 text-left">
        <code className="flex-1 font-mono text-[0.8125rem] text-fg select-all">
          <span aria-hidden="true" className="text-faint select-none">$ </span>
          <span ref={code}>{text}</span>
        </code>
        {done === "selected" && keys && (
          <kbd aria-hidden="true" className="inline-flex h-5 items-center rounded px-1.5 font-sans text-xs font-medium bg-hover text-muted">
            {keys}
          </kbd>
        )}
        <IconButton
          icon={done === "copied" ? Check : Copy}
          label={done === "copied" ? "Copied" : done === "selected" ? `Selected. ${next}` : "Copy command"}
          onClick={() => copy(code.current)}
        />
        {said}
      </div>
      {done === "selected" && !keys && (
        <p aria-hidden="true" className="mt-2 text-sm/5 text-muted">
          {next}
        </p>
      )}
    </div>
  );
}

/** A command inside a line of text that copies itself when pressed. */
function CopyChip({ text, tabIndex }: { text: string; tabIndex?: number }) {
  const code = useRef<HTMLElement>(null);
  const { done, copy, said, keys, next } = useCopy(text);
  return (
    <>
      <button
        type="button"
        tabIndex={tabIndex}
        aria-label={`Copy ${text}`}
        onClick={() => copy(code.current)}
        className="relative inline-flex h-6 items-center gap-1.5 rounded-md bg-warn-wash-strong px-1.5 font-mono text-xs text-fg -outline-offset-2 ring-warn/40 ring-inset before:absolute before:inset-x-0 before:-inset-y-2 hover:ring-1"
      >
        <code ref={code}>{text}</code>
        {/* Selected, not copied, where the browser refused: the keys finish the job. */}
        {done === "selected" && keys ? (
          <kbd aria-hidden="true" className="inline-flex h-4 items-center rounded px-1 font-sans text-xs font-medium bg-warn-wash text-warn">
            {keys}
          </kbd>
        ) : done === "copied" ? (
          <Check aria-hidden="true" className="size-3 text-ok" strokeWidth={2} />
        ) : (
          <Copy aria-hidden="true" className="size-3 text-muted" strokeWidth={2} />
        )}
        {said}
      </button>
      {done === "selected" && !keys && (
        <span aria-hidden="true" className="basis-full text-xs text-muted">
          {next}
        </span>
      )}
    </>
  );
}

/**
 * The open change's or entry's action bar: its height, which can wrap to several rows, and from lg
 * up the distance from the window's right edge to its buttons, which a panel scrollbar moves.
 */
function useActionBar() {
  const [size, setSize] = useState({ height: 0, right: 0 });
  useLayoutEffect(() => {
    const bar = document.querySelector<HTMLElement>("[data-action-bar]");
    const panel = bar ?? document.querySelector<HTMLElement>("main");
    if (!panel) return;
    const measure = () => {
      const inner = panel.getBoundingClientRect().left + panel.clientLeft + panel.clientWidth;
      const right = Math.round(window.innerWidth - inner + 32);
      const height = bar?.offsetHeight ?? 0;
      setSize((was) => (was.height === height && was.right === right ? was : { height, right }));
    };
    const observer = new ResizeObserver(measure);
    observer.observe(panel);
    return () => observer.disconnect();
  });
  return size;
}

/**
 * A done or error message above the action bar. A check's findings and an error stay until
 * dismissed; a done message waits while pointed at or focused, and it closes on
 * Escape, gives focus back when closed, and leaves room for the page to scroll clear of it.
 */
function NoticeBar({ notice, onDismiss }: { notice: Notice; onDismiss: (id: number) => void }) {
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const held = hovered || focused;
  const opener = useRef<Element | null>(null);
  const card = useRef<HTMLDivElement>(null);
  const textId = useId();
  const { height: bar, right } = useActionBar();
  useEffect(() => {
    if (notice.tone === "error" || notice.findings || held) return;
    // A notice under an open dialog or menu can't be read yet, so it waits for it to close.
    let timer = 0;
    const wait = () => {
      timer = window.setTimeout(() => (document.querySelector("dialog[open]") ? wait() : leave()), 7000);
    };
    wait();
    return () => window.clearTimeout(timer);
  }, [notice, onDismiss, held]);
  // The notice sinks back the way it rose before it goes.
  const leave = () => {
    const done = () => onDismiss(notice.id);
    if (!card.current || matchMedia("(prefers-reduced-motion: reduce)").matches) return done();
    card.current
      .animate([{ opacity: 0, translate: "0 6px" }], { duration: 150, easing: "cubic-bezier(0.2, 0, 0, 1)", fill: "forwards" })
      .finished.then(done, done);
  };
  const close = () => {
    // Focus goes back only if it was on the notice, which is about to go.
    const had = card.current?.contains(document.activeElement);
    leave();
    const back = opener.current;
    if (had && back instanceof HTMLElement && back.isConnected) back.focus({ preventScroll: true });
  };
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !document.querySelector("dialog[open]")) close();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });
  useLayoutEffect(() => {
    const root = document.documentElement;
    const observer = new ResizeObserver(() => {
      const height = card.current?.offsetHeight ?? 0;
      const top = card.current?.offsetTop ?? window.innerHeight;
      const room = `${window.innerHeight - top + 8}px`;
      root.style.setProperty("--toast-room", room);
      // The sticky action bar keeps the page clear of itself, and the open item's end clear of the notice.
      root.style.setProperty("--toast-pad", bar ? "0px" : room);
      root.style.setProperty("--toast-over", bar ? `${height + 24}px` : "0px");
      // A focused control the notice covers is scrolled clear, with its whole form so a field's submit
      // button stays in view too. Only the page scrolls; the sidebar and the phone bar stay put.
      const active = document.activeElement?.closest("main") && document.activeElement;
      const target = active && (active.closest("form") ?? active);
      const over = card.current?.getBoundingClientRect();
      const at = target?.getBoundingClientRect();
      if (target && over && at && at.bottom > over.top && at.top < over.bottom && at.right > over.left && at.left < over.right) {
        target.scrollIntoView({ block: "nearest" });
      }
    });
    if (card.current) observer.observe(card.current);
    return () => {
      observer.disconnect();
      root.style.removeProperty("--toast-room");
      root.style.removeProperty("--toast-pad");
      root.style.removeProperty("--toast-over");
    };
  }, [bar]);
  const Icon = notice.tone === "error" ? CircleAlert : CircleCheck;
  return (
    <div
      ref={card}
      role="region"
      aria-label="Notifications"
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onFocus={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) opener.current = event.relatedTarget;
        setFocused(true);
      }}
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setFocused(false);
      }}
      style={{ "--bar": `${bar}px`, "--right": `${right}px`, "--gap": bar ? "1.3125rem" : "2.5rem" } as CSSProperties}
      className={cx(
        "rise fixed inset-x-4 [view-transition-name:toast] bottom-[calc(max(var(--bar),var(--selection-room,0px))+1rem)] z-30 lg:bottom-[calc(var(--bar)+var(--gap))] flex items-start gap-3 rounded-xl border bg-raised py-3 pr-3.5 pl-3.5 shadow-(--shadow-pop) sm:left-auto sm:right-4 sm:w-[24rem] lg:right-(--right)",
        notice.tone === "error" ? "border-bad/35" : "border-line",
        // A check's rows name a kind and a machine, which fit on one line from xl up.
        notice.findings && "xl:w-[27rem]",
      )}
    >
      {/* A done notice is announced by the status region, so it isn't read twice. A check's list is
          announced there too, and stays readable so the owner can go through its links. */}
      {notice.findings ? (
        <div className="min-w-0 flex-1">
          {notice.text}
        </div>
      ) : (
        <>
          <Icon
            aria-hidden="true"
            className={cx("mt-0.5 size-4 shrink-0", notice.tone === "error" ? "text-bad" : "text-ok")}
            strokeWidth={2}
          />
          <p
            id={textId}
            role={notice.tone === "error" ? "alert" : undefined}
            aria-hidden={notice.tone === "done" || undefined}
            className="min-w-0 flex-1 pt-px pr-8 [overflow-wrap:break-word]"
          >
            {notice.text}
          </p>
        </>
      )}
      <IconButton
        icon={X}
        label="Dismiss"
        onClick={close}
        aria-describedby={notice.findings ? undefined : textId}
        className={cx("absolute top-2 right-2 max-lg:right-1.5", notice.findings ? "max-lg:top-2.5" : "max-lg:top-1")}
      />
    </div>
  );
}
