import type { ApiError, Change, Diff, Mode, Overview, Selector, Tool } from "./types";

export interface InstructionsRule {
  scope: "default" | "tool" | "machine" | "target";
  /** A tool, a machine id or a target id. Empty for the default. */
  key: string;
  /** Null removes the rule, so the next most specific one applies. */
  file: string | null;
}

export interface OnlyRule {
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
  changeDiff(id: string): Promise<Diff>;
  accept(changes: Decided[]): Promise<Overview>;
  /** Adds a machine's own instructions file to the library under its own name, for that tool alone. */
  acceptSeparate(changes: Decided[]): Promise<Overview>;
  discard(changes: Decided[]): Promise<Overview>;
  keepLocal(changes: Decided[]): Promise<Overview>;
  /** Undoes keepLocal: the file waits for a decision again. */
  offerAgain(machine: string, item: string): Promise<Overview>;
  historyDiff(commit: string): Promise<Diff>;
  rollback(commit: string): Promise<Overview>;
  setMode(mode: Mode): Promise<Overview>;
  assignInstructions(rule: InstructionsRule): Promise<Overview>;
  assignOnly(rule: OnlyRule): Promise<Overview>;
  importFiles(upload: Upload): Promise<Overview>;
  importLink(url: string): Promise<Overview>;
  libraryFile(path: string): Promise<LibraryFile>;
  sync(): Promise<Overview>;
}

export const tools = ["claude", "codex", "antigravity"] as const satisfies readonly Tool[];

// Takes the last non-empty tag, so it works whether the server fills in the tag in
// index.html or adds one of its own.
function token(): string {
  const tags = document.querySelectorAll<HTMLMetaElement>('meta[name="hangar-token"]');
  return [...tags].findLast((tag) => tag.content)?.content ?? "";
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init).catch(() => {
    throw new Error("Agent Hangar isn't answering on this machine.");
  });
  if (!response.ok) {
    const body: Partial<ApiError> = await response.json().catch(() => ({}));
    throw new Error(body.error ?? `Agent Hangar answered with an error (${response.status}).`);
  }
  const body: Promise<T> = response.json();
  return body.catch(() => {
    throw new Error("Agent Hangar sent an answer this page can't read. Reload the page.");
  });
}

const get = <T>(path: string, query?: Record<string, string>) =>
  request<T>(query ? `${path}?${new URLSearchParams(query)}` : path);

const post = <T = Overview>(path: string, body?: object) =>
  request<T>(path, {
    method: "POST",
    headers: {
      "X-Hangar-Token": token(),
      ...(body && !(body instanceof FormData) && { "Content-Type": "application/json" }),
    },
    body: body instanceof FormData ? body : body && JSON.stringify(body),
  });

const decide = (path: string) => (changes: Decided[]) =>
  post(path, {
    ids: changes.map(({ id }) => id),
    versions: Object.fromEntries(changes.map(({ id, version }) => [id, version])),
  });

const httpApi: Api = {
  overview: () => get("api/overview"),
  changeDiff: (id) => get("api/changes/diff", { id }),
  accept: decide("api/changes/accept"),
  discard: decide("api/changes/discard"),
  acceptSeparate: decide("api/changes/accept-separate"),
  keepLocal: decide("api/changes/keep-local"),
  offerAgain: (machine, item) => post("api/changes/offer", { machine, item }),
  historyDiff: (commit) => get("api/history/diff", { commit }),
  rollback: (commit) => post("api/history/rollback", { commit }),
  setMode: (mode) => post("api/mode", { mode }),
  assignInstructions: (rule) => post("api/assign/instructions", rule),
  assignOnly: (rule) => post("api/assign/only", rule),
  importFiles: ({ kind, name, files }) => {
    const form = new FormData();
    form.set("kind", kind);
    form.set("name", name);
    for (const { path, file } of files) form.append("files", file, path);
    return post("api/import/files", form);
  },
  importLink: (url) => post("api/import/link", { url }),
  libraryFile: (path) => get("api/library/file", { path }),
  sync: () => post("api/sync"),
};

/** The mock data stays out of the page unless it is asked for. */
export async function loadApi(): Promise<Api> {
  const mock = new URLSearchParams(location.search).get("mock");
  if (!import.meta.env.DEV && mock === null) return httpApi;
  const { createMockApi } = await import("./mock");
  return createMockApi({ down: mock === "down" });
}
