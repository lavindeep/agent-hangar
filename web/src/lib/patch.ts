import type { DiffFile } from "../api/types";

type Line =
  | { kind: "hunk"; start: number; section: string }
  | { kind: "note"; text: string }
  | { kind: "context"; old: number; new: number; text: string }
  | { kind: "add"; new: number; text: string }
  | { kind: "del"; old: number; text: string };

const hunkHeader = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$/s;

/** Turns unified diff hunks into numbered lines. */
export function* patchLines(patch: string): Generator<Line> {
  const raw = patch.split("\n");
  if (raw.at(-1) === "") raw.pop();
  let oldNo = 0;
  let newNo = 0;
  for (const line of raw) {
    const header = hunkHeader.exec(line);
    if (header) {
      oldNo = Number(header[1]);
      newNo = Number(header[2]);
      // A deleted file's hunk ends at new line 0, so it is placed by its old lines.
      yield { kind: "hunk", start: newNo || oldNo, section: header[3] ?? "" };
      continue;
    }
    const text = line.slice(1);
    switch (line.charAt(0)) {
      case "+":
        yield { kind: "add", new: newNo++, text };
        break;
      case "-":
        yield { kind: "del", old: oldNo++, text };
        break;
      case "\\":
        yield { kind: "note", text: text.trim() };
        break;
      default:
        yield { kind: "context", old: oldNo++, new: newNo++, text };
        break;
    }
  }
}

export const reverseFile = (file: DiffFile): DiffFile => ({
  ...file,
  status: file.status === "added" ? "deleted" : file.status === "deleted" ? "added" : "modified",
  mode: file.mode === "+x" ? "-x" : file.mode === "-x" ? "+x" : "",
  patch: file.patch.replace(/^@@ -([\d,]+) \+([\d,]+) @@/gm, "@@ -$2 +$1 @@")
    .replace(/^[+-]/gm, (sign) => sign === "+" ? "-" : "+"),
});
