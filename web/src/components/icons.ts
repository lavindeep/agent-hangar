import { BookOpen, FileText, Package, Settings2, Workflow, type LucideIcon } from "lucide-react";
import type { ItemKind } from "../api/types";

export const kindIcons: Record<ItemKind, LucideIcon> = {
  instructions: FileText,
  skill: BookOpen,
  agent: Workflow,
  settings: Settings2,
  manifest: Package,
};

const mac = /Mac|iPhone|iPad/.test(navigator.userAgent);

/** "⌘↵" on a Mac, "Ctrl ↵" elsewhere: the shortcut for a view's main action. */
export const mainKey = mac ? "⌘↵" : "Ctrl ↵";

/** "⌘B" on a Mac, "Ctrl B" elsewhere: the shortcut that hides and shows the sidebar. */
export const sidebarKey = mac ? "⌘B" : "Ctrl B";
export const sidebarShortcut = mac ? "Meta+B" : "Control+B";

/** "⌘C" on a Mac, "Ctrl C" elsewhere, for a command the page could only select. */
export const copyKey = mac ? "⌘C" : "Ctrl C";

const typing = (event: KeyboardEvent) =>
  event.target instanceof HTMLElement && Boolean(event.target.closest("input, textarea, select, dialog"));

// A held key repeats, and that would flick the sidebar back and forth.
export const isSidebarKey = (event: KeyboardEvent) =>
  event.key.toLowerCase() === "b" &&
  (mac ? event.metaKey : event.ctrlKey) &&
  !event.repeat &&
  !event.shiftKey &&
  !event.altKey &&
  !typing(event);

/** Whether a key event is the main-action shortcut as `mainKey` shows it, typed outside a field. */
export const isMainKey = (event: KeyboardEvent) =>
  event.key === "Enter" &&
  (mac ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey) &&
  !event.shiftKey &&
  !event.altKey &&
  !typing(event);
