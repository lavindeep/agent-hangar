import { Search, SlidersHorizontal } from "lucide-react";
import { memo, useMemo, useState } from "react";
import { Page } from "../components/Page";
import { kindIcons } from "../components/icons";
import { cx, fieldLook } from "../components/ui";
import { href, moveOn, useHangar } from "../lib/hangar";
import { list, plural, type Index } from "../lib/words";
import { FileViewer } from "./library/FileViewer";
import { Import } from "./library/Import";
import { Instructions } from "./library/Instructions";
import { categories, fileLink, inlineLink, kinds, libraryItems, placement, readers, sharingLimit, switchLook, type Item } from "./library/parts";

const filters = { all: "All", ...categories };
type Filter = keyof typeof filters;
const columns = "sm:grid sm:grid-cols-[minmax(9rem,32%)_minmax(0,1fr)_auto] sm:gap-x-4 sm:px-1.5";
const skillColumns = "sm:grid-cols-[minmax(9rem,32%)_minmax(8rem,24%)_minmax(0,1fr)]!";
const detailLabels = {
  instructions: "Shared with",
  skill: "Description",
  agent: "Shared with",
  settings: "Applies to",
};

export function Library({ viewing }: { viewing: string | null }) {
  const { overview: { library, changes } } = useHangar();
  const [query, setQuery] = useState("");
  const [chosen, setFilter] = useState<Filter>("all");
  const filter = viewing === "settings" ? "settings" : chosen;
  const choose = (kind: Filter) => {
    if (viewing === "settings") moveOn(href("library"));
    setFilter(kind);
  };
  const items = useMemo(() => libraryItems(library), [library]);
  if (viewing === "add") return <Import />;
  if (viewing === "rules") return <Instructions />;
  if (viewing && viewing !== "settings") return <FileViewer key={viewing} path={viewing} item={items.find((item) => item.path === viewing)} />;

  const match = query.trim().toLowerCase();
  const results = items.filter((item) =>
    (filter === "all" || filter === item.kind) &&
    (!match || [item.name, item.description, item.path].some((text) => text.toLowerCase().includes(match))),
  );
  const byKind = Map.groupBy(results, (item) => item.kind);
  const waiting = changes.filter((change) => change.origin === "found" && !change.inLibrary && !change.request);
  return (
    <Page tab="library" add="Add" intro={!items.length && "Share skills and instructions across your machines."}>
      <div className="flex items-center gap-2">
        <label className="relative min-w-0 flex-1">
          <Search aria-hidden="true" className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
          <input
            type="search" aria-label="Search library" placeholder="Search"
            value={query} onChange={(event) => setQuery(event.target.value)}
            className={cx(fieldLook, "h-11! w-full pl-9! sm:h-10!")}
          />
        </label>
        <select
          aria-label="Filter by type" value={filter}
          onChange={(event) => choose(event.target.value as Filter)}
          className={cx(fieldLook, "h-11! max-w-[48%]! px-2! sm:hidden")}
        >
          {Object.entries(filters).map(([kind, name]) => <option key={kind} value={kind}>{kind === "all" ? "All types" : name}</option>)}
        </select>
      </div>
      <div role="group" aria-label="Filter by type" className="mt-3 hidden flex-wrap gap-1 sm:flex">
        {(["all", ...kinds] as const).map((kind) => (
          <button
            key={kind} aria-pressed={filter === kind} onClick={() => choose(kind)}
            className={switchLook}
          >
            {filters[kind]}
          </button>
        ))}
      </div>
      <p className="sr-only" role="status">{plural(results.length, "result")}</p>
      {kinds.map((kind) => {
        const group = byKind.get(kind);
        if (!group) return null;
        const Icon = kindIcons[kind];
        return (
          <section key={kind} className="mt-5" aria-label={categories[kind]}>
            <div className={cx(columns, kind === "skill" && skillColumns, "flex min-h-11 flex-wrap items-center justify-between gap-x-2")}>
              <h2 className="flex items-center gap-2 font-semibold whitespace-nowrap">
                <Icon aria-hidden="true" className="size-4 shrink-0 text-muted" />
                {categories[kind]} <span className="text-sm font-normal text-faint">{group.length}</span>
              </h2>
              <span className={cx("text-sm text-muted", kind !== "agent" && "max-sm:hidden", kind === "skill" && "sm:order-last")}>{detailLabels[kind]}</span>
              {kind === "skill" && <span className="text-sm text-muted max-sm:hidden">Shared with</span>}
              {kind === "instructions" && (
                <a href={href("library", "rules")} className={cx(fileLink, "gap-1.5 text-sm underline underline-offset-4")}>
                  <SlidersHorizontal aria-hidden="true" className="size-3.5 max-[375px]:hidden" /> Who reads what
                </a>
              )}
            </div>
            <ul className="border-t border-line">
              {group.map((item) => <LibraryRow key={item.path} item={item} />)}
            </ul>
          </section>
        );
      })}
      {!results.length && (
        <div className="mt-8 max-w-[60ch] space-y-2">
          <h2 className="text-lg font-semibold">
            {match ? "No matching files" : filter === "all" ? "Your library is empty" : `No ${filters[filter].toLowerCase()} yet`}
          </h2>
          {match ? (
            <button className={fileLink} onClick={() => { choose("all"); setQuery(""); }}>Clear search and filters</button>
          ) : filter === "settings" ? (
            <p>In your library folder, create <code>settings/claude.json</code> or <code>settings/codex.toml</code> with just the keys to share. Find the folder in <a className={inlineLink} href={href("settings")}>Settings</a>. Review the file in Changes.</p>
          ) : waiting.length ? (
            <p>Hangar found files on your machines. <a href={href("changes")} className={inlineLink}>Choose which ones to share</a>.</p>
          ) : (
            <p>Use Add to bring in a Markdown file, a skill folder or a skill from a link.</p>
          )}
        </div>
      )}
    </Page>
  );
}

function instructionReaders(ids: string[], index: Index) {
  if (!ids.length || ids.length === index.targets.size) return readers(ids, index);
  const names = [];
  for (const [machine, group] of Map.groupBy(ids, (id) => index.targets.get(id)?.machine)) {
    if (!machine || group.length !== machine.targets.length) return readers(ids, index);
    names.push(machine.name);
  }
  return `Every tool on ${list(names)}`;
}

const LibraryRow = memo(function LibraryRow({ item }: { item: Item }) {
  const index = useHangar();
  const placed = item.kind === "skill" || item.kind === "agent" ? item : null;
  const missing = placed && placement(placed, index).missing;
  const description = item.kind === "agent" ? sharingLimit(item, index) || "Claude Code on every machine"
    : item.kind === "instructions" ? item.isDefault ? "All tools without a rule" : instructionReaders(item.usedBy, index)
    : item.description;
  const limit = item.kind === "skill" ? sharingLimit(item, index) : "";
  return (
    <li>
      <a
        href={href("library", item.path)}
        className={cx(columns, item.kind === "skill" && skillColumns, "grid min-h-11 items-center gap-y-0.5 py-2 hover:bg-hover max-sm:border-b max-sm:border-line sm:py-1.5")}
      >
        <span data-link-name title={item.name} className="font-medium sm:truncate">{item.name}</span>
        <span className={cx("text-sm text-muted", item.kind === "skill" ? "max-sm:truncate sm:order-last sm:line-clamp-2" : "line-clamp-2", !description && "max-sm:hidden")} title={description}>{description}</span>
        {(item.kind === "skill" || !!missing?.length) && (
          <span className={cx("text-sm text-muted", item.kind !== "skill" && "sm:max-w-64 sm:text-right", !limit && !missing?.length && "max-sm:hidden")}>
            {item.kind === "skill" && !limit && <span>Everywhere</span>}
            {limit && <span title={limit} className="line-clamp-2 text-fg">{limit}</span>}
            {!!missing?.length && <span>{plural(missing.length, "tool")} without the library copy</span>}
          </span>
        )}
      </a>
    </li>
  );
});
