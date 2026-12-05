import { Button, Dialog } from "../../components/ui";
import { href, useHangar, useLoaded } from "../../lib/hangar";

/** One library file, read-only. Closing it goes back to the library's address. */
export function FileViewer({ path }: { path: string }) {
  const { api } = useHangar();
  const file = useLoaded(path, () => api.libraryFile(path));
  const close = () => {
    location.hash = href("library");
  };
  return (
    <Dialog title={path} onClose={close} wide>
      <div className="mt-3 min-h-24 flex-1 overflow-auto border-y border-line bg-paper px-5 py-4">
        {file.status === "loading" && <p className="text-soft">Loading the file.</p>}
        {file.status === "error" && (
          <div className="space-y-3">
            <p>The file did not load. {file.message}</p>
            <Button onClick={file.retry}>Load the file again</Button>
          </div>
        )}
        {file.status === "ready" &&
          (file.value.binary ? (
            <p className="text-soft">This is a binary file, so there is no text to show.</p>
          ) : (
            <pre className="font-mono text-sm leading-[1.55] whitespace-pre-wrap [overflow-wrap:anywhere]">
              {file.value.content}
            </pre>
          ))}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <p className="max-w-[58ch] text-sm text-soft">
          You can't edit here. Edit the file in your editor or through an agent on any machine, and
          the edit waits in Changes.
        </p>
        <Button onClick={close}>Close</Button>
      </div>
    </Dialog>
  );
}
