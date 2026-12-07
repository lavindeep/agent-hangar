import { createContext, type ReactNode, use, useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { flushSync } from "react-dom";
import { type Api, unpaired } from "../api/client";
import type { Overview } from "../api/types";
import type { Index } from "./words";

export interface Hangar extends Index {
  api: Api;
  overview: Overview;
  now: number;
  /** True while a decision is on its way to the server. */
  busy: boolean;
  /**
   * Runs one action, shows `done` when it worked, and resolves to whether it did. A `{ quiet }`
   * result is only announced, for an outcome the place it was asked from already shows. A
   * `findings` result is a list whose rows carry their own icons, with the words to announce. A
   * `still` action applies its result without a transition, so nothing on the page stops taking clicks.
   */
  act: (
    run: (api: Api) => Promise<Overview>,
    done: (overview: Overview) => ReactNode | { quiet: string } | { findings: ReactNode; spoken: string },
    options?: { still?: boolean },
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
  // A poll that started before a POST finished would put the old state back.
  const generation = useRef(0);
  // Polls can overlap on a flaky network, so an answer counts only if no later one has landed.
  const asked = useRef(0);
  const answered = useRef(0);

  // The server answers one request at a time, so a read behind a slow check would time out and
  // look like an outage. Polls wait while an action runs, and what one says meanwhile is dropped.
  const acting = useRef(0);

  const refresh = useCallback(async () => {
    if (acting.current > 0) return;
    const started = generation.current;
    const turn = ++asked.current;
    const isLatest = () => {
      if (acting.current > 0 || started !== generation.current || turn <= answered.current) return false;
      answered.current = turn;
      return true;
    };
    try {
      const overview = await api.overview();
      if (isLatest()) setState({ overview, error: null });
    } catch (cause) {
      const error = errorText(cause);
      // An unpaired device must not see the last report again if a later poll fails another way.
      if (isLatest()) setState((last) => ({ overview: error === unpaired ? null : last.overview, error }));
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

  const apply = useCallback((overview: Overview, still = false) => {
    generation.current += 1;
    const update = () => setState({ overview, error: null });
    if (still) update();
    else transition(update);
  }, []);

  useEffect(() => {
    let timer: number | undefined;
    const sync = () => {
      window.clearInterval(timer);
      if (document.hidden) return;
      void refresh();
      timer = window.setInterval(refresh, pollMs);
    };
    sync();
    document.addEventListener("visibilitychange", sync);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", sync);
    };
  }, [refresh]);

  return { ...state, apply, refresh, during };
}

/** The current time, moved on often enough for "3 minutes ago" to stay true. */
export function useNow(): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), pollMs);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

export type Loaded<T> =
  | { status: "loading" }
  | { status: "ready"; value: T }
  | { status: "error"; message: string; retry: () => void };

/** Loads one thing by key, and loads again when the key changes. */
export function useLoaded<T>(key: string, load: () => Promise<T>): Loaded<T> {
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<{ key: string; loaded: Loaded<T> } | null>(null);
  const loadRef = useRef(load);
  loadRef.current = load;

  useEffect(() => {
    let current = true;
    const retry = () => setAttempt((count) => count + 1);
    loadRef.current().then(
      (value) => current && setResult({ key, loaded: { status: "ready", value } }),
      (cause: unknown) =>
        current && setResult({ key, loaded: { status: "error", message: errorText(cause), retry } }),
    );
    return () => {
      current = false;
    };
  }, [key, attempt]);

  return result?.key === key ? result.loaded : { status: "loading" };
}

export const tabs = ["changes", "machines", "library", "history"] as const;
export type Tab = (typeof tabs)[number];

const isTab = (value: string): value is Tab => tabs.some((tab) => tab === value);

/** "#/library/skills/review/SKILL.md" selects the library tab and that item. */
export const href = (tab: Tab, item?: string) =>
  item ? `#/${tab}/${encodeURIComponent(item)}` : `#/${tab}`;

const subscribeToHash = (onChange: () => void) => {
  const changed = () => transition(onChange);
  window.addEventListener("hashchange", changed);
  return () => window.removeEventListener("hashchange", changed);
};

/** Runs a state change as a view transition, so what changed cross-fades and moves into place. */
export function transition(update: () => void, type?: string) {
  // Engines without transition types would run a typed one with the default page cross-fade.
  const unsupported =
    !document.startViewTransition || (type !== undefined && !("types" in ViewTransition.prototype));
  // A transition takes the taps meant for an open dialog, and the page behind it is out of view.
  const covered = document.querySelector("dialog:modal") !== null;
  if (unsupported || covered || matchMedia("(prefers-reduced-motion: reduce)").matches) {
    update();
    return;
  }
  const run = () => flushSync(update);
  // A transition cut short by the next one still applies its update; only the animation is skipped.
  document.startViewTransition(type ? { update: run, types: [type] } : run).ready.catch(() => {});
}

/** A view-transition-name for a row, so it slides into place when the rows around it change. */
export const rowName = (id: string) => `row-${id.replace(/[^a-zA-Z0-9_-]/g, "_")}`;

export function useRoute(): { tab: Tab; item: string | null } {
  return routeOf(useSyncExternalStore(subscribeToHash, () => location.hash));
}

/** The address as it is now. The route a view renders from trails it while a view transition runs. */
export const currentRoute = () => routeOf(location.hash);

function routeOf(hash: string): { tab: Tab; item: string | null } {
  const [tab = "", item] = hash.replace(/^#\/?/, "").split("/");
  return { tab: isTab(tab) ? tab : "changes", item: item ? decode(item) : null };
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
