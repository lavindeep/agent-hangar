import { useEffect, useRef, type ComponentProps, type ReactNode } from "react";
import { useHangar } from "../lib/hangar";
import { ago } from "../lib/words";

export const cx = (...parts: (string | false | null | undefined)[]) =>
  parts.filter(Boolean).join(" ");

const buttonLooks = {
  solid: "bg-ink text-paper hover:bg-ink/85",
  outline: "border border-edge hover:bg-ink/7",
  quiet: "-mx-2 px-2! text-soft underline decoration-line underline-offset-4 hover:text-ink hover:decoration-ink",
};

export function Button({
  look = "outline",
  className,
  ...props
}: ComponentProps<"button"> & { look?: keyof typeof buttonLooks }) {
  return (
    <button
      type="button"
      className={cx(
        "inline-flex min-h-10 items-center justify-center rounded-md px-3.5 font-medium transition-colors disabled:opacity-45 sm:min-h-9",
        buttonLooks[look],
        className,
      )}
      {...props}
    />
  );
}

export const fieldLook =
  "min-h-10 rounded-md border border-edge bg-surface px-2.5 text-ink sm:min-h-9";

/** "3 hours ago", with the exact time on hover. */
export function Ago({ at, className }: { at: string; className?: string }) {
  const { now } = useHangar();
  return (
    <time dateTime={at} title={new Date(at).toLocaleString()} className={className}>
      {ago(at, now)}
    </time>
  );
}

/** Something that waits for the owner, marked in tag yellow. */
export function Waiting({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <p className={cx("max-w-[70ch] rounded-md bg-attention-wash px-3.5 py-2.5", className)}>
      {children}
    </p>
  );
}

/** The small yellow square that marks a waiting thing in a row. */
export function Flag({ children }: { children: ReactNode }) {
  return (
    <span className="flex items-baseline gap-1.5 text-sm">
      <span aria-hidden="true" className="size-2 shrink-0 rounded-xs bg-attention" />
      {children}
    </span>
  );
}

/** What a view says when it has nothing to show, or could not load. */
export function Direction({
  title,
  children,
  className,
}: {
  title: string;
  children?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cx("max-w-[60ch] px-4 py-10 sm:px-6", className)}>
      <h2 className="text-xl font-bold">{title}</h2>
      <div className="mt-2 space-y-3 text-soft">{children}</div>
    </div>
  );
}

export function Dialog({
  title,
  onClose,
  children,
  wide = false,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current;
    if (dialog && !dialog.open) dialog.showModal();
  }, []);
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onClick={(event) => event.target === event.currentTarget && event.currentTarget.close()}
      className={cx(
        "m-auto max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] rounded-lg border border-line bg-surface p-0 text-ink shadow-[0_18px_50px_rgb(0_0_0/0.3)]",
        wide ? "max-w-[56rem]" : "max-w-[30rem]",
      )}
    >
      <div className="flex max-h-[calc(100dvh-2rem)] flex-col">
        <h2 className="px-5 pt-5 text-lg font-bold [overflow-wrap:anywhere]">{title}</h2>
        {children}
      </div>
    </dialog>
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
  const { busy } = useHangar();
  return (
    <Dialog title={title} onClose={onCancel}>
      <div className="space-y-3 px-5 pt-2 text-soft">{children}</div>
      <div className="flex flex-wrap justify-end gap-2 p-5">
        <Button onClick={onCancel}>Cancel</Button>
        <Button look="solid" disabled={busy} onClick={onConfirm}>
          {action}
        </Button>
      </div>
    </Dialog>
  );
}
