import { FolderOpen, FolderUp, Link2, Plus, Upload as UploadIcon } from "lucide-react";
import { useState, type DragEvent, type ReactNode } from "react";
import type { Upload } from "../../api/client";
import type { Overview } from "../../api/types";
import { Button, cx, fieldLook } from "../../components/ui";
import { href, useHangar } from "../../lib/hangar";
import { list, plural } from "../../lib/words";
import { Section } from "./parts";

type UploadFile = Upload["files"][number];

interface Staged extends Upload {
  /** A plain sentence when the dropped files can't be imported as they are. */
  problem: string | null;
}

const bare = (name: string) => name.replace(/\.md$/, "");

/**
 * "Changes", linked to the change an import made on this machine. A drop names what it made.
 * A link import's change is found as the one that wasn't there before. The sync after an
 * import can also bring other machines' new changes.
 */
function changesLink(before: Overview, after: Overview, upload?: Pick<Upload, "kind" | "name">): ReactNode {
  const known = new Set(before.changes.map((change) => change.id));
  const made = after.changes.find(
    (change) =>
      change.machine === after.self &&
      (upload
        ? change.kind === upload.kind && bare(change.name) === bare(upload.name)
        : change.kind === "skill" && !known.has(change.id)),
  );
  return (
    <a href={made ? href("changes", made.id) : href("changes")} className="underline underline-offset-4">
      Changes
    </a>
  );
}

// An import lands on this machine as a change. It is in the library only once accepted.
const afterImport = (upload: Pick<Upload, "kind" | "name">, before: Overview, after: Overview) =>
  after.mode === "auto" ? (
    <>
      Imported. {upload.name} is on this machine. Auto mode accepts it within a minute if it passes every check. It
      waits in {changesLink(before, after, upload)} until then.
    </>
  ) : (
    <>
      Imported. {upload.name} waits in {changesLink(before, after, upload)}.
    </>
  );

const kinds: { kind: Upload["kind"]; label: string; nameHint: string }[] = [
  { kind: "skill", label: "A skill", nameHint: "The name of the skill's folder in the library." },
  { kind: "instructions", label: "An instructions file", nameHint: "The file's name in the library, like work.md." },
  { kind: "agent", label: "A subagent", nameHint: "The subagent's name, without .md." },
];

// The same names as place.Ignored in internal/place/links.go, which the engine leaves out
// anyway. Skipping them here keeps a .venv from being uploaded at all.
const junk = new Set([
  ".git",
  ".DS_Store",
  "Thumbs.db",
  "desktop.ini",
  "__pycache__",
  "node_modules",
  ".venv",
  ".pytest_cache",
  ".ruff_cache",
  ".mypy_cache",
]);
const isJunk = (path: string) => path.split("/").some((part) => junk.has(part));

const isFolder = (entry: FileSystemEntry): entry is FileSystemDirectoryEntry => entry.isDirectory;
const isFile = (entry: FileSystemEntry): entry is FileSystemFileEntry => entry.isFile;

// A folder hands back its entries in batches, and an empty batch means it is done.
async function children(folder: FileSystemDirectoryEntry): Promise<FileSystemEntry[]> {
  const reader = folder.createReader();
  const all: FileSystemEntry[] = [];
  for (;;) {
    const batch = await new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject));
    if (batch.length === 0) return all;
    all.push(...batch);
  }
}

async function walk(entry: FileSystemEntry, prefix: string): Promise<UploadFile[]> {
  if (junk.has(entry.name)) return [];
  if (isFile(entry)) {
    const file = await new Promise<File>((resolve, reject) => entry.file(resolve, reject));
    return [{ path: prefix + entry.name, file }];
  }
  if (!isFolder(entry)) return [];
  const nested = await Promise.all((await children(entry)).map((child) => walk(child, `${prefix}${entry.name}/`)));
  return nested.flat();
}

/** Guesses what was dropped: a folder with a SKILL.md is a skill, one Markdown file is instructions. */
function stage(name: string, files: UploadFile[]): Staged {
  const kept = files.filter(({ path }) => !isJunk(path));
  const only = kept.length === 1 ? kept[0] : undefined;
  const base = { files: kept, problem: null };
  if (kept.length === 0) {
    return { ...base, kind: "skill", name, problem: "That drop had no files in it. Drop a folder or one or more files." };
  }
  if (kept.some(({ path }) => path === "SKILL.md")) return { ...base, kind: "skill", name };
  if (only?.path.endsWith(".md")) return { ...base, kind: "instructions", name: only.path };
  return { ...base, kind: "skill", name };
}

/** Strips the shared top folder from paths, and uses it as the name. */
function fromPicker(picked: FileList): Staged {
  const files = [...picked];
  const top = files[0]?.webkitRelativePath.split("/")[0];
  // Loose files don't say what the item is called. One Markdown file is named by stage.
  if (!top) return stage("", files.map((file) => ({ path: file.name, file })));
  return stage(top, files.map((file) => ({ path: file.webkitRelativePath.slice(top.length + 1), file })));
}

async function fromDrop(entries: FileSystemEntry[]): Promise<Staged> {
  const [first] = entries;
  if (entries.length === 1 && first && isFolder(first)) {
    const nested = await Promise.all((await children(first)).map((child) => walk(child, "")));
    return stage(first.name, nested.flat());
  }
  const files = (await Promise.all(entries.map((entry) => walk(entry, "")))).flat();
  return stage("", files);
}

export function Import() {
  return (
    <Section
      id="import"
      icon={UploadIcon}
      title="Import"
      intro="Add a skill, an instructions file or a subagent. It waits in Changes like any edit. A skill from a link waits for you in auto mode too."
    >
      <div className="grid gap-x-8 gap-y-6 p-4 sm:p-5 lg:grid-cols-2">
        <FromFiles />
        <FromLink />
      </div>
    </Section>
  );
}

function FromFiles() {
  const { act, busy, overview } = useHangar();
  const [staged, setStaged] = useState<Staged | null>(null);
  const [over, setOver] = useState(false);

  const onDrop = (event: DragEvent) => {
    event.preventDefault();
    setOver(false);
    // Entries must be taken before the first await, while the drop event is still live.
    const entries = [...event.dataTransfer.items].flatMap((item) => item.webkitGetAsEntry() ?? []);
    void fromDrop(entries).then(setStaged, () =>
      setStaged({ kind: "skill", name: "", files: [], problem: "The browser could not read that drop. Use the buttons to choose the folder or files." }),
    );
  };

  const add = (upload: Staged) =>
    act(
      (api) => api.importFiles({ kind: upload.kind, name: upload.name.trim(), files: upload.files }),
      (after) => afterImport({ kind: upload.kind, name: upload.name.trim() }, overview, after),
    ).then((added) => added && setStaged(null));

  if (staged && !staged.problem) {
    const shown = staged.files.slice(0, 5).map(({ path }) => path);
    const rest = staged.files.length - shown.length;
    const hint = kinds.find(({ kind }) => kind === staged.kind)?.nameHint;
    return (
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          void add(staged);
        }}
      >
        <p className="[overflow-wrap:anywhere]">
          {plural(staged.files.length, "file")} ready: {list(rest > 0 ? [...shown, `${rest} more`] : shown)}.
        </p>
        <fieldset>
          <legend className="text-xs font-medium text-muted">What this is</legend>
          <div className="mt-1 flex flex-wrap gap-x-6">
            {kinds.map(({ kind, label }) => (
              <label key={kind} className="flex min-h-9 items-center gap-2">
                <input
                  type="radio"
                  name="kind"
                  checked={staged.kind === kind}
                  onChange={() => setStaged({ ...staged, kind })}
                  className="size-4 accent-accent"
                />
                {label}
              </label>
            ))}
          </div>
        </fieldset>
        <label className="flex flex-col gap-1">
          <span className="text-xs font-medium text-muted">Name in the library</span>
          <input
            required
            value={staged.name}
            onChange={(event) => setStaged({ ...staged, name: event.target.value })}
            className={cx(fieldLook, "max-w-[24rem]")}
          />
          <span className="text-xs text-faint">{hint}</span>
        </label>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" look="primary" icon={Plus} disabled={busy || !staged.name.trim()}>
            Import
          </Button>
          <Button onClick={() => setStaged(null)}>Choose something else</Button>
        </div>
      </form>
    );
  }

  return (
    <div
      onDragOver={(event) => {
        event.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={onDrop}
      className={cx(
        "flex flex-col items-center rounded-xl border-[1.5px] border-dashed border-line-strong px-5 py-7 text-center transition-[background-color,border-color] duration-200",
        over && "border-accent bg-accent-wash",
      )}
    >
      <span
        aria-hidden="true"
        className={cx(
          "mb-3 grid size-10 place-items-center rounded-xl border border-line bg-raised text-muted shadow-(--shadow-card) transition-transform duration-200",
          over && "-translate-y-1 text-accent",
        )}
      >
        <FolderUp className="size-5" strokeWidth={1.75} />
      </span>
      <p className="font-medium">Drop a skill's folder here</p>
      <p className="mt-0.5 text-sm text-muted">An instructions file or a subagent's Markdown file works too.</p>
      {staged?.problem && <p className="mt-3 text-sm text-bad">{staged.problem}</p>}
      <div className="mt-4 flex flex-wrap justify-center gap-2">
        <PickButton label="Choose a folder" folder onPick={(files) => setStaged(fromPicker(files))} />
        <PickButton label="Choose files" onPick={(files) => setStaged(fromPicker(files))} />
      </div>
    </div>
  );
}

/** A file input dressed as a button. The input stays in the page so the keyboard reaches it. */
function PickButton({ label, folder = false, onPick }: { label: string; folder?: boolean; onPick: (files: FileList) => void }) {
  return (
    <label className="inline-flex h-9 items-center gap-2 rounded-md border border-line-strong bg-raised px-3.5 font-medium shadow-(--shadow-card) transition-colors hover:bg-hover has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-accent max-sm:h-10">
      <FolderOpen aria-hidden="true" className="size-4" />
      {label}
      <input
        type="file"
        multiple
        className="sr-only"
        // React has no prop for picking a folder, so the attribute is set on the element.
        ref={(input) => {
          if (folder) input?.setAttribute("webkitdirectory", "");
        }}
        onChange={(event) => {
          if (event.target.files?.length) onPick(event.target.files);
          event.target.value = "";
        }}
      />
    </label>
  );
}

function FromLink() {
  const { act, busy, overview } = useHangar();
  const [url, setUrl] = useState("");
  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        void act(
          (api) => api.importLink(url.trim()),
          (after) => (
            <>
              Imported. The skill waits in {changesLink(overview, after)}.
            </>
          ),
        ).then((imported) => imported && setUrl(""));
      }}
    >
      <label className="flex flex-col gap-1">
        <span className="flex items-center gap-2 font-medium">
          <Link2 aria-hidden="true" className="size-4 text-faint" />
          Or paste a link to a skill in a git repository
        </span>
        <span className="text-sm text-muted">Copied once, at its current commit. It never updates on its own.</span>
        <input
          // Not type="url": a browser refuses an address like git@host:owner/repo.git.
          type="text"
          inputMode="url"
          autoCapitalize="off"
          spellCheck={false}
          required
          value={url}
          onChange={(event) => setUrl(event.target.value)}
          placeholder="https://github.com/owner/repo/tree/main/skills/name"
          className={cx(fieldLook, "mt-2")}
        />
      </label>
      <Button type="submit" icon={Link2} disabled={busy || !url.trim()} className="self-start">
        Import skill
      </Button>
    </form>
  );
}
