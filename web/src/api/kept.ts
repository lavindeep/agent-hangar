import type { Diff } from "./types";

/** Characters of patch text to keep. One diff can be 24 MB, and one over this limit isn't kept. */
const limit = 8_000_000;

/**
 * Diffs that were already open, so opening one again needs no request. They live in this page's memory
 * only. A key has to name content that can't change: a full commit, or a change with its version.
 */
export let kept = new Map<string, Diff>();

/** A load that began before this still has the old map, so its late answer isn't kept. */
export function forgetDiffs() {
  kept = new Map();
}

// The extra 200 bounds the number of diffs and files with little or no text.
const size = (diff: Diff) => diff.files.reduce((sum, file) => sum + file.patch.length + 200, 200);

/** Adds a diff, then drops the oldest ones that no longer fit. */
export function keepDiff(store: Map<string, Diff>, key: string, diff: Diff) {
  if (size(diff) > limit) return;
  store.set(key, diff);
  let total = 0;
  for (const each of store.values()) total += size(each);
  for (const [oldest, each] of store) {
    if (total <= limit) return;
    store.delete(oldest);
    total -= size(each);
  }
}
