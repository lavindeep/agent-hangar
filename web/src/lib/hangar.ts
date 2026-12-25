import { createContext, type ReactNode, use, useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { type Api, unpaired } from "../api/client";
import { kept, keepDiff } from "../api/kept";
import type { Diff, Overview } from "../api/types";
import type { Index, Report } from "./words";

export interface Hangar extends Index {
  api: Api;
  overview: Overview;
  reports: Report[];
  now: number;
  /** True while a command is in progress. */
  busy: boolean;
  offline: boolean;
  reconnect: () => Promise<void>;
  /**
   * Runs one action, shows `done` when it worked, and resolves to whether it did. A `{ quiet }`
   * result is only announced, for an outcome the place it was asked from already shows. A
   * `findings` result is a list whose rows carry their own icons, with the words to announce.
   */
  act: <T extends Overview>(
    run: (api: Api) => Promise<T>,
    done: (overview: T) => ReactNode | { quiet: string } | { findings: ReactNode; spoken: string },
  ) => Promise<boolean>;
}

export const HangarContext = createContext<Hangar | null>(null);

export function useHangar(): Hangar {
  const hangar = use(HangarContext);
  if (!hangar) throw new Error("useHangar needs a HangarContext above it");
  return hangar;
}

export const errorText = (cause: unknown) =>
  cause instanceof Error ? cause.message : "Something went wrong.";

const pollMs = 5000;

/** Polls the overview while the tab is visible. `apply` takes the overview a POST returns. */
export function useOverview(api: Api) {
  const [state, setState] = useState<{ overview: Overview | null; error: string | null }>({
    overview: null,
    error: null,
  });
  // Each response supersedes older requests, including polls still in flight.
  const asked = useRef(0);
  const answered = useRef(0);

  // The server answers one request at a time, so a read behind a slow check would time out and
  // look like an outage. Polls wait while an action runs, and what one says meanwhile is dropped.
  const acting = useRef(0);
  // Between syncs the same report comes back many times. Keep search results and rows intact.
  const previous = useRef("");

  const refresh = useCallback(async () => {
    if (acting.current > 0) return;
    const turn = ++asked.current;
    const isLatest = () => {
      if (acting.current > 0 || turn <= answered.current) return false;
      answered.current = turn;
      return true;
    };
    try {
      const overview = await api.overview();
      if (!isLatest()) return;
      const snapshot = JSON.stringify(overview);
      if (previous.current === snapshot) return;
      previous.current = snapshot;
      setState({ overview, error: null });
    } catch (cause) {
      const error = errorText(cause);
      // An unpaired device must not see the last report again if a later poll fails another way.
      if (!isLatest()) return;
      previous.current = "";
      setState((last) => last.error === error ? last : { overview: error === unpaired ? null : last.overview, error });
    }
  }, [api]);

  const during = useCallback(async <T,>(action: Promise<T>) => {
    acting.current += 1;
    try {
      return await action;
    } finally {
      acting.current -= 1;
    }
  }, []);

  const apply = useCallback((overview: Overview) => {
    answered.current = ++asked.current;
    previous.current = "";
    setState({ overview, error: null });
  }, []);

  useVisibleInterval(refresh, pollMs);

  return { ...state, apply, refresh, during };
}

/** Pause while hidden and refresh as soon as the page becomes visible. */
function useVisibleInterval(update: () => void, interval: number) {
  useEffect(() => {
    let timer: number | undefined;
    const start = () => {
      window.clearInterval(timer);
      if (document.hidden) return;
      update();
      timer = window.setInterval(update, interval);
    };
    start();
    document.addEventListener("visibilitychange", start);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", start);
    };
  }, [update, interval]);
}

export function useNow(): number {
  const [now, setNow] = useState(Date.now);
  useVisibleInterval(useCallback(() => setNow(Date.now()), []), 30_000);
  return now;
}

export type Loaded<T> =
  | { status: "loading" }
  | { status: "ready"; value: T }
  | { status: "error"; message: string; retry: () => void };

/** Loads one thing by key, and loads again when the key changes. */
export function useLoaded<T>(key: string, load: () => Promise<T>, refreshOn?: string | null): Loaded<T> {
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<{ key: string; loaded: Loaded<T> } | null>(null);
  const loadRef = useRef(load);
  loadRef.current = load;

  useEffect(() => {
    let current = true;
    const retry = () => {
      setResult(null);
      setAttempt((count) => count + 1);
    };
    loadRef.current().then(
      (value) => current && setResult({ key, loaded: { status: "ready", value } }),
      (cause: unknown) =>
        current && setResult({ key, loaded: { status: "error", message: errorText(cause), retry } }),
    );
    return () => {
      current = false;
    };
  }, [key, attempt, refreshOn]);

  return result?.key === key ? result.loaded : { status: "loading" };
}

/** Loads a diff whose key names fixed content, or shows it at once if this page had it open before. */
export function useDiff(key: string, load: () => Promise<Diff>): Loaded<Diff> {
  // Held for as long as the key is shown, because another diff can push this one out of the store.
  const again = useMemo(() => {
    const value = kept.get(key);
    return value && { status: "ready" as const, value };
  }, [key]);
  const loaded = useLoaded(key, async () => {
    if (again) return again.value;
    const store = kept;
    const diff = await load();
    keepDiff(store, key, diff);
    return diff;
  });
  return again ?? loaded;
}

export const tabs = ["changes", "library", "machines", "history", "settings"] as const;
export type Tab = (typeof tabs)[number];

const isTab = (value: string): value is Tab => tabs.some((tab) => tab === value);

/** "#/library/skills/review/SKILL.md" selects the library tab and that item. */
export const href = (tab: Tab, item?: string, scope?: string | null) => {
  const path = item ? `#/${tab}/${encodeURIComponent(item)}` : `#/${tab}`;
  return scope && tab === "changes" ? `${path}?machine=${encodeURIComponent(scope)}` : path;
};

const subscribeToHash = (onChange: () => void) => {
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
};

export function useRoute() {
  return routeOf(useSyncExternalStore(subscribeToHash, () => location.hash));
}

/** The address as it is now. The page can change before an action finishes. */
export const currentRoute = () => routeOf(location.hash);

function routeOf(hash: string): { tab: Tab; item: string | null; scope: string | null } {
  const [path = "", params] = hash.replace(/^#\/?/, "").split("?", 2);
  const [tab = "", item] = path.split("/");
  const scope = tab === "changes" && params ? new URLSearchParams(params).get("machine") || null : null;
  return { tab: isTab(tab) ? tab : "changes", item: item ? decode(item) : null, scope };
}

/** Whether a media query matches, kept up to date. */
export function useMedia(query: string) {
  return useSyncExternalStore(
    (changed) => {
      const list = window.matchMedia(query);
      list.addEventListener("change", changed);
      return () => list.removeEventListener("change", changed);
    },
    () => window.matchMedia(query).matches,
  );
}

function decode(part: string): string | null {
  try {
    return decodeURIComponent(part);
  } catch {
    return null;
  }
}

let decided = false;

/** Notes that a decision ran, so focus on the body afterwards means its button went away. */
export function noteDecision() {
  decided = true;
}

let movedTo: string | null = null;

/**
 * Replaces the address without a history entry, when the page moves on from a decided change or
 * names the change it already shows. The owner opened nothing, so the notice stays.
 */
export function moveOn(to: string) {
  if (location.hash === to) return;
  movedTo = to;
  history.replaceState(history.state, "", to);
  window.dispatchEvent(new HashChangeEvent("hashchange"));
}

/** Whether the address is still the one moveOn last set, so the notice stays. Reading it clears it. */
export function tookMoveOn() {
  const was = movedTo === location.hash;
  movedTo = null;
  return was;
}

let followed = false;

/** Notes that the owner followed a link to a change from outside the page, so its heading takes focus. */
export function noteFollow() {
  followed = true;
}

/**
 * Moves focus to the heading of the change that just opened when it was followed to or focus was lost: the
 * decided change's button is gone, or a phone hid the row that was picked.
 */
export function useFocusWhenLost(key?: unknown) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    const active = document.activeElement;
    // A fresh page also has focus on the body, but only a decision can take it away.
    const dropped = decided && (!active || active === document.body);
    const follow = followed;
    followed = false;
    const lost = follow || dropped || (active instanceof HTMLElement && active !== document.body && !active.checkVisibility());
    if (!lost) return;
    // On a phone the list can show instead of this pane; its heading takes focus then.
    const target = heading.current?.checkVisibility() ? heading.current : document.querySelector<HTMLElement>("main h1[tabindex]");
    target?.focus({ preventScroll: true });
  }, [key]);
  return heading;
}
