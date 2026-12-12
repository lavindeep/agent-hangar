import { FileText, FolderOpen, Link2 } from "lucide-react";
import { useState, type DragEvent } from "react";
import type { Upload } from "../../api/client";
import type { Overview } from "../../api/types";
import { Button, cx, fieldLook } from "../../components/ui";
import { currentRoute, href, noteFollow, useHangar } from "../../lib/hangar";
import { list, plural } from "../../lib/words";
import { Page } from "../../components/Page";
import { formActions, revealForm, switchLook } from "./parts";

type UploadFile = Upload["files"][number];

interface Staged extends Upload {
  looseFile?: string;
  /** A plain sentence when the dropped files can't be imported as they are. */
  problem: string | null;
}

const bare = (name: string) => name.replace(/\.md$/, "");

// An import can bring in other new files. Only link to the exact item on this machine.
function afterImport(after: Overview, kind: Upload["kind"], name: string) {
  const path = kind === "skill" ? `skills/${name}`
    : kind === "agent" ? `agents/${bare(name)}.md` : `instructions/${bare(name)}.md`;
  const made = after.changes.find((change) =>
    change.machine === after.self && change.origin === "edit" && change.item === path,
  );
  const route = currentRoute();
  if (made && route.tab === "library" && route.item === "add") {
    noteFollow();
    location.hash = href("changes", made.id);
    return { quiet: `Imported ${name}. Opening Changes.` };
  }
  return <>Imported {name}. <a href={href("changes", made?.id)} className="underline underline-offset-4">Open Changes</a></>;
}

const kinds: { kind: Upload["kind"]; label: string; nameHint: string }[] = [
  { kind: "skill", label: "A skill", nameHint: "Use the skill folder name. Accepted skills go to all tools by default." },
  { kind: "instructions", label: "An instructions file", nameHint: `After accepting, choose who reads it in Library.` },
  { kind: "agent", label: "A subagent", nameHint: "Leave off .md." },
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
const isJunk = (path: string) => path.toLowerCase() === ".hangar-source.json" ||
  path.split("/").some((part) => junk.has(part) || /^\.git(ignore)?$/i.test(part) || /[. ]$/.test(part));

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
  if (isJunk(prefix + entry.name)) return [];
  if (isFile(entry)) {
    const file = await new Promise<File>((resolve, reject) => entry.file(resolve, reject));
    return [{ path: prefix + entry.name, file }];
  }
  if (!isFolder(entry)) return [];
  const nested = await Promise.all((await children(entry)).map((child) => walk(child, `${prefix}${entry.name}/`)));
  return nested.flat();
}

/** Only a loose Markdown file can change type. SKILL.md defaults to a skill. */
function stage(name: string, files: UploadFile[]): Staged {
  const kept = files.filter(({ path }) => !isJunk(path));
  const only = kept.length === 1 ? kept[0] : undefined;
  const base = { files: kept, problem: null };
  if (kept.length === 0) {
    return { ...base, kind: "skill", name, problem: "No files to import. Choose a Markdown file or a skill folder." };
  }
  if (!name && only?.path.endsWith(".md")) {
    const skill = only.path === "SKILL.md";
    return { ...base, looseFile: only.path, kind: skill ? "skill" : "instructions", name: skill ? "" : only.path };
  }
  if (kept.some(({ path }) => path === "SKILL.md")) return { ...base, kind: "skill", name };
  return { ...base, kind: "skill", name, problem: "A skill needs SKILL.md at the top of its folder. Choose the folder that contains it, or a single Markdown file for instructions or a subagent." };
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
  const { overview, busy } = useHangar();
  const [link, setLink] = useState(false);
  return (
    <Page tab="library" title="Add to library" intro={
      link && overview.mode === "auto" ? "Linked skills need review even in Auto."
        : overview.mode === "auto"
          ? "Auto can accept uploads that pass checks after 30 seconds without edits."
          : "Review new files in Changes before sharing them."
    }>
      <div role="group" aria-label="Import from" className="flex gap-1">
        {[false, true].map((fromLink) => (
          <button
            key={String(fromLink)} className={switchLook} disabled={busy}
            aria-pressed={link === fromLink} onClick={() => setLink(fromLink)}
          >
            {fromLink ? "Skill from a link" : "File or folder"}
          </button>
        ))}
      </div>
      <div className="mt-4" hidden={link}><FromFiles /></div>
      <div ref={link ? revealForm : undefined} className="mt-4" hidden={!link}><FromLink /></div>
    </Page>
  );
}

function FromFiles() {
  const { act, busy, offline, overview } = useHangar();
  const [staged, setStaged] = useState<Staged | null>(null);
  const [over, setOver] = useState(false);

  const onDrop = (event: DragEvent) => {
    event.preventDefault();
    setOver(false);
    // Entries must be taken before the first await, while the drop event is still live.
    const entries = [...event.dataTransfer.items].flatMap((item) => item.webkitGetAsEntry() ?? []);
    void fromDrop(entries).then(setStaged, () =>
      setStaged({ kind: "skill", name: "", files: [], problem: "The browser could not read that drop. Choose a Markdown file or a skill folder instead." }),
    );
  };

  const add = (upload: Staged) =>
    act(
      (api) => api.importFiles({ kind: upload.kind, name: upload.name.trim(), files: upload.files }),
      (after) => afterImport(after, upload.kind, upload.kind === "skill" ? bare(upload.name.trim()) : upload.name.trim()),
    ).then((added) => added && setStaged(null));

  if (staged && !staged.problem) {
    const shown = staged.files.slice(0, 5).map(({ path }) => path);
    const rest = staged.files.length - shown.length;
    const { looseFile } = staged;
    const hint = kinds.find(({ kind }) => kind === staged.kind)?.nameHint;
    return (
      <form
        ref={revealForm} className="max-w-2xl space-y-3"
        onSubmit={(event) => {
          event.preventDefault();
          void add(staged);
        }}
      >
        <div className="rounded-lg bg-bg px-3 py-2">
          <p className="font-medium">{looseFile ? "Markdown file" : `Skill with ${plural(staged.files.length, "file")}`}</p>
          <p className="text-sm text-muted">{list(rest > 0 ? [...shown, `${rest} more`] : shown)}</p>
        </div>
        {looseFile && <fieldset disabled={busy}>
          <legend className="text-sm font-medium">What are you adding?</legend>
          <div className="mt-1 flex flex-wrap gap-x-6">
            {kinds.filter(({ kind }) => kind !== "skill" || looseFile === "SKILL.md").map(({ kind, label }) => (
              <label key={kind} className="flex min-h-11 items-center gap-2">
                <input
                  type="radio"
                  name="kind"
                  checked={staged.kind === kind}
                  onChange={() => {
                    const name = bare(staged.name || looseFile);
                    setStaged({ ...staged, kind, name: kind === "instructions" ? name + ".md" : name });
                  }}
                  className="size-4 accent-fg"
                />
                {label}
              </label>
            ))}
          </div>
        </fieldset>}
        <label className="flex flex-col gap-1">
          <span className="text-sm font-medium">Name in the library</span>
          <input
            required disabled={busy}
            value={staged.name}
            onChange={(event) => setStaged({ ...staged, name: event.target.value })}
            className={cx(fieldLook, "max-w-[24rem] scroll-mb-20")}
          />
          <span className="text-sm text-muted">{hint}</span>
        </label>
        <div data-action-bar className={cx(formActions, "bg-panel max-sm:[&_button]:px-2!")}>
          <Button disabled={busy} onClick={() => setStaged(null)}>Cancel</Button>
          <Button type="submit" look="primary" disabled={busy || offline || !staged.name.trim()}>
            {overview.mode === "auto" ? "Add" : "Send to Changes"}
          </Button>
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
      onDragLeave={(event) => {
        if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) setOver(false);
      }}
      onDrop={onDrop}
      className={cx(
        "max-w-2xl divide-y divide-line border-y border-line",
        over && "bg-selected",
      )}
    >
      {staged?.problem && <p role="alert" className="py-3 text-sm text-bad">{staged.problem}</p>}
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-4">
        <div>
          <h2 className="font-medium">Skill</h2>
          <p className="text-sm text-muted">Folder containing SKILL.md</p>
        </div>
        <PickButton label="Choose folder" folder onPick={(files) => setStaged(fromPicker(files))} />
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-4">
        <div>
          <h2 className="font-medium">Instructions or a Claude Code subagent</h2>
          <p className="text-sm text-muted">One Markdown file</p>
        </div>
        <PickButton label="Choose file" onPick={(files) => setStaged(fromPicker(files))} />
      </div>
      <p className="py-3 text-sm text-muted max-sm:hidden">{over ? "Drop here" : "Or drop a folder or file here."}</p>
    </div>
  );
}

/** A file input dressed as a button. The input stays in the page so the keyboard reaches it. */
function PickButton({ label, folder = false, onPick }: { label: string; folder?: boolean; onPick: (files: FileList) => void }) {
  const Icon = folder ? FolderOpen : FileText;
  return (
    <label className="inline-flex h-9 min-w-32 items-center justify-center gap-2 rounded-md border border-line-strong bg-raised px-3.5 font-medium max-lg:min-h-11 max-sm:gap-1.5 max-sm:px-2 max-sm:text-sm shadow-(--shadow-card) transition-colors hover:bg-hover has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-accent">
      <Icon aria-hidden="true" className="size-4" />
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
  const { act, busy, offline } = useHangar();
  const [url, setUrl] = useState("");
  return (
    <form
      className="flex max-w-2xl flex-col gap-2"
      onSubmit={(event) => {
        event.preventDefault();
        void act(
          (api) => api.importLink(url.trim()),
          (after) => afterImport(after, "skill", after.importedSkill),
        ).then((imported) => imported && setUrl(""));
      }}
    >
      <label className="flex flex-col gap-1">
        <span className="flex items-center gap-2 font-medium">
          <Link2 aria-hidden="true" className="size-4 text-faint" />
          Skill folder URL
        </span>
        <span className="text-sm text-muted">Use a GitHub or GitLab link, or a Git address with <code>#skills/name</code>. The copy won't update from the source.</span>
        <input
          // Not type="url": a browser refuses an address like git@host:owner/repo.git.
          type="text"
          inputMode="url"
          autoCapitalize="off"
          spellCheck={false}
          required disabled={busy}
          value={url}
          onChange={(event) => setUrl(event.target.value)}
          placeholder="https://github.com/owner/repo/tree/main/skills/name"
          className={cx(fieldLook, "mt-2 scroll-mb-20")}
        />
      </label>
      <div data-action-bar className={cx(formActions, "bg-panel max-sm:[&_button]:px-2!")}>
        <Button type="submit" look="primary" disabled={busy || offline || !url.trim()}>Send to Changes</Button>
      </div>
    </form>
  );
}
