import { LoaderCircle, type LucideIcon } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState, type ComponentProps, type FocusEvent, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useHangar } from "../lib/hangar";
import { ago } from "../lib/words";

export const cx = (...parts: (string | false | null | undefined)[]) =>
  parts.filter(Boolean).join(" ");

const buttonLooks = {
  primary: "bg-fg text-bg shadow-(--shadow-card) hover:bg-fg/88",
  secondary: "border border-line-strong bg-raised text-fg shadow-(--shadow-card) hover:bg-hover",
  ghost: "text-muted hover:bg-hover hover:text-fg",
};

const buttonSizes = {
  sm: "h-8 gap-1.5 rounded-md px-2.5 text-sm max-lg:min-h-11",
  md: "h-9 gap-2 rounded-md px-3.5 max-lg:min-h-11",
};

/**
 * A button. The one that started the action in flight shows a spinner in place of its icon,
 * and stays focusable so keyboard focus isn't dropped to the page.
 */
export function Button({
  look = "secondary",
  size = "md",
  icon: Icon,
  hint,
  className,
  disabled,
  onClick,
  children,
  ...props
}: ComponentProps<"button"> & {
  look?: keyof typeof buttonLooks;
  size?: keyof typeof buttonSizes;
  icon?: LucideIcon;
  /** A keyboard shortcut shown inside the button on wide screens, such as "⌘↵". */
  hint?: string;
}) {
  const [pressed, setPressed] = useState(false);
  // A press that didn't start an action, or an action that finished, clears the mark.
  useEffect(() => {
    if (pressed && !disabled) setPressed(false);
  }, [pressed, disabled]);
  const working = pressed && disabled;
  const Shown = Icon && (working ? LoaderCircle : Icon);
  return (
    <button
      type="button"
      disabled={disabled && !working}
      aria-disabled={working || undefined}
      aria-busy={working || undefined}
      onClick={(event) => {
        // A submit button would still send its form again.
        if (working) return event.preventDefault();
        // Safari doesn't focus a tapped button, so a dialog or notice would give focus back elsewhere.
        event.currentTarget.focus({ preventScroll: true });
        setPressed(true);
        onClick?.(event);
      }}
      className={cx(
        "relative inline-flex shrink-0 items-center justify-center font-medium whitespace-nowrap transition-[background-color,color,scale] duration-150 ease-out select-none active:scale-[0.98]",
        working ? "cursor-progress" : "disabled:pointer-events-none disabled:opacity-45",
        buttonSizes[size],
        buttonLooks[look],
        className,
      )}
      {...props}
    >
      {Shown && <Shown aria-hidden="true" className={cx("size-4 shrink-0", working && "spin")} strokeWidth={2} />}
      {/* A button without an icon keeps its width: the spinner sits over its hidden label. */}
      {working && !Icon ? (
        <>
          <span className="opacity-0">{children}</span>
          <LoaderCircle aria-hidden="true" className="spin absolute size-4" strokeWidth={2} />
        </>
      ) : (
        children
      )}
      {hint && (
        <kbd className="ml-0.5 hidden rounded bg-bg/15 px-1 font-sans text-xs font-normal text-bg/75 lg:inline">
          {hint}
        </kbd>
      )}
    </button>
  );
}

/**
 * A square button that shows only an icon. Its label is read out and shown on hover. A disabled
 * one stays focusable, so pressing it doesn't drop keyboard focus to the page.
 */
export function IconButton({
  icon: Icon,
  label,
  keys,
  disabled,
  onClick,
  className,
  tip: tipText = label,
  ...props
}: ComponentProps<"button"> & { icon: LucideIcon; label: string; keys?: string; tip?: ReactNode }) {
  const tip = useTip(tipText, keys);
  return (
    <>
      <button
        type="button"
        aria-label={label}
        {...tip.on}
        aria-disabled={disabled || undefined}
        onClick={(event) => {
          if (!disabled) onClick?.(event);
        }}
        className={cx(
          "inline-grid size-8 shrink-0 place-items-center rounded-md text-muted transition-colors duration-150 max-lg:size-11",
          disabled ? "cursor-not-allowed opacity-45" : "hover:bg-hover hover:text-fg focus-visible:text-fg",
          className,
        )}
        {...props}
      >
        <Icon aria-hidden="true" className="size-4" strokeWidth={2} />
      </button>
    {tip.shown}
    </>
  );
}

export const fieldLook =
  "h-9 rounded-md border border-line-strong bg-raised px-3 text-fg shadow-(--shadow-card) transition-colors placeholder:text-faint hover:border-faint/60 max-lg:min-h-11";

/** "3 hours ago", with the exact time on hover, unless a `plain` one sits in a control whose tip gives it. */
export function Ago({ at, short, plain, className }: { at: string; short?: boolean; plain?: boolean; className?: string }) {
  const { now } = useHangar();
  return (
    <time dateTime={at} title={plain ? undefined : new Date(at).toLocaleString()} className={className}>
      {ago(at, now, short)}
    </time>
  );
}

const tones = {
  neutral: "bg-hover text-muted",
  accent: "bg-accent-wash text-accent",
  ok: "bg-ok-wash text-ok",
  warn: "bg-warn-wash text-warn",
  bad: "bg-bad-wash text-bad",
};

export type Tone = keyof typeof tones;

/**
 * A short label in a soft pill: a kind, a state, a count. One wider than its row ends in an
 * ellipsis, so give a long one a `title` that holds its full words.
 */
export function Chip({
  tone = "neutral",
  icon: Icon,
  children,
  className,
  title,
}: {
  tone?: Tone;
  icon?: LucideIcon;
  children: ReactNode;
  className?: string;
  title?: string;
}) {
  return (
    <span
      title={title}
      className={cx(
        "inline-flex h-5.5 max-w-full shrink-0 items-center gap-1 rounded-full px-2 text-xs font-medium whitespace-nowrap",
        tones[tone],
        className,
      )}
    >
      {Icon && <Icon aria-hidden="true" className="size-3.5 shrink-0" strokeWidth={2.25} />}
      <span className="truncate">{children}</span>
    </span>
  );
}

const calloutLooks = {
  warn: { box: "border-warn/25 bg-warn-wash", icon: "text-warn" },
  neutral: { box: "border-line bg-hover", icon: "text-muted" },
};

/** A boxed sentence that needs reading before deciding, with an icon that says what kind. */
export function Callout({
  tone = "neutral",
  icon: Icon,
  children,
}: {
  tone?: keyof typeof calloutLooks;
  icon: LucideIcon;
  children: ReactNode;
}) {
  const look = calloutLooks[tone];
  return (
    <div className={cx("flex max-w-[70ch] gap-3 rounded-lg border px-3.5 py-3", look.box)}>
      <Icon aria-hidden="true" className={cx("mt-0.5 size-4 shrink-0", look.icon)} strokeWidth={2} />
      <div className="min-w-0 space-y-1">{children}</div>
    </div>
  );
}

/** What a view says when it has nothing to show, or could not load. */
export function Direction({
  title,
  icon: Icon,
  children,
  className,
  level = "h2",
}: {
  title: string;
  icon?: LucideIcon;
  children?: ReactNode;
  className?: string;
  /** h1 when it is the whole page, as while loading or when the program is down. */
  level?: "h1" | "h2";
}) {
  const Heading = level;
  return (
    <div className={cx("mx-auto flex max-w-md flex-col items-center px-6 py-16 text-center [@media(height<32rem)]:py-6", className)}>
      {Icon && (
        <span className="mb-4 grid size-11 place-items-center rounded-xl border border-line bg-raised text-muted shadow-(--shadow-card)">
          <Icon aria-hidden="true" className="size-5" strokeWidth={1.75} />
        </span>
      )}
      <Heading className="text-lg font-semibold text-balance">{title}</Heading>
      <div className="mt-1.5 space-y-3 text-muted text-pretty">{children}</div>
    </div>
  );
}

export function Dialog({
  title,
  onClose,
  children,
  wide = false,
  locked = false,
  describedBy,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
  /** While true, Escape and a click outside leave the dialog open. */
  locked?: boolean;
  /** The id of the text that says what the dialog asks, read out when it opens. */
  describedBy?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const opener = useRef<Element | null>(null);
  const titleId = useId();
  useEffect(() => {
    opener.current ??= document.activeElement;
    const dialog = ref.current;
    if (dialog && !dialog.open) {
      dialog.showModal();
      // Keep a second Enter from choosing the first option in a decision dialog.
      dialog.querySelector("h2")?.focus({ preventScroll: true });
    }
    // Closing by a button unmounts the dialog, so focus goes back to what opened it by hand.
    return () => {
      const back = opener.current;
      const lost = !document.activeElement || document.activeElement === document.body;
      if (lost && back instanceof HTMLElement && back.isConnected) back.focus({ preventScroll: true });
    };
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      aria-describedby={describedBy}
      onClose={onClose}
      onCancel={(event) => locked && event.preventDefault()}
      onClick={(event) => !locked && event.target === event.currentTarget && event.currentTarget.close()}
      className={cx(
        "m-auto max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] rounded-xl border border-line bg-raised p-0 text-fg shadow-(--shadow-pop)",
        wide ? "max-w-[56rem]" : "max-w-[28rem]",
      )}
    >
      <div className="flex max-h-[calc(100dvh-2rem)] flex-col">
        <h2 id={titleId} tabIndex={-1} className="px-5 pt-5 outline-none text-lg font-semibold [overflow-wrap:anywhere]">
          {title}
        </h2>
        {children}
      </div>
    </dialog>
  );
}

// When the last tip closed, so the next one shows at once as the pointer moves along a row, and
// how to close the one showing, so only one shows at a time.
let tipClosedAt = 0;
let closeShownTip: (() => void) | null = null;

// Focus moved by Tab or an arrow shows a tip; focus put back after a dialog or a shortcut doesn't.
let keyboardMoved = false;
if (typeof document !== "undefined") {
  document.addEventListener("keydown", (event) => (keyboardMoved = event.key === "Tab" || event.key.startsWith("Arrow")), true);
  document.addEventListener("pointerdown", () => (keyboardMoved = false), true);
}

/**
 * A short tip for a control: its name, or what it does, and its keys. It shows 500ms into a hover,
 * at once after another tip, and on keyboard focus. The pointer passes through it to the row it
 * covers, and the first Escape closes only the tip. It opens in the top layer, so an open dialog
 * doesn't cover it, and stays inside the dialog or window its control is in. It repeats what the
 * control's name or description says, so screen readers don't hear it.
 */
export function useTip(text: ReactNode, keys?: string, beside = false) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const timer = useRef(0);
  // Counts shows and hides, so a tip waiting on a dialog doesn't open after its control lost focus.
  const turn = useRef(0);
  // Stable, so the shared record of the tip showing can tell this one is gone.
  const hide = useCallback(() => {
    turn.current += 1;
    window.clearTimeout(timer.current);
    if (closeShownTip === hide) closeShownTip = null;
    setAnchor((was) => {
      if (was) tipClosedAt = performance.now();
      return null;
    });
  }, []);
  // Whether this tip followed another at once, so it skips its entrance.
  const [quick, setQuick] = useState(false);
  const show = (target: HTMLElement) => {
    const other = closeShownTip !== null && closeShownTip !== hide;
    if (other) closeShownTip?.();
    closeShownTip = hide;
    setQuick(other || performance.now() - tipClosedAt < 300);
    // A control in a dialog that is still opening has not reached its place yet.
    const moving = target.closest("dialog")?.getAnimations() ?? [];
    const mine = ++turn.current;
    void Promise.allSettled(moving.map((animation) => animation.finished)).then(
      () => mine === turn.current && setAnchor(target),
    );
  };
  // The tip and where the pointer last was, so a tip being read under the pointer stays.
  const tipBox = useRef<HTMLDivElement | null>(null);
  const pointer = useRef({ x: -1, y: -1 });
  // Over the tip or the gap before it, the pointer is reading it. The tip takes no clicks, so what
  // is under it still works.
  // A tip over its neighbours, such as a label dropping onto the next row, isn't held: the pointer
  // there is on that row. Worked out where the tip is placed.
  const holdable = useRef(false);
  const reading = () => {
    const at = tipBox.current?.getBoundingClientRect();
    const { x, y } = pointer.current;
    // Wide enough for the gap back to its control: 16px beside a sidebar row, 6px under a control.
    return holdable.current && at !== undefined && x >= at.left - 16 && x <= at.right + 16 && y >= at.top - 6 && y <= at.bottom + 6;
  };
  // A short grace period lets the pointer reach the next control, or the tip, while it still shows.
  const leave = () => {
    window.clearTimeout(timer.current);
    const wait = () => {
      timer.current = window.setTimeout(() => (reading() ? wait() : hide()), 100);
    };
    wait();
  };
  useEffect(() => {
    if (!anchor) return;
    // Before anything else hears it, so a toast or the phone menu stays.
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      hide();
    };
    const onMove = (event: globalThis.PointerEvent) => {
      pointer.current = { x: event.clientX, y: event.clientY };
    };
    window.addEventListener("keydown", onKey, true);
    document.addEventListener("scroll", hide, true);
    document.addEventListener("pointermove", onMove);
    // A press anywhere is the owner moving on.
    document.addEventListener("pointerdown", hide, true);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      document.removeEventListener("scroll", hide, true);
      document.removeEventListener("pointermove", onMove);
      document.removeEventListener("pointerdown", hide, true);
    };
  }, [anchor, hide]);
  useEffect(() => hide, [hide]);
  const on = {
    onPointerEnter: (event: PointerEvent<HTMLElement>) => {
      if (event.pointerType !== "mouse") return;
      const target = event.currentTarget;
      window.clearTimeout(timer.current);
      const wait = closeShownTip || performance.now() - tipClosedAt < 300 ? 0 : 500;
      timer.current = window.setTimeout(() => show(target), wait);
    },
    onPointerLeave: leave,
    onPointerDown: hide,
    // Pressing the control acts on it, like a click, so its tip makes way.
    onKeyDown: (event: ReactKeyboardEvent<HTMLElement>) => (event.key === "Enter" || event.key === " ") && hide(),
    onFocus: (event: FocusEvent<HTMLElement>) => {
      if (keyboardMoved && event.currentTarget.matches(":focus-visible")) show(event.currentTarget);
    },
    onBlur: hide,
  };
  // Below the control, or above it near the bottom of the window, then nudged inside its container.
  const place = (tip: HTMLDivElement | null) => {
    tipBox.current = tip;
    if (!tip || !anchor) return;
    if (!tip.matches(":popover-open")) tip.showPopover();
    const at = anchor.getBoundingClientRect();
    const box = anchor.closest("dialog[open]")?.getBoundingClientRect() ?? new DOMRect(0, 0, innerWidth, innerHeight);
    tip.style.maxWidth = `${Math.min(280, box.width - 16)}px`;
    // A row in the sidebar opens its tip to the right, over the panel, so the rows below stay in sight.
    const rail = beside ? anchor.closest("aside")?.getBoundingClientRect() : undefined;
    tip.toggleAttribute("data-beside", rail !== undefined);
    if (rail) {
      tip.style.left = `${Math.round(rail.right + 4)}px`;
      const middle = at.top + at.height / 2 - tip.offsetHeight / 2;
      tip.style.top = `${Math.round(Math.min(Math.max(middle, 8), innerHeight - 8 - tip.offsetHeight))}px`;
    } else {
      const above = at.bottom + 6 + tip.offsetHeight > innerHeight - 8;
      tip.toggleAttribute("data-above", above);
      tip.style.top = `${Math.round(above ? at.top - 6 - tip.offsetHeight : at.bottom + 6)}px`;
      const centred = at.left + at.width / 2 - tip.offsetWidth / 2;
      tip.style.left = `${Math.round(Math.min(Math.max(centred, box.left + 8), box.right - 8 - tip.offsetWidth))}px`;
    }
    const over = { left: tip.offsetLeft, top: tip.offsetTop, right: tip.offsetLeft + tip.offsetWidth, bottom: tip.offsetTop + tip.offsetHeight };
    const home = anchor.closest("aside, header, dialog") ?? document.body;
    holdable.current = ![...home.querySelectorAll("a[href], button")].some((control) => {
      if (control === anchor || anchor.contains(control)) return false;
      const near = control.getBoundingClientRect();
      return near.width > 0 && near.left < over.right && near.right > over.left && near.top < over.bottom && near.bottom > over.top;
    });
  };
  const shown =
    anchor &&
    createPortal(
      <div
        ref={place}
        popover="manual"
        aria-hidden="true"
        className={cx(
          "pointer-events-none fixed inset-auto m-0 flex min-h-6 w-max items-center gap-1.5 rounded-md border-0 bg-fg px-2 py-1 text-xs/4 font-medium text-pretty [overflow-wrap:anywhere] text-bg shadow-(--shadow-pop)",
          !quick && "tip-in",
        )}
      >
        {text}
        {keys && (
          <kbd className="inline-flex h-4 shrink-0 items-center rounded px-1 font-sans text-xs font-normal bg-bg/15 text-bg/75">
            {keys}
          </kbd>
        )}
      </div>,
      document.body,
    );
  return { on, shown };
}

/** A tip for a control rendered in a list, where a hook can't be called per item. */
export function WithTip({
  text,
  beside,
  children,
}: {
  text: ReactNode;
  beside?: boolean;
  children: (on: ReturnType<typeof useTip>["on"]) => ReactNode;
}) {
  const tip = useTip(text, undefined, beside);
  return (
    <>
      {children(tip.on)}
      {tip.shown}
    </>
  );
}

/** Asks once more before something that is hard to take back. The button repeats the verb. */
export function Confirm({
  title,
  action,
  onConfirm,
  onCancel,
  children,
}: {
  title: string;
  action: string;
  onConfirm: () => void;
  onCancel: () => void;
  children: ReactNode;
}) {
  const { busy, offline } = useHangar();
  const bodyId = useId();
  // Another action, such as a check, may be running; only this dialog's own keeps it open.
  const [sent, setSent] = useState(false);
  const sending = busy && sent;
  return (
    <Dialog title={title} onClose={onCancel} locked={sending} describedBy={bodyId}>
      <div id={bodyId} className="space-y-3 overflow-y-auto px-5 pt-2 text-muted [overflow-wrap:anywhere]">
        {children}
        {offline && <p role="alert" className="text-warn">Wait for Hangar to reconnect before confirming.</p>}
      </div>
      <div className="mt-5 flex shrink-0 flex-wrap items-stretch justify-end gap-2 border-t border-line px-5 py-3.5 max-[360px]:[&>button]:flex-auto">
        {/* Once sent, the action can't be called back, so Cancel waits for it. */}
        <Button className="h-auto! min-h-11" disabled={sending} onClick={onCancel}>
          Cancel
        </Button>
        <Button
          look="primary"
          className="h-auto! min-h-9 max-w-full py-2 whitespace-normal! [overflow-wrap:anywhere]"
          disabled={busy || offline}
          onClick={() => {
            setSent(true);
            onConfirm();
          }}
        >
          {action}
        </Button>
      </div>
    </Dialog>
  );
}
