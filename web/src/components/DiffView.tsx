import { ChevronRight, RotateCw } from "lucide-react";
import { useMemo } from "react";
import type { Diff, DiffFile } from "../api/types";
import type { Loaded } from "../lib/hangar";
import { Button, cx } from "./ui";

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

const signs = { add: "+", del: "−", context: "" };
const number = "w-[3ch] select-none px-1 text-right align-top whitespace-nowrap text-faint tabular-nums sm:w-[4.5ch] sm:px-2";

function FileDiff({ file }: { file: DiffFile }) {
  const lines = useMemo(() => parsePatch(file.patch), [file.patch]);
  const added = lines.filter((line) => line.kind === "add").length;
  const removed = lines.filter((line) => line.kind === "del").length;
  const slash = file.path.lastIndexOf("/");
  return (
    <details open className="group/file">
      <summary className="flex min-h-11 flex-wrap items-baseline gap-x-2 gap-y-1 py-2 -outline-offset-2 hover:bg-hover">
        <ChevronRight
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0 self-start text-faint group-open/file:rotate-90"
        />
        <span className="min-w-0 flex-[1_1_10ch] font-mono text-caption [overflow-wrap:anywhere]">
          {slash >= 0 && (
            <span className="text-faint">{file.path.slice(0, slash + 1)}<wbr /></span>
          )}
          <span className="font-medium">{file.path.slice(slash + 1)}</span>
        </span>
        {file.status !== "modified" && (
          <span className="text-xs text-muted">{file.status === "added" ? "New" : "Deleted"}</span>
        )}
        {file.mode && <span className="text-xs text-warn max-sm:order-last">{file.mode === "+x" ? "Becomes executable" : "Stops being executable"}</span>}
        {(added > 0 || removed > 0) && (
          <span className="ml-auto flex shrink-0 items-center gap-2 font-mono text-xs whitespace-nowrap tabular-nums">
            {added > 0 && <span className="text-add">+{added}</span>}
            {removed > 0 && <span className="text-del">−{removed}</span>}
          </span>
        )}
      </summary>
      {file.binary ? (
        <p className="py-2 pl-6 text-sm text-muted">This is a binary file, so there is no text to compare.</p>
      ) : lines.length === 0 ? (
        <p className="py-2 pl-6 text-sm text-muted">{file.mode ? "Only the file permissions changed." : "The file is empty."}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse font-mono text-caption leading-[1.6]">
            <tbody>
              {lines.map((line, index) =>
                line.kind === "hunk" ? (line.section || line.start > 1 || file.status === "modified") && (
                  <tr key={index} className="text-faint">
                    <td colSpan={4} className="bg-bg px-2 py-1 text-xs [overflow-wrap:anywhere]">
                      {line.section || <span className="font-sans">Line {line.start}</span>}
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
                    <td className={cx(number, "max-sm:hidden")}>{"old" in line && line.old}</td>
                    <td className={number}>{"new" in line ? line.new : <span className="text-del sm:hidden">{line.old}</span>}</td>
                    <td
                      className={cx(
                        "w-[2ch] select-none text-center align-top sm:w-[2.5ch]",
                        line.kind === "add" && "text-add",
                        line.kind === "del" && "text-del",
                      )}
                    >
                      {signs[line.kind]}
                    </td>
                    <td className="py-px pr-1 whitespace-pre-wrap [overflow-wrap:anywhere] sm:pr-4">{line.text || " "}</td>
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
      <div aria-busy="true" className="overflow-hidden">
        <span className="sr-only">Loading the diff.</span>
        <div className="flex h-11 items-center"><div className="skeleton h-3 w-1/3 rounded" /></div>
        <div aria-hidden="true" className="space-y-2.5 py-2">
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
