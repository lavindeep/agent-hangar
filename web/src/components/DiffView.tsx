import { useMemo } from "react";
import type { Diff, DiffFile, FileStatus } from "../api/types";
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
export function parsePatch(patch: string): Line[] {
  const raw = patch.split("\n");
  if (raw.at(-1) === "") raw.pop();
  let oldNo = 0;
  let newNo = 0;
  return raw.map((line): Line => {
    const header = hunkHeader.exec(line);
    if (header) {
      oldNo = Number(header[1]);
      newNo = Number(header[2]);
      return { kind: "hunk", start: newNo, section: header[3] ?? "" };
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

const statusWords: Record<FileStatus, string> = {
  added: "New file",
  modified: "Changed",
  deleted: "Deleted",
};

const signs = { add: "+", del: "−", context: "" };
const number = "w-[4ch] select-none px-1.5 text-right align-top text-soft/80 tabular-nums";

function FileDiff({ file }: { file: DiffFile }) {
  const lines = useMemo(() => parsePatch(file.patch), [file.patch]);
  const added = lines.filter((line) => line.kind === "add").length;
  const removed = lines.filter((line) => line.kind === "del").length;
  return (
    <details open className="group overflow-hidden rounded-md border border-line">
      <summary className="flex flex-wrap items-baseline gap-x-4 gap-y-0.5 bg-paper px-3 py-2 -outline-offset-2 group-open:border-b group-open:border-line">
        <span className="font-mono text-sm font-bold [overflow-wrap:anywhere]">{file.path}</span>
        <span className="text-sm text-soft">{statusWords[file.status]}</span>
        {!file.binary && (
          <span className="ml-auto font-mono text-sm">
            <span className="text-add">+{added}</span> <span className="text-del">−{removed}</span>
          </span>
        )}
      </summary>
      {file.binary ? (
        <p className="px-3 py-3 text-soft">This is a binary file, so there is no text to compare.</p>
      ) : lines.length === 0 ? (
        <p className="px-3 py-3 text-soft">The file is empty.</p>
      ) : (
        <table className="w-full border-collapse font-mono text-sm leading-[1.55]">
          <tbody>
            {lines.map((line, index) =>
              line.kind === "hunk" ? (
                <tr key={index} className="bg-paper text-soft">
                  <td colSpan={4} className="px-3 py-1 font-sans">
                    Line {line.start}
                    {line.section && <span className="ml-3 font-mono">{line.section}</span>}
                  </td>
                </tr>
              ) : line.kind === "note" ? (
                <tr key={index} className="text-soft">
                  <td colSpan={4} className="px-3 py-0.5 font-sans">
                    {line.text}
                  </td>
                </tr>
              ) : (
                <tr
                  key={index}
                  className={cx(
                    line.kind === "add" && "bg-add-wash",
                    line.kind === "del" && "bg-del-wash",
                  )}
                >
                  <td className={cx(number, "max-sm:hidden")}>{"old" in line && line.old}</td>
                  <td className={number}>{"new" in line && line.new}</td>
                  <td
                    className={cx(
                      "w-[2ch] select-none text-center align-top font-bold",
                      line.kind === "add" && "text-add",
                      line.kind === "del" && "text-del",
                    )}
                  >
                    {signs[line.kind]}
                  </td>
                  <td className="py-px pr-3 whitespace-pre-wrap [overflow-wrap:anywhere]">
                    {line.text || " "}
                  </td>
                </tr>
              ),
            )}
          </tbody>
        </table>
      )}
    </details>
  );
}

/** A diff with its loading and error states. `empty` says why there are no files. */
export function DiffView({ diff, empty }: { diff: Loaded<Diff>; empty: string }) {
  if (diff.status === "loading") return <p className="text-soft">Loading the diff.</p>;
  if (diff.status === "error") {
    return (
      <div className="space-y-3">
        <p>The diff did not load. {diff.message}</p>
        <Button onClick={diff.retry}>Load the diff again</Button>
      </div>
    );
  }
  if (diff.value.files.length === 0) return <p className="text-soft">{empty}</p>;
  return (
    <div className="space-y-4">
      {diff.value.files.map((file) => (
        <FileDiff key={file.path} file={file} />
      ))}
    </div>
  );
}
