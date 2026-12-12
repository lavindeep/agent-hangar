import {
  Check,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  Clock,
  Eye,
  History as HistoryIcon,
  Inbox,
  Library as LibraryIcon,
  Settings as SettingsIcon,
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
import { Command, CopyChip } from "./components/Command";
import { createContext, memo, type CSSProperties, type MouseEvent, type ReactNode, useCallback, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { type Api, unpaired, unreachable } from "./api/client";
import type { Change, Machine, Overview } from "./api/types";
import { isSidebarKey, sidebarKey, sidebarShortcut } from "./components/icons";
import { MachineSearch, MachineStatus } from "./components/MachineStatus";
import { Ago, Button, Direction, IconButton, WithTip, cx, fieldLook, useTip } from "./components/ui";
import {
  HangarContext,
  errorText,
  href,
  noteDecision,
  noteFollow,
  tabs,
  tookMoveOn,
  useHangar,
  useNow,
  useMedia,
  useOverview,
  useRoute,
  type Hangar,
  type Tab,
} from "./lib/hangar";
import { isAway, kindNames, list, filterReports, machineReports, type Report, plural, staleCheckMs, type TargetRef } from "./lib/words";
import { Changes } from "./views/Changes";
import { History } from "./views/History";
import { Library } from "./views/Library";
import { Machines } from "./views/Machines";
import { Settings } from "./views/Settings";

const tabNames: Record<Tab, string> = {
  changes: "Changes",
  machines: "Machines",
  library: "Library",
  history: "History",
  settings: "Settings",
};

const tabIcons: Record<Tab, LucideIcon> = {
  changes: Inbox,
  machines: Monitor,
  library: LibraryIcon,
  history: HistoryIcon,
  settings: SettingsIcon,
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
  const desktop = useMedia("(width >= 64rem)");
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

  // Returning to a list restores the scroll position and the link that opened the detail.
  const shownView = useRef<typeof route | null>(null);
  const listTop = useRef(0);
  const available = !!overview && error !== unpaired;
  useLayoutEffect(() => {
    if (!available) return;
    const before = shownView.current;
    shownView.current = route;
    const main = document.querySelector("main");
    const wide = matchMedia("(width >= 64rem)").matches;
    const same = before?.tab === route.tab && before.scope === route.scope;
    const back = same && !route.item && before?.item;
    const top = back ? listTop.current : 0;
    main?.scrollTo(0, wide ? top : 0);
    window.scrollTo(0, wide ? 0 : top);
    if (!same) {
      listTop.current = 0;
      if (!wide || !route.item) document.querySelector("[data-list]")?.scrollTo(0, 0);
    }
    if (back && (!wide || !document.querySelector("[data-list]"))) {
      const link = main?.querySelector<HTMLAnchorElement>(`a[href="${href(route.tab, back, route.scope)}"]`);
      link?.focus({ preventScroll: true });
    }
    if (route.item) return;
    const remember = () => { listTop.current = (main?.scrollTop ?? 0) + window.scrollY; };
    window.addEventListener("scroll", remember, true);
    return () => window.removeEventListener("scroll", remember, true);
  }, [route.tab, route.item, route.scope, available]);

  // Following a link to the page already shown changes nothing in the address, so it is taken as a
  // request for that page's top.
  useEffect(() => {
    const onClick = (event: globalThis.MouseEvent) => {
      const link = event.target instanceof Element ? event.target.closest("a[href^='#/']") : null;
      if (!link || event.defaultPrevented || isNewTabClick(event) || link.getAttribute("href") !== location.hash) return;
      document.querySelector("main")?.scrollTo({ top: 0 });
      if (!link.closest("[data-row]")) document.querySelector("[data-list]")?.scrollTo({ top: 0 });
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
    async (run, done) => {
      if (error || busy) return false;
      // Emptying the live region first lets a repeated message be announced again.
      setNotice(null);
      setSpoken("");
      noteDecision();
      setBusy(true);
      try {
        const next = await during(run(api));
        apply(next);
        const result = done(next);
        if (result !== null && typeof result === "object" && "quiet" in result) {
          setSpoken(result.quiet);
        } else if (result !== null && typeof result === "object" && "findings" in result) {
          setNotice({ tone: "done", text: result.findings, id: performance.now(), findings: true });
          setSpoken(result.spoken);
        } else {
          const text = result;
          setNotice({ tone: "done", text, id: performance.now() });
          setSpoken(text);
        }
        return true;
      } catch (cause) {
        const text = errorText(cause);
        setNotice({ tone: "error", text, id: performance.now(), unanswered: text === unreachable || undefined });
        return false;
      } finally {
        setBusy(false);
      }
    },
    [api, apply, during, busy, error],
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
    setSidebarHidden(hide);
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
    document.title = error === unpaired ? "Pair this browser · Agent Hangar" : down ? "Can't reach · Agent Hangar" : `${tabNames[route.tab]} · Agent Hangar`;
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

  const index = useMemo(() => overview && indexOf(overview), [overview]);
  const reports = useMemo(() => overview ? machineReports(overview, now) : [], [overview, now]);
  const hangar = useMemo(
    () => overview && index && { api, overview, now, busy, offline: !!error, reconnect: refresh, act, reports, ...index },
    [api, overview, now, busy, error, refresh, act, reports, index],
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
    changes: <Changes key={route.scope} selected={route.item} scope={route.scope} />,
    machines: <Machines focused={route.item} showCheckedAt={!desktop || sidebarHidden} />,
    library: <Library viewing={route.item} />,
    history: <History selected={route.item} />,
    settings: <Settings />,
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
              sidebarHidden ? "lg:grid-cols-[minmax(0,1fr)]" : "lg:grid-cols-[15.5rem_minmax(0,1fr)] xl:grid-cols-[17rem_minmax(0,1fr)]",
            )}
          >
            {desktop && !sidebarHidden && (
              <aside className="h-dvh bg-bg max-lg:hidden">
                <Sidebar current={route.tab} item={route.item} onHide={() => toggleSidebar(true)} />
              </aside>
            )}
            <div className="flex min-h-dvh min-w-0 flex-col pb-(--nav-room) lg:h-dvh lg:min-h-0">
              {(!desktop || sidebarHidden) && <MobileBar
                current={route.tab}
                item={route.item}
                sidebarHidden={sidebarHidden}
                onShowSidebar={() => toggleSidebar(false)}
              />}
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
                <div
                  role="alert"
                  data-offline
                  className={cx(
                    "flex items-start gap-2 bg-warn-wash px-4 py-2 text-sm leading-5 [overflow-wrap:anywhere] lg:mr-2 lg:mt-2 lg:rounded-lg",
                    sidebarHidden && "lg:ml-2",
                    bannerGone && "max-lg:pointer-events-none max-lg:opacity-0",
                  )}
                >
                  <Unplug aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warn" />
                  <div className="flex min-w-0 flex-1 flex-wrap gap-x-3">
                    <span ref={bannerText} className="min-w-0">
                      {navigator.onLine ? <>Can't reach {host(overview?.machines)}.</> : "You're offline."}{" "}
                      Read-only until you reconnect.
                    </span>
                    {navigator.onLine && (
                      <details className="group min-w-0 flex-1 basis-auto">
                        <summary tabIndex={bannerGone ? -1 : undefined} className="flex w-fit items-center gap-1 font-medium hover:underline">
                          <ChevronRight aria-hidden="true" className="size-4 group-open:rotate-90" />How to reconnect
                        </summary>
                        <p className="py-1.5">
                          Check that {host(overview?.machines)} is awake{location.hostname.endsWith(".ts.net") && " and both devices are on Tailscale"}.
                          {" "}If Agent Hangar stopped, run <CopyChip text="hangar serve" tabIndex={bannerGone ? -1 : undefined} /> on {host(overview?.machines)} and leave the terminal open.
                          {overview?.checkedAt && <> Last library check at {checkedTime(overview.checkedAt)}.</>}
                        </p>
                      </details>
                    )}
                  </div>
                </div>
              )}
              {/* Fixed above the page, but read before it, so its links come right after the bar's. */}
              {notice && <NoticeBar key={notice.id} notice={notice} onDismiss={dismiss} />}
              <main
                id="main"
                tabIndex={-1}
                className={cx(
                  "flex flex-1 flex-col bg-panel outline-none lg:relative lg:[container-type:size] lg:my-2 lg:mr-2 lg:min-h-0 lg:overflow-y-auto lg:rounded-xl lg:border lg:border-line lg:shadow-(--shadow-card) lg:[scrollbar-color:var(--color-line-strong)_transparent] lg:[scrollbar-width:thin]",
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
  document.querySelector("main")?.scrollTo(0, 0);
  window.scrollTo(0, 0);
  heading?.focus({ preventScroll: true });
}

/**
 * The machine serving this page: its name from the last report, which the owner knows it by even
 * when the page is open under another address, or else the address.
 */
const host = (machines: Machine[] = []) =>
  machines.find((machine) => machine.self)?.name ??
  (["localhost", "127.0.0.1", "[::1]"].includes(location.hostname) ? "this machine" : location.hostname);

function BrandMark() {
  return (
    <span aria-hidden="true" className="grid size-6 shrink-0 place-items-center rounded-md bg-fg text-panel">
      <svg viewBox="0 0 32 36" className="h-3 w-auto translate-y-px">
        <path d="M1.5 36H30.5V31L28.4 5.5Q28 2 24.6 2H17.8Q15 2 13.6 4.4L1.5 31Z" fill="currentColor" />
      </svg>
    </span>
  );
}

function Wordmark({ compact = false }: { compact?: boolean }) {
  return (
    <span className="flex items-center gap-2 leading-5 font-semibold tracking-[-0.01em] whitespace-nowrap">
      <BrandMark />
      <span>{compact ? <span className="max-[365px]:sr-only">Agent </span> : "Agent "}Hangar</span>
    </span>
  );
}

function Sidebar({ current, item, onHide }: {
  current: Tab;
  item: string | null;
  onHide: () => void;
}) {
  const { reports } = useHangar();
  const machinesId = useId();
  const [search, setSearch] = useState("");
  const overview = current === "machines" && !item && reports.length > 0;
  const matches = filterReports(reports, search);
  const selected = current === "machines" && matches.some(({ machine }) => machine.id === item);
  const list = useRef<HTMLUListElement>(null);
  useLayoutEffect(() => { setSearch(""); }, [current, item]);
  useLayoutEffect(() => {
    if (search) list.current?.scrollTo({ top: 0 });
    else if (selected) list.current?.querySelector("[aria-current]")?.scrollIntoView({ block: "nearest" });
  }, [item, selected, search]);
  return (
    <div className="flex h-full flex-col overflow-y-auto overscroll-contain px-3 py-2 [scrollbar-width:thin] tall:overflow-hidden">
      <div className="flex h-14 shrink-0 items-center justify-between gap-1 pl-1.5">
        <a href={href("changes")} className="flex min-h-10 items-center rounded-md">
          <Wordmark />
        </a>
        <IconButton
          icon={PanelLeftClose} label="Hide sidebar" keys={sidebarKey}
          aria-keyshortcuts={sidebarShortcut} data-sidebar-toggle onClick={onHide}
        />
      </div>
      <Navigation current={current} item={item} sidebar machineSelected={selected} />
      <div className="mt-4 flex flex-col border-t border-line pt-2 tall:min-h-0 tall:flex-1">
        <MachinesHeading id={machinesId} count={overview ? reports.length : undefined} />
        {!overview && (reports.length > 7 || search) && <MachineSearch value={search} onChange={setSearch} compact />}
        {!overview && (!matches.length ? (
          <p role="status" className="px-2 py-2 text-sm text-muted">{reports.length ? "No matching machines." : "No machines yet."}</p>
        ) : (
          <ul ref={list} aria-labelledby={machinesId} className="min-h-0 space-y-0.5 pb-3 [scrollbar-color:var(--color-line-strong)_transparent] [scrollbar-width:thin] tall:overflow-y-auto tall:overscroll-contain">
            {matches.map(({ machine, state }) => (
              <MachineLink key={machine.id} machine={machine} state={state}
                open={selected && item === machine.id} />
            ))}
          </ul>
        ))}
      </div>
      <div className="mt-auto shrink-0 border-t border-line bg-bg pt-2">
        <ModeLink />
      </div>
    </div>
  );
}

const MachineLink = memo(function MachineLink({ machine, open, state }: Report & { open: boolean }) {
  const problem = machine.problems.join(" ");
  return (
    <li>
      <WithTip text={problem} beside>
        {(tip) => (
          <a
            {...(problem && tip)}
            href={href("machines", machine.id)}
            aria-current={open ? "page" : undefined}
            aria-description={problem || undefined}
            onClick={(event) => {
              if (!open || isNewTabClick(event)) return;
              event.preventDefault();
              revisitMachine(machine.id);
            }}
            className="flex min-h-10 items-center gap-2.5 rounded-md px-2 py-1.5 hover:bg-hover aria-[current]:bg-selected">
            <Monitor aria-hidden="true" className={cx("size-4 shrink-0", state.away ? "text-faint" : "text-muted")} />
            <span className="min-w-0 flex-1">
              <span data-link-name className="line-clamp-2 font-medium [overflow-wrap:anywhere]" title={machine.name}>{machine.name}</span>
              {state.status !== "current" && state.status !== "review" && (
                <MachineStatus machine={machine} state={state} compact />
              )}
            </span>
            {state.status === "review" && (
              <span className="shrink-0 text-caption font-medium tabular-nums">{state.waiting} to review</span>
            )}
          </a>
        )}
      </WithTip>
    </li>
  );
});

/** A check in progress follows the owner across layout changes. */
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
  const { overview, act, busy, offline, reconnect } = useHangar();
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
    if (offline) return reconnect().finally(() => setSyncing(false));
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
              ? `Found ${found.length} results, listed under Check results.`
              : found.map((finding) => `${finding.name} ${finding.rest}.`).join(" "),
        };
      },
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

function MachinesHeading({ id, count }: { id: string; count?: number }) {
  const { overview: { checkedAt }, busy, now, offline } = useHangar();
  const { syncing, nothingNew, check } = useCheck();
  const stale = !checkedAt || now - Date.parse(checkedAt) > staleCheckMs;
  const tip = useTip(offline ? "Try to reconnect" : checkedAt ? `Last checked at ${checkedTime(checkedAt)}` : "Not checked yet");
  const Icon = !offline && nothingNew && !syncing ? Check : RefreshCw;
  return (
    <div className="mb-1.5 shrink-0 px-2">
      <div className="flex items-center justify-between gap-1">
        <h2 id={id} className="text-sm font-semibold">{count ? plural(count, "machine") : "Machines"}</h2>
        <button
          type="button"
          data-focus-key="check-now"
          aria-disabled={busy || syncing || undefined}
          aria-busy={syncing || undefined}
          {...tip.on}
          onClick={() => void check()}
          className={cx(
            "-mr-1 flex min-h-8 items-center gap-1.5 rounded-lg px-1 text-caption font-medium text-muted hover:bg-hover hover:text-fg",
            syncing ? "cursor-progress" : busy && "cursor-not-allowed dim-late",
          )}>
          <Icon aria-hidden="true" className={cx("size-3.5", syncing && "spin", nothingNew && "text-ok")} />
          {syncing ? "Refreshing…" : offline ? "Retry" : "Refresh"}
        </button>
        {tip.shown}
      </div>
      {!offline && <p className={cx("text-caption leading-5", stale ? "text-warn" : "text-faint")}>
        {nothingNew && !syncing ? "No new changes" : checkedAt ? <>Checked <Ago at={checkedAt} plain /></> : "Not checked yet"}
      </p>}
    </div>
  );
}

/** When the last check ran, to the minute, with the day when it wasn't today: "12:40 PM". */
function checkedTime(checkedAt: string) {
  const at = new Date(checkedAt);
  return at.toDateString() === new Date().toDateString()
    ? at.toLocaleTimeString(undefined, { timeStyle: "short" })
    : at.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function ModeLink({ compact = false }: { compact?: boolean }) {
  const { overview } = useHangar();
  const auto = overview.mode === "auto";
  const Icon = auto ? Zap : Eye;
  return (
    <a href={href("settings")} data-focus-key="mode"
      className={cx(
        "flex items-center gap-2 rounded-lg text-sm font-medium hover:bg-hover",
        compact ? "min-h-10 px-2" : "min-h-11 px-2.5",
        auto ? "bg-warn-wash text-warn" : "text-muted hover:text-fg",
      )}>
      <Icon aria-hidden="true" className={cx("size-4 shrink-0", compact && "max-[400px]:hidden")} />
      <span className="whitespace-nowrap">{auto ? "Auto" : "Review"} mode</span>
      {!compact && <ChevronRight aria-hidden="true" className="ml-auto size-4 text-faint" />}
    </a>
  );
}

function Navigation({ current, item, sidebar = false, machineSelected = false }: { current: Tab; item: string | null; sidebar?: boolean; machineSelected?: boolean }) {
  const { overview, reports } = useHangar();
  const waiting = reports.reduce((sum, report) => sum + report.state.waiting, 0);
  const problems = overview.machines.filter((machine) => machine.problems.length).length;
  return (
    <nav aria-label="Views" className={cx(
      sidebar ? "mt-2 flex shrink-0 flex-col gap-0.5" :
        "flex max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-30 max-lg:h-(--nav-room) max-lg:border-t max-lg:border-line max-lg:bg-panel max-lg:pb-[env(safe-area-inset-bottom)] lg:items-center lg:gap-1",
    )}>
      {tabs.map((tab) => {
        const Icon = tabIcons[tab];
        const alert = tab === "machines" && problems > 0;
        const count = alert ? problems : tab === "changes" ? waiting : 0;
        const label = alert ? problems === 1 ? " machine with a problem" : " machines with problems" : " to review";
        const onMachine = machineSelected && tab === "machines";
        return (
          <a key={tab} href={href(tab)} title={count ? `${count}${label}` : undefined} aria-current={tab === current && !onMachine ? (item ? "true" : "page") : undefined}
            className={cx(
              "group flex items-center rounded-lg font-medium text-muted -outline-offset-2 hover:bg-hover hover:text-fg aria-[current]:text-fg",
              sidebar
                ? "min-h-9 gap-2.5 px-2 aria-[current]:bg-selected"
                : "min-w-0 justify-center gap-1 max-lg:flex-1 max-lg:flex-col max-lg:text-[clamp(0.6875rem,3vw,0.8125rem)] max-lg:leading-4 max-lg:aria-[current]:font-semibold max-lg:aria-[current]:text-fg lg:min-h-10 lg:gap-2 lg:px-2.5 lg:aria-[current]:bg-selected",
            )}>
            <span className="relative grid size-5 shrink-0 place-items-center">
              <Icon aria-hidden="true" className={cx("size-4.5", !sidebar && "max-lg:size-[1.3125rem]")} />
              {!sidebar && count > 0 && (
                <span className={cx("absolute -top-1 left-3.5 inline-grid h-4 min-w-4 place-items-center rounded-full px-1 text-[0.6875rem] leading-4 font-semibold text-panel lg:hidden",
                  alert ? "bg-bad" : "bg-muted")}>
                  {count > 99 ? "99+" : count}<span className="sr-only">{label}. </span>
                </span>
              )}
            </span>
            {tabNames[tab]}
            {count > 0 && (
              <span className={cx("ml-auto inline-flex h-5 min-w-5 items-center justify-center gap-1 rounded-full px-1.5 text-xs font-semibold tabular-nums",
                alert ? "bg-bad/10 text-bad" : "bg-fg/8 text-fg", !sidebar && "max-lg:hidden")}>
                {alert && sidebar && <CircleAlert aria-hidden="true" className="size-3" />}
                {count}<span className="sr-only">{label}</span>
              </span>
            )}
          </a>
        );
      })}
    </nav>
  );
}

function MobileBar({ current, item, sidebarHidden, onShowSidebar }: {
  current: Tab;
  item: string | null;
  sidebarHidden: boolean;
  onShowSidebar: () => void;
}) {
  const { overview, busy, offline, now } = useHangar();
  const { syncing, nothingNew, check } = useCheck();
  const stale = !overview.checkedAt || now - Date.parse(overview.checkedAt) > staleCheckMs;
  const done = !offline && nothingNew && !syncing;
  const Icon = done ? Check : RefreshCw;
  const label = syncing ? "Refreshing…" : offline ? "Retry" : done ? "No new changes" : "Refresh";
  return (
    <header data-bar className={cx(
      "sticky top-0 z-30 flex h-[57px] shrink-0 items-center gap-2 border-b border-line bg-panel px-3 lg:static lg:h-16 lg:gap-4 lg:border-0 lg:bg-bg lg:px-4",
      !sidebarHidden && "lg:hidden",
    )}>
      {sidebarHidden && (
        <IconButton icon={PanelLeftOpen} label="Show sidebar" keys={sidebarKey} data-sidebar-toggle
          aria-keyshortcuts={sidebarShortcut} onClick={onShowSidebar} className="max-lg:hidden" />
      )}
      <a href={href("changes")} className="flex min-h-11 items-center rounded-md lg:max-xl:hidden">
        <Wordmark compact={overview.mode === "auto"} />
      </a>
      <Navigation current={current} item={item} />
      <div className="ml-auto flex items-center gap-1 max-[390px]:gap-0">
        {overview.mode === "auto" && <ModeLink compact />}
        <button type="button" aria-label={label} aria-busy={syncing || undefined} aria-disabled={busy || syncing || undefined}
          data-focus-key="check-now" onClick={() => void check()}
          title={offline ? "Try to reconnect" : overview.checkedAt ? `Last checked at ${checkedTime(overview.checkedAt)}` : "Not checked yet"}
          className={cx(
            "inline-flex min-h-11 min-w-11 items-center justify-center gap-2 rounded-lg px-2 text-sm font-medium hover:bg-hover max-[390px]:gap-1 max-[390px]:px-1",
            !offline && stale ? "bg-warn-wash text-warn" : "text-muted hover:text-fg",
          )}>
          <Icon aria-hidden="true" className={cx("size-4.5 max-[365px]:hidden", syncing && "spin", done && "text-ok")} />
          <span className="sm:hidden">{syncing ? "Wait…" : offline ? "Retry" : "Refresh"}</span>
          <span className="max-sm:hidden">{label}</span>
        </button>
      </div>
    </header>
  );
}

function Pair({ api }: { api: Api }) {
  const [code, setCode] = useState("");
  const [sending, setSending] = useState(false);
  const [refusal, setRefusal] = useState("");
  return (
    <section className="w-full max-w-md px-6 py-8" aria-labelledby="pair-title">
      <h1 id="pair-title" className="text-2xl font-semibold tracking-tight">Pair this browser</h1>
      <p className="mt-2 text-muted">This browser will be able to accept changes for all machines.</p>
      <p className="mt-6 mb-2">1. Run this in a terminal on the computer running Agent Hangar.</p>
      <Command text="hangar pair" />
      <form
        className="mt-5 space-y-3"
        onSubmit={(event) => {
          event.preventDefault();
          if (sending) return;
          const entered = code.replace(/[\s-]/g, "").toUpperCase();
          if (!/^[A-HJ-NP-Z2-9]{8}$/.test(entered)) {
            setRefusal("Enter all 8 characters. The code never uses I, O, 0 or 1.");
            return;
          }
          setSending(true);
          setRefusal("");
          api.pair(entered).then(
            // The server sends the paired page with its token.
            () => location.reload(),
            (cause: unknown) => {
              setSending(false);
              setRefusal(cause instanceof Error ? cause.message : "This browser couldn't be paired.");
            },
          );
        }}
      >
        <label className="flex flex-col gap-2">
          <span>2. Enter the code within 10 minutes.</span>
          <input
            required
            autoCorrect="off"
            autoComplete="one-time-code"
            placeholder="Code from terminal"
            autoCapitalize="characters"
            spellCheck={false}
            value={code}
            maxLength={17}
            aria-describedby="code-help code-error"
            aria-invalid={!!refusal}
            onChange={(event) => {
              setCode(event.target.value.replace(/[\s-]/g, "").toUpperCase());
              setRefusal("");
            }}
            className={cx(fieldLook, "font-mono tracking-widest placeholder:font-sans placeholder:tracking-normal")}
          />
        </label>
        <p id="code-help" hidden={!!refusal} className="text-sm text-muted">8 characters, never I, O, 0 or 1. The dash is optional.</p>
        <p id="code-error" role="alert" className="text-sm text-bad empty:hidden">{refusal}</p>
        <Button type="submit" look="primary" disabled={sending}>
          {sending ? "Pairing…" : "Pair this browser"}
        </Button>
      </form>
    </section>
  );
}

/** The page when the program stops answering before the first report arrived. */
function Down({ retry }: { retry: () => Promise<void> }) {
  const [retrying, setRetrying] = useState(false);
  const [still, setStill] = useState("");
  return (
    <section className="w-full max-w-md px-6 py-8" aria-labelledby="reconnect-title">
      <h1 id="reconnect-title" className="text-2xl font-semibold tracking-tight">
        {navigator.onLine ? "Can't reach Agent Hangar" : "You're offline"}
      </h1>
      <div role="alert" className="mt-3 space-y-4">
        {navigator.onLine ? (
          <>
            <p>Check that the computer running Agent Hangar is awake. For remote access, check Tailscale on both devices.</p>
            <p>If Agent Hangar stopped, run this there and leave the terminal open.</p>
            <Command text="hangar serve" />
          </>
        ) : <p>Reconnect this device to see your machines' reports.</p>}
        <p className="text-sm text-muted">This page tries again every 5 seconds.</p>
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-3">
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
    </section>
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
        "rise fixed inset-x-4 bottom-[calc(var(--nav-room)+max(var(--bar),var(--selection-room,0px))+0.75rem)] z-30 lg:bottom-[calc(max(var(--bar),var(--selection-room,0px))+var(--gap))] flex items-start gap-3 rounded-xl border bg-raised py-3 pr-3.5 pl-3.5 shadow-(--shadow-pop) sm:left-auto sm:right-4 sm:w-[24rem] lg:right-(--right)",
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
            className="max-h-[min(38dvh,18rem)] min-w-0 flex-1 overflow-y-auto overscroll-contain pt-px pr-8 [overflow-wrap:anywhere]"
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
