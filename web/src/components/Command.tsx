import { Check, Copy } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { copyKey } from "./icons";
import { IconButton } from "./ui";

/**
 * Copies a command, or selects it on the page where the browser won't let the page copy. A copy is
 * confirmed for a moment; a selection's next step shows until the selection goes.
 */
function useCopy(text: string, label = "Command") {
  const [done, setDone] = useState<"copied" | "selected" | null>(null);
  useEffect(() => {
    if (done === "copied") {
      const timer = window.setTimeout(() => setDone(null), 2000);
      return () => window.clearTimeout(timer);
    }
    if (done !== "selected") return;
    const onChange = () => {
      if (getSelection()?.isCollapsed ?? true) setDone(null);
    };
    document.addEventListener("selectionchange", onChange);
    return () => document.removeEventListener("selectionchange", onChange);
  }, [done]);
  const copy = (shown: Element | null) => {
    const copying = navigator.clipboard?.writeText(text) ?? Promise.reject(new Error("No clipboard"));
    copying.then(
      () => setDone("copied"),
      () => {
        if (shown) getSelection()?.selectAllChildren(shown);
        setDone("selected");
      },
    );
  };
  // A touch screen copies from the selection's own menu; a keyboard uses the copy keys.
  const keys = matchMedia("(pointer: coarse)").matches ? null : copyKey;
  const next = keys ? `Press ${keys} to copy it.` : `Touch and hold the ${label.toLowerCase()}, then tap Copy.`;
  // Outside the control, which may sit in the outage alert, so the result is announced once.
  const said = createPortal(
    <span role="status" className="sr-only">
      {done === "copied" ? `${label} copied.` : done === "selected" ? `${label} selected. ${next}` : ""}
    </span>,
    document.body,
  );
  return { done, copy, said, keys, next };
}

/** A command or path with a button that copies the text as one line. */
export function Command({ text, path = false }: { text: string; path?: boolean }) {
  const code = useRef<HTMLElement>(null);
  const label = path ? "Path" : "Command";
  const { done, copy, said, keys, next } = useCopy(text, label);
  return (
    <div>
      <div className="flex min-w-0 items-center gap-2 rounded-lg border border-line bg-panel py-1 pr-1 pl-3.5 text-left">
        <code className="min-w-0 flex-1 font-mono text-caption whitespace-pre-wrap text-fg select-all [overflow-wrap:anywhere]">
          {!path && <span aria-hidden="true" className="text-faint select-none">$ </span>}
          <span ref={code}>{text.split("/").map((part, i) => (
            <span key={i}>{i > 0 && <>/<wbr /></>}<span className={i ? "inline-block max-w-full align-bottom" : ""}>{part}</span></span>
          ))}</span>
        </code>
        {done === "selected" && keys && (
          <kbd aria-hidden="true" className="inline-flex h-5 items-center rounded px-1.5 font-sans text-xs font-medium bg-hover text-muted">
            {keys}
          </kbd>
        )}
        <IconButton
          icon={done === "copied" ? Check : Copy}
          label={done === "copied" ? "Copied" : done === "selected" ? `Selected. ${next}` : `Copy ${label.toLowerCase()}`}
          onClick={() => copy(code.current)}
        />
        {said}
      </div>
      {done === "selected" && !keys && (
        <p aria-hidden="true" className="mt-2 text-sm/5 text-muted">
          {next}
        </p>
      )}
    </div>
  );
}

/** A command inside a line of text that copies itself when pressed. */
export function CopyChip({ text, tabIndex }: { text: string; tabIndex?: number }) {
  const code = useRef<HTMLElement>(null);
  const { done, copy, said, keys, next } = useCopy(text);
  return (
    <>
      <button
        type="button"
        tabIndex={tabIndex}
        aria-label={`Copy ${text}`}
        onClick={() => copy(code.current)}
        className="relative inline-flex h-6 items-center gap-1.5 rounded-md bg-warn-wash-strong px-1.5 font-mono text-xs text-fg -outline-offset-2 ring-warn/40 ring-inset before:absolute before:inset-x-0 before:-inset-y-2 hover:ring-1"
      >
        <code ref={code}>{text}</code>
        {/* Selected, not copied, where the browser refused: the keys finish the job. */}
        {done === "selected" && keys ? (
          <kbd aria-hidden="true" className="inline-flex h-4 items-center rounded px-1 font-sans text-xs font-medium bg-warn-wash text-warn">
            {keys}
          </kbd>
        ) : done === "copied" ? (
          <Check aria-hidden="true" className="size-3 text-ok" strokeWidth={2} />
        ) : (
          <Copy aria-hidden="true" className="size-3 text-muted" strokeWidth={2} />
        )}
        {said}
      </button>
      {done === "selected" && !keys && (
        <span aria-hidden="true" className="basis-full text-xs text-muted">
          {next}
        </span>
      )}
    </>
  );
}
