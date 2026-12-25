import { forgetDiffs } from "./kept";
import type { ApiError, Change, Dashboard, Diff, LinkImport, Mode, Overview, Selector, Tool } from "./types";

export interface InstructionsRule {
  scope: "default" | "tool" | "machine" | "target";
  /** A tool, a machine id or a target id. Empty for the default. */
  key: string;
  /** Null removes the rule, so the next most specific one applies. */
  file: string | null;
  /** Full library commit reviewed when the form opened. Older clients omit it. */
  head?: string;
  /** Target id to file for conflicts caused by this rule. */
  overrides?: Record<string, string>;
}

/** The form and the mock both apply choices only where the edited rule needs one. */
export function planInstructions({ library, machines }: Overview, rule?: InstructionsRule) {
  const current = library.assignment;
  const planned = { ...current, target: { ...current.target } };
  if (rule) {
    const { scope, key, file } = rule;
    if (scope === "default") planned.default = file ?? current.default;
    else {
      const entries: Record<string, string> = { ...current[scope] };
      if (file) entries[key] = file;
      else delete entries[key];
      planned[scope] = entries;
    }
  }
  const targets = machines.flatMap((machine) => machine.targets.map((target) => {
    function assigned(rules: typeof current) {
      const tool = rules.tool[target.tool];
      const local = rules.machine[machine.id];
      return rules.target[target.id] || (tool && local && tool !== local ? null : tool || local || rules.default);
    }
    const affected = (rule?.scope === "tool" && rule.key === target.tool) ||
      (rule?.scope === "machine" && rule.key === machine.id) ||
      (rule?.scope === "target" && rule.key === target.id);
    const needsChoice = affected && rule?.scope !== "target" && assigned(planned) === null;
    const choice = needsChoice && rule?.overrides?.[target.id];
    if (choice) planned.target[target.id] = choice;
    return {
      target, affected, needsChoice, file: assigned(planned), before: assigned(current),
      tool: planned.tool[target.tool], local: planned.machine[machine.id],
    };
  }));
  return { planned, targets };
}

interface OnlyRule {
  head: string;
  kind: "skill" | "agent";
  name: string;
  only: Selector[] | null;
}

export interface Upload {
  kind: "skill" | "instructions" | "agent";
  name: string;
  /** Paths are relative to the dropped folder. */
  files: { path: string; file: File }[];
}

export interface LibraryFile {
  path: string;
  content: string;
  binary: boolean;
}

/** A change as the owner saw it. The version makes the decision land on that content. */
export type Decided = Pick<Change, "id" | "version">;

export interface Api {
  overview(): Promise<Overview>;
  dashboard(): Promise<Dashboard>;
  /** Refused when the change no longer holds that version, so a diff always matches its row. */
  changeDiff(change: Decided): Promise<Diff>;
  accept(changes: Decided[], head: string): Promise<Overview>;
  /** Adds a machine's own instructions file to the library under its own name, for that tool alone. */
  acceptSeparate(changes: Decided[], head: string): Promise<Overview>;
  discard(changes: Decided[]): Promise<Overview>;
  keepLocal(changes: Decided[]): Promise<Overview>;
  /** Undoes keepLocal: the file waits for a decision again. */
  offerAgain(machine: string, item: string): Promise<Overview>;
  historyDiff(commit: string): Promise<Diff>;
  rollback(commit: string, head: string): Promise<Overview>;
  setMode(mode: Mode): Promise<Overview>;
  assignInstructions(rule: InstructionsRule): Promise<Overview>;
  assignOnly(rule: OnlyRule): Promise<Overview>;
  importFiles(upload: Upload): Promise<Overview>;
  importLink(url: string): Promise<LinkImport>;
  libraryFile(path: string): Promise<LibraryFile>;
  sync(): Promise<Overview>;
  /** Pairs this device with the code the owner got from hangar pair. The page reloads afterwards. */
  pair(code: string): Promise<void>;
}

export const tools = ["claude", "codex", "antigravity"] as const satisfies readonly Tool[];

// Takes the last non-empty tag, so it works whether the server fills in the tag in
// index.html or adds one of its own.
function token(page = document): string {
  const tags = page.querySelectorAll<HTMLMetaElement>('meta[name="hangar-token"]');
  return [...tags].findLast((tag) => tag.content)?.content ?? "";
}

/** A POST the server refused before acting, because this page's token is from an earlier run. */
class OldToken extends Error {}

// A restarted server has a new token, which it puts in the page it serves.
async function renewToken() {
  const page = await fetch(location.pathname, { signal: AbortSignal.timeout(10_000) }).then((response) => response.text());
  const fresh = token(new DOMParser().parseFromString(page, "text/html"));
  if (!fresh) return;
  const tag = document.createElement("meta");
  tag.name = "hangar-token";
  tag.content = fresh;
  document.head.append(tag);
}

/** What a request that got no answer at all says, so the page can tell it from the server's errors. */
export const unreachable = "Can't reach Agent Hangar.";

/** What the server tells a device that reaches a shared dashboard and isn't paired with it. */
export const unpaired = "This device isn't paired with Agent Hangar.";

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  // An action that timed out, even partway through its answer, may still have run, so it isn't
  // called unreachable or unreadable.
  const late = () => init?.method === "POST" && init.signal?.aborted === true;
  const lateText = "Agent Hangar didn't answer in time. Its next report shows whether that went through.";
  const response = await fetch(path, init).catch(() => {
    throw new Error(late() ? lateText : unreachable);
  });
  // The device was unpaired, or the page is from an earlier run of the server.
  if (response.status === 401 || response.status === 403) forgetDiffs();
  if (response.status === 403 && init?.method === "POST") {
    const body: Partial<ApiError> = await response.json().catch(() => ({}));
    throw new OldToken(body.error ?? "This page is out of date. Reload it.");
  }
  if (response.status === 401) throw new Error(unpaired);
  if (!response.ok) {
    const body: Partial<ApiError> = await response.json().catch(() => ({}));
    throw new Error(body.error ?? `Agent Hangar answered with an error (${response.status}).`);
  }
  const body: Promise<T> = response.json();
  return body.catch(() => {
    throw new Error(late() ? lateText : "Agent Hangar sent an answer this page can't read. Reload the page.");
  });
}

// A read that hangs is treated as no answer, so the page can say so and offer to retry.
const get = <T>(path: string, query?: Record<string, string>) =>
  request<T>(query ? `${path}?${new URLSearchParams(query)}` : path, { signal: AbortSignal.timeout(10_000) });

// After a restart of the server the page's token is stale; the server refuses before acting, so the
// page takes the new token and sends once more. An action that hangs is given up on after a minute,
// long enough for a slow fetch of the library, so the page stops waiting and its polls show the result.
async function post<T extends Overview = Overview>(path: string, body?: object): Promise<T> {
  const send = () =>
    request<T>(path, {
      method: "POST",
      signal: AbortSignal.timeout(60_000),
      headers: {
        "X-Hangar-Token": token(),
        ...(body && !(body instanceof FormData) && { "Content-Type": "application/json" }),
      },
      body: body instanceof FormData ? body : body && JSON.stringify(body),
    });
  try {
    return await send();
  } catch (cause) {
    if (!(cause instanceof OldToken)) throw cause;
    await renewToken().catch(() => {});
    return send();
  }
}

const decide = (path: string) => (changes: Decided[], head?: string) =>
  post(path, {
    head,
    ids: changes.map(({ id }) => id),
    versions: Object.fromEntries(changes.map(({ id, version }) => [id, version])),
  });

const httpApi: Api = {
  overview: () => get("api/overview"),
  dashboard: () => get("api/dashboard"),
  changeDiff: ({ id, version }) => get("api/changes/diff", { id, version }),
  accept: decide("api/changes/accept"),
  discard: decide("api/changes/discard"),
  acceptSeparate: decide("api/changes/accept-separate"),
  keepLocal: decide("api/changes/keep-local"),
  offerAgain: (machine, item) => post("api/changes/offer", { machine, item }),
  historyDiff: (commit) => get("api/history/diff", { commit }),
  rollback: (commit, head) => post("api/history/rollback", { commit, head }),
  setMode: (mode) => post("api/mode", { mode }),
  assignInstructions: (rule) => post("api/assign/instructions", rule),
  assignOnly: (rule) => post("api/assign/only", rule),
  importFiles: ({ kind, name, files }) => {
    const form = new FormData();
    form.set("kind", kind);
    form.set("name", name);
    // Browsers escape quotes and line breaks in multipart filenames.
    form.set("paths", JSON.stringify(files.map(({ path }) => path)));
    for (const { file } of files) form.append("files", file, "file");
    return post("api/import/files", form);
  },
  importLink: (url) => post<LinkImport>("api/import/link", { url }),
  libraryFile: (path) => get("api/library/file", { path }),
  sync: () => post("api/sync"),
  // A device that isn't paired has no token yet, and the code is what the server checks.
  pair: (code) =>
    request<void>("pair", {
      method: "POST",
      signal: AbortSignal.timeout(10_000),
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
    }),
};

/** Mock data is for `pnpm dev` only. A built dashboard always shows its server's data. */
export async function loadApi(): Promise<Api> {
  if (!import.meta.env.DEV) return httpApi;
  const { createMockApi } = await import("./mock");
  const mock = new URLSearchParams(location.search).get("mock");
  return createMockApi({ down: mock === "down", paired: mock !== "unpaired" });
}
