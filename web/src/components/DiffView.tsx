import { ChevronRight, FileText, RotateCw } from "lucide-react";
import { useMemo } from "react";
import type { Diff, DiffFile, FileStatus } from "../api/types";
import type { Loaded } from "../lib/hangar";
import { Button, Chip, cx, type Tone } from "./ui";

type Line =
  | { kind: "hunk"; start: number; section: string }
  | { kind: "note"; text: string }
  | { kind: "context"; old: number; new: number; text: string }
  | { kind: "add"; new: number; text: string }
  | { kind: "del"; old: number; text: string };

const hunkHeader = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$/;

/** Turns unified diff hunks into numbered lines. */
function parsePatch(patch: string): Line[] {
  const raw = patch.split("\n");
  if (raw.at(-1) === "") raw.pop();
  let oldNo = 0;
  let newNo = 0;
  return raw.map((line): Line => {
    const header = hunkHeader.exec(line);
    if (header) {
      oldNo = Number(header[1]);
      newNo = Number(header[2]);
      // A deleted file's hunk ends at new line 0, so it is placed by its old lines.
      return { kind: "hunk", start: newNo || oldNo, section: header[3] ?? "" };
    }
    const text = line.slice(1);
    switch (line.charAt(0)) {
      case "+":
        return { kind: "add", new: newNo++, text };
      case "-":
        return { kind: "del", old: oldNo++, text };
      case "\\":
        return { kind: "note", text: text.trim() };
      default:
        return { kind: "context", old: oldNo++, new: newNo++, text };
    }
  });
}

const statusChips: Record<FileStatus, { label: string; tone: Tone }> = {
  added: { label: "New", tone: "ok" },
  modified: { label: "Changed", tone: "neutral" },
  deleted: { label: "Deleted", tone: "bad" },
};

const signs = { add: "+", del: "−", context: "" };
const number = "w-[4.5ch] select-none px-2 text-right align-top text-faint tabular-nums";

/** Five squares in green and red, in proportion to the lines added and removed. */
function Spread({ added, removed }: { added: number; removed: number }) {
  const total = added + removed;
  const green = total === 0 ? 0 : Math.round((added / total) * 5);
  return (
    <span aria-hidden="true" className="flex gap-px">
      {Array.from({ length: 5 }, (_, index) => (
        <span
          key={index}
          className={cx("size-2 rounded-[2px]", total === 0 ? "bg-hover" : index < green ? "bg-add" : "bg-del")}
        />
      ))}
    </span>
  );
}

function FileDiff({ file }: { file: DiffFile }) {
  const lines = useMemo(() => parsePatch(file.patch), [file.patch]);
  const added = lines.filter((line) => line.kind === "add").length;
  const removed = lines.filter((line) => line.kind === "del").length;
  const slash = file.path.lastIndexOf("/");
  const chip = statusChips[file.status];
  return (
    <details open className="group overflow-hidden rounded-lg border border-line bg-panel shadow-(--shadow-card)">
      <summary className="flex min-h-11 flex-wrap items-center gap-2.5 bg-bg/60 px-3 py-2 -outline-offset-2 transition-colors hover:bg-hover group-open:border-b group-open:border-line">
        <ChevronRight
          aria-hidden="true"
          className="size-4 shrink-0 text-faint transition-transform duration-200 group-open:rotate-90"
        />
        <FileText aria-hidden="true" className="size-4 shrink-0 text-muted" />
        {/* A basis keeps the chips and counts from squeezing the path: they wrap below it, and on a phone they always do. */}
        <span className="min-w-0 grow basis-40 font-mono max-sm:basis-[calc(100%-3.5rem)] text-[0.8125rem] [overflow-wrap:anywhere]">
          {slash >= 0 && <span className="text-faint">{file.path.slice(0, slash + 1)}</span>}
          <span className="font-medium">{file.path.slice(slash + 1)}</span>
        </span>
        <Chip tone={chip.tone}>{chip.label}</Chip>
        {file.mode && <Chip tone="warn">{file.mode === "+x" ? "Becomes executable" : "Stops being executable"}</Chip>}
        {!file.binary && (
          <span className="ml-auto flex shrink-0 items-center gap-2 font-mono text-xs tabular-nums">
            <span className="text-add">+{added}</span>
            <span className="text-del">−{removed}</span>
            <Spread added={added} removed={removed} />
          </span>
        )}
      </summary>
      {file.binary ? (
        <p className="px-4 py-3 text-muted">This is a binary file, so there is no text to compare.</p>
      ) : lines.length === 0 ? (
        <p className="px-4 py-3 text-muted">{file.mode ? "Only whether it can run changed." : "The file is empty."}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse font-mono text-[0.8125rem] leading-[1.6]">
            <tbody>
              {lines.map((line, index) =>
                line.kind === "hunk" ? (
                  <tr key={index} className="bg-accent-wash/60 text-faint">
                    <td colSpan={4} className="px-3 py-1 text-xs">
                      <span className="font-sans">Line {line.start}</span>
                      {line.section && <span className="ml-3 text-muted">{line.section}</span>}
                    </td>
                  </tr>
                ) : line.kind === "note" ? (
                  <tr key={index} className="text-faint">
                    <td colSpan={4} className="px-3 py-0.5 font-sans text-xs">
                      {line.text}
                    </td>
                  </tr>
                ) : (
                  <tr
                    key={index}
                    className={cx(line.kind === "add" && "bg-add-wash", line.kind === "del" && "bg-del-wash")}
                  >
                    <td
                      className={cx(
                        number,
                        "max-sm:hidden",
                        line.kind === "add" && "bg-add-strong/50",
                        line.kind === "del" && "bg-del-strong/50",
                      )}
                    >
                      {"old" in line && line.old}
                    </td>
                    <td
                      className={cx(
                        number,
                        line.kind === "add" && "bg-add-strong/50",
                        line.kind === "del" && "bg-del-strong/50",
                      )}
                    >
                      {/* Phones hide the old-number column, so a removed line shows its old number here. */}
                      {"new" in line ? line.new : <span className="sm:hidden">{line.old}</span>}
                    </td>
                    <td
                      className={cx(
                        "w-[2.5ch] select-none text-center align-top",
                        line.kind === "add" && "text-add",
                        line.kind === "del" && "text-del",
                      )}
                    >
                      {signs[line.kind]}
                    </td>
                    <td className="py-px pr-4 whitespace-pre-wrap [overflow-wrap:anywhere]">{line.text || " "}</td>
                  </tr>
                ),
              )}
            </tbody>
          </table>
        </div>
      )}
    </details>
  );
}

/** A diff with its loading and error states. `empty` says why there are no files. */
export function DiffView({ diff, empty }: { diff: Loaded<Diff>; empty: string }) {
  if (diff.status === "loading") {
    return (
      <div aria-busy="true" className="overflow-hidden rounded-lg border border-line">
        <span className="sr-only">Loading the diff.</span>
        <div className="h-11 border-b border-line bg-bg/60" />
        <div aria-hidden="true" className="space-y-2.5 p-4">
          {[72, 54, 88, 40, 66].map((width) => (
            <div key={width} className="skeleton h-3 rounded" style={{ width: `${width}%` }} />
          ))}
        </div>
      </div>
    );
  }
  if (diff.status === "error") {
    return (
      <div className="flex flex-wrap items-center gap-3 rounded-lg border border-bad/25 bg-bad-wash px-4 py-3">
        <p className="min-w-0 flex-1">The diff did not load. {diff.message}</p>
        <Button size="sm" icon={RotateCw} onClick={diff.retry}>
          Load again
        </Button>
      </div>
    );
  }
  if (diff.value.files.length === 0) return <p className="text-muted">{empty}</p>;
  return (
    <div className="space-y-3">
      {diff.value.files.map((file) => (
        <FileDiff key={file.path} file={file} />
      ))}
    </div>
  );
}
