import { createContext, use, useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { Api } from "../api/client";
import type { Overview } from "../api/types";
import type { Index } from "./words";

export interface Hangar extends Index {
  api: Api;
  overview: Overview;
  now: number;
  /** True while a decision is on its way to the server. */
  busy: boolean;
  /** Runs one action, shows `done` when it worked, and resolves to whether it did. */
  act: (run: (api: Api) => Promise<Overview>, done: (overview: Overview) => string) => Promise<boolean>;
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

  const refresh = useCallback(async () => {
    const started = generation.current;
    try {
      const overview = await api.overview();
      if (started === generation.current) setState({ overview, error: null });
    } catch (cause) {
      if (started === generation.current) setState((last) => ({ ...last, error: errorText(cause) }));
    }
  }, [api]);

  const apply = useCallback((overview: Overview) => {
    generation.current += 1;
    setState({ overview, error: null });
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

  return { ...state, apply, refresh };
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
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
};

export function useRoute(): { tab: Tab; item: string | null } {
  const hash = useSyncExternalStore(subscribeToHash, () => location.hash);
  const [tab = "", item] = hash.replace(/^#\/?/, "").split("/");
  return { tab: isTab(tab) ? tab : "changes", item: item ? decode(item) : null };
}

function decode(part: string): string | null {
  try {
    return decodeURIComponent(part);
  } catch {
    return null;
  }
}
