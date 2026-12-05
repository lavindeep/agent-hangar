import { Bot, GitBranch, Settings2, Sparkles } from "lucide-react";
import { PaneHeader } from "../components/TwoPane";
import { href, useHangar } from "../lib/hangar";
import { toolNames } from "../lib/words";
import { FileViewer } from "./library/FileViewer";
import { Import } from "./library/Import";
import { Instructions } from "./library/Instructions";
import { Placements } from "./library/Placements";
import { Section, fileLink } from "./library/parts";

const parts = [
  { id: "instructions", name: "Instructions" },
  { id: "skills", name: "Skills" },
  { id: "subagents", name: "Subagents" },
  { id: "settings", name: "Settings" },
  { id: "import", name: "Import" },
];

const code = "rounded bg-hover px-1 py-px font-mono text-[0.8125rem] text-fg";

export function Library({ viewing }: { viewing: string | null }) {
  const { overview } = useHangar();
  const { library } = overview;
  return (
    <div>
      <PaneHeader>
        <h1 className="font-semibold">Library</h1>
        <span
          title={overview.repo}
          className="ml-auto flex min-w-0 items-center gap-1.5 text-sm text-muted"
        >
          <GitBranch aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
          <span className="sr-only">Version </span>
          <span className="font-mono text-[0.8125rem] text-fg">{overview.head}</span>
        </span>
      </PaneHeader>

      {/* Jumps to each part of a long page. */}
      <nav aria-label="Parts of the library" className="border-b border-line px-2 py-2">
        <ul className="flex gap-1 overflow-x-auto [scrollbar-width:none]">
          {parts.map((part) => (
            <li key={part.id}>
              <a
                href={`#${part.id}`}
                onClick={(event) => {
                  event.preventDefault();
                  document.getElementById(part.id)?.scrollIntoView({ behavior: "smooth", block: "start" });
                }}
                className="flex h-8 items-center rounded-md px-2.5 text-sm whitespace-nowrap text-muted transition-colors hover:bg-hover hover:text-fg"
              >
                {part.name}
              </a>
            </li>
          ))}
        </ul>
      </nav>

      <div className="mx-auto max-w-[72rem] space-y-4 px-3 py-4 sm:px-6 sm:py-6">
        <p className="max-w-[70ch] px-1 text-sm text-muted">
          The library lives in <span className={`${code} [overflow-wrap:anywhere]`}>{overview.repo}</span> at version{" "}
          <span className={code}>{overview.head}</span>.
        </p>

        <Instructions />

        <Section id="skills" icon={Sparkles} title="Skills" intro="What each skill is for, where it goes and who has it now.">
          <Placements
            kind="skill"
            items={library.skills}
            empty="The library has no skills yet. Import one below, or accept one that a machine already has from Changes."
          />
        </Section>

        <Section id="subagents" icon={Bot} title="Subagents" intro="Where each subagent goes and who has it now.">
          <Placements
            kind="agent"
            items={library.agents}
            empty="The library has no subagents yet. Import one below, or accept one that a machine already has from Changes."
          />
        </Section>

        <Section id="settings" icon={Settings2} title="Settings" intro="One settings file for each tool, the same on every machine.">
          {library.settings.length === 0 ? (
            <p className="max-w-[70ch] px-4 py-4 text-muted sm:px-5">
              The library has no settings files yet. To share settings, create{" "}
              <code className={code}>settings/claude.json</code> or <code className={code}>settings/codex.toml</code> in
              a machine's copy of the library, holding only the keys you want on every machine.{" "}
              <code className={code}>hangar status</code> prints where that copy is. The new file then waits in Changes.
            </p>
          ) : (
            <table className="rows">
              <thead>
                <tr>
                  <th scope="col" className="w-[36%]">
                    File
                  </th>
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
      </div>

      {viewing && <FileViewer key={viewing} path={viewing} />}
    </div>
  );
}
