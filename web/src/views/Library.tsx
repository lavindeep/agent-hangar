import { href, useHangar } from "../lib/hangar";
import { toolNames } from "../lib/words";
import { FileViewer } from "./library/FileViewer";
import { Import } from "./library/Import";
import { Instructions } from "./library/Instructions";
import { Placements } from "./library/Placements";
import { Section, fileLink } from "./library/parts";

export function Library({ viewing }: { viewing: string | null }) {
  const { overview } = useHangar();
  const { library } = overview;
  return (
    <div className="max-w-[72rem] px-4 pb-16 sm:px-6">
      <h1 className="sr-only">Library</h1>
      <p className="mt-6 max-w-[70ch] text-soft">
        The library is the one true copy of everything below. It lives in{" "}
        <span className="text-ink [overflow-wrap:anywhere]">{overview.repo}</span> at version {overview.head}. Select a
        file to read it.
      </p>

      <Instructions />

      <Section title="Skills">
        <Placements
          kind="skill"
          items={library.skills}
          empty="The library has no skills yet. Import one below, or accept one that a machine already has from Changes."
        />
      </Section>

      <Section title="Subagents">
        <Placements
          kind="agent"
          items={library.agents}
          empty="The library has no subagents yet. Import one below, or accept one that a machine already has from Changes."
        />
      </Section>

      <Section title="Settings" intro="One settings file for each tool, the same on every machine.">
        {library.settings.length === 0 ? (
          <p className="max-w-[70ch] text-soft">
            The library has no settings files yet. To share settings, create{" "}
            <code className="font-mono text-sm">settings/claude.json</code> or{" "}
            <code className="font-mono text-sm">settings/codex.toml</code> in a machine's copy of the library, holding only the keys
            you want on every machine. <code className="font-mono text-sm">hangar status</code> prints where that copy is. The new file
            then waits in Changes.
          </p>
        ) : (
          <table className="rows">
            <thead>
              <tr>
                <th scope="col" className="w-[36%]">File</th>
                <th scope="col">Tool</th>
              </tr>
            </thead>
            <tbody>
              {library.settings.map((settings) => (
                <tr key={settings.file}>
                  <td>
                    <a href={href("library", `settings/${settings.file}`)} className={fileLink}>
                      {settings.file}
                    </a>
                  </td>
                  <td data-label="Tool">{toolNames[settings.tool]}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Section>

      <Import />

      {viewing && <FileViewer key={viewing} path={viewing} />}
    </div>
  );
}
