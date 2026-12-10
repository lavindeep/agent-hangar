import { RotateCw } from "lucide-react";
import { Button, Dialog } from "../../components/ui";
import { href, useHangar, useLoaded } from "../../lib/hangar";

/** One library file, read-only. Closing it goes back to the library's address. */
export function FileViewer({ path }: { path: string }) {
  const { api, overview } = useHangar();
  // A new library version reloads the open file, so it never shows text the library replaced.
  const file = useLoaded(`${overview.head}:${path}`, () => api.libraryFile(path));
  const close = () => {
    location.hash = href("library");
  };
  return (
    <Dialog title={path} onClose={close} wide>
      <div className="mt-4 min-h-24 flex-1 overflow-auto border-y border-line bg-bg px-5 py-4">
        {file.status === "loading" && (
          <div aria-busy="true" className="space-y-2.5">
            <span className="sr-only">Loading the file.</span>
            {[64, 82, 48, 70].map((width) => (
              <div key={width} aria-hidden="true" className="skeleton h-3 rounded" style={{ width: `${width}%` }} />
            ))}
          </div>
        )}
        {file.status === "error" && (
          <div className="flex flex-wrap items-center gap-3">
            <p className="min-w-0 flex-1">The file did not load. {file.message}</p>
            <Button size="sm" icon={RotateCw} onClick={file.retry}>
              Load again
            </Button>
          </div>
        )}
        {file.status === "ready" &&
          (file.value.binary ? (
            <p className="text-muted">This is a binary file, so there is no text to show.</p>
          ) : (
            <pre className="font-mono text-[0.8125rem] leading-[1.6] whitespace-pre-wrap [overflow-wrap:anywhere]">
              {file.value.content}
            </pre>
          ))}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
        <p className="max-w-[58ch] text-sm text-muted">
          You can't edit here. Edit the file on any machine, and the edit waits in Changes.
        </p>
        <Button onClick={close}>Close</Button>
      </div>
    </Dialog>
  );
}
