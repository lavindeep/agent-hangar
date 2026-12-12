import { ChevronRight, Link2, RotateCw } from "lucide-react";
import { useState } from "react";
import { Command } from "../../components/Command";
import { Page } from "../../components/Page";
import { Button } from "../../components/ui";
import { href, useHangar, useLoaded } from "../../lib/hangar";
import { bytes, isRemoval, kindNames, machineName, toolNames } from "../../lib/words";
import { Placement } from "./Placements";
import { ReadingView } from "./ReadingView";
import { fileLink, inlineLink, readers, switchLook, type Item } from "./parts";

/** Reload the open file when the library advances, even if its name stays the same. */
export function FileViewer({ path, item }: { path: string; item?: Item }) {
  const hangar = useHangar();
  const { api, overview } = hangar;
  const [source, setSource] = useState(false);
  const file = useLoaded(`${overview.head}:${path}`, () => api.libraryFile(path));
  const itemPath = item?.kind === "skill" ? `skills/${item.name}` : path;
  const pending = overview.changes.filter((change) => change.item === itemPath && !change.request);
  const localEdit = pending.find((change) => change.machine === overview.self && change.origin === "edit");
  const deleted = !!localEdit && isRemoval(localEdit);
  const markdown = path.endsWith(".md") && file.status === "ready" && !file.value.binary && !!file.value.content;
  const description = item?.kind === "skill" ? item.description : null;
  const machine = hangar.machines.get(overview.self)?.name ?? "the machine running Hangar";
  const automatic = overview.mode === "auto" && item?.kind !== "settings";
  return (
    <Page tab="library" title={item?.name ?? path} intro={item && (description || <>{kindNames[item.kind]}{item.kind === "instructions" && ` · ${bytes(item.bytes)}`}</>)}>
      {item && (
        <div className="-mt-3 text-sm sm:-mt-2">
          <p className="mb-1.5 font-medium">
            {deleted ? `Deleted on ${machine}.` : automatic
              ? `Edit on ${machine}. Auto can accept edits after 30 seconds.`
              : <>Edit on {machine}, then review in <a className={inlineLink} href={href("changes")}>Changes</a>.</>}
          </p>
          <EditLocation file={path} />
          <div className="mt-1.5 mb-4 max-w-[72ch] space-y-1 text-muted">
            {!deleted && <p>{item.kind === "skill"
              ? <>To remove the skill, delete the <code>{item.name}</code> folder.</>
              : "Delete the file to remove it from the library."}</p>}
            {automatic && <p>Auto can accept deletions. Switch to Review to check changes first.</p>}
            {item.kind === "settings" && <p>Settings already applied stay in each tool.</p>}
            {deleted && !automatic && <p>Review the deletion in <a className={inlineLink} href={href("changes")}>Changes</a>.</p>}
          </div>
        </div>
      )}
      {(item?.kind === "skill" || item?.kind === "agent") && <Placement item={item} />}
      {item?.kind === "instructions" && (
        <div className="flex flex-wrap items-center justify-between gap-x-4 border-y border-line py-3">
          <div><h2 className="font-semibold">Shared with</h2>
            <p className="text-muted">{readers(item.usedBy, hangar)}</p>
          </div>
          <a href={href("library", "rules")} className={fileLink}>Who reads what<ChevronRight className="ml-1 size-4" aria-hidden="true" /></a>
        </div>
      )}
      {item?.kind === "settings" && <p>Applies to {toolNames[item.tool]}. Other settings stay local.</p>}
      {item?.kind === "skill" && item.source && (
        <p className="mt-3 flex items-start gap-2 text-sm text-muted">
          <Link2 aria-hidden="true" className="mt-1 size-4 shrink-0" />
          <span>Imported from {item.source.url} at <code>{item.source.commit}</code>. This copy won't update from the source.</span>
        </p>
      )}
      {pending.length > 0 && (
        <div className="mt-1 flex flex-wrap items-center gap-x-4 text-sm">
          {pending.map((change) => (
            <a key={change.id} className={fileLink} href={href("changes", change.id)}>
              Review {isRemoval(change) ? "pending deletion" : change.origin === "found" ? "local copy" : "pending edit"} on {machineName(change.machine, hangar)}
              <ChevronRight className="ml-1 size-4 shrink-0" aria-hidden="true" />
            </a>
          ))}
        </div>
      )}
      <section className="sm:mt-2">
        <div className="mb-1 flex min-h-11 items-center justify-between gap-x-3 sm:mb-2 lg:min-h-9">
          <h2 className="text-sm font-medium">Library copy</h2>
          {markdown && (
            <div role="group" aria-label="File view" className="flex shrink-0 gap-1 whitespace-nowrap">
              <button className={switchLook} aria-pressed={!source} onClick={() => setSource(false)}>Read</button>
              <button className={switchLook} aria-pressed={source} onClick={() => setSource(true)}>Source</button>
            </div>
          )}
        </div>
        {file.status === "loading" && (
          <div aria-busy="true" className="space-y-3">
            <span className="sr-only">Loading the file.</span>
            <div className="skeleton h-3 w-1/2 rounded" />
            <div className="skeleton h-3 w-4/5 rounded" />
            <div className="skeleton h-3 w-2/3 rounded" />
          </div>
        )}
        {file.status === "error" && (
          <div className="flex flex-wrap items-center gap-3">
            <p className="min-w-0 flex-1">The file did not load. {file.message}</p>
            <Button size="sm" icon={RotateCw} onClick={file.retry}>Try again</Button>
          </div>
        )}
        {file.status === "ready" && (file.value.binary
          ? <p className="text-muted">This is a binary file, so there is no text to show.</p>
          : markdown && !source ? <ReadingView content={file.value.content} />
          : <pre className="rounded-lg bg-bg p-4 font-mono text-sm leading-relaxed whitespace-pre-wrap">{file.value.content || "Empty file"}</pre>
        )}
      </section>
    </Page>
  );
}

function EditLocation({ file }: { file: string }) {
  const { api, machines, overview } = useHangar();
  const result = useLoaded(overview.self, api.dashboard);
  const host = machines.get(overview.self);
  if (result.status === "loading") return (
    <div role="status" className="rounded-lg border border-line px-3.5 py-1">
      <span className="sr-only">Finding the path…</span>
      <div className="flex h-11 items-center max-[360px]:h-15 lg:h-8">
        <span className="skeleton h-3 w-3/4 max-w-md rounded" />
      </div>
    </div>
  );
  if (result.status === "error") return (
    <div className="flex flex-wrap items-center gap-x-2">
      <code>{file}</code>
      <a href={href("settings")} className={inlineLink}>Find the library folder in Settings</a>
    </div>
  );
  const path = `${result.value.libraryDir}/${file}`;
  return <Command path text={host?.os === "windows" ? path.replaceAll("/", "\\") : path} />;
}
