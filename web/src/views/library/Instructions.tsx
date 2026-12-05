import { useState } from "react";
import { tools, type InstructionsRule } from "../../api/client";
import { Button, fieldLook } from "../../components/ui";
import { href, useHangar } from "../../lib/hangar";
import { bytes, machineName, parseSelector, places, targetLabel, toolNames } from "../../lib/words";
import { Lines, Section, fileLink } from "./parts";

export function Instructions() {
  const hangar = useHangar();
  const { instructions, assignment } = hangar.overview.library;
  return (
    <Section
      title="Instructions"
      intro="The file each tool reads at the start of every session. Every tool reads the default unless you give it a different one."
    >
      {instructions.length === 0 ? (
        <p className="text-soft">
          The library has no instructions file yet. Import one below, or accept one that a machine
          already has from Changes.
        </p>
      ) : (
        <>
          <table className="rows">
            <thead>
              <tr>
                <th scope="col" className="w-[36%]">File</th>
                <th scope="col" className="w-[24%]">Size</th>
                <th scope="col">Read by</th>
              </tr>
            </thead>
            <tbody>
              {instructions.map(({ file, bytes: size, usedBy }) => (
                <tr key={file}>
                  <td>
                    <a href={href("library", `instructions/${file}`)} className={fileLink}>
                      {file}
                    </a>
                    {file === assignment.default && <span className="ml-2.5 text-sm text-soft">the default</span>}
                  </td>
                  <td data-label="Size" className="whitespace-nowrap text-soft">
                    {bytes(size)}
                  </td>
                  <td data-label="Read by">
                    <Lines of={places(usedBy, hangar)} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <Rules files={instructions.map(({ file }) => file)} />
        </>
      )}
    </Section>
  );
}

interface Exception extends InstructionsRule {
  file: string;
  who: string;
}

/** The default file and the exceptions to it, most general first. */
function Rules({ files }: { files: string[] }) {
  const hangar = useHangar();
  const { act, busy, overview } = hangar;
  const { assignment } = overview.library;

  const exceptions: Exception[] = [
    ...tools.flatMap((tool) => {
      const file = assignment.tool[tool];
      return file ? [{ scope: "tool" as const, key: tool, file, who: `${toolNames[tool]} on every machine` }] : [];
    }),
    ...Object.entries(assignment.machine).map(([key, file]) => ({
      scope: "machine" as const,
      key,
      file,
      who: `Every tool on ${machineName(key, hangar)}`,
    })),
    ...Object.entries(assignment.target).map(([key, file]) => ({
      scope: "target" as const,
      key,
      file,
      who: targetLabel(key, hangar),
    })),
  ];

  const assign = (rule: InstructionsRule, done: string) =>
    act((api) => api.assignInstructions(rule), () => done);

  const picker = (label: string, value: string, onPick: (file: string) => void) => (
    <select
      aria-label={label}
      value={value}
      disabled={busy}
      onChange={(event) => onPick(event.target.value)}
      className={fieldLook}
    >
      {files.map((file) => (
        <option key={file}>{file}</option>
      ))}
    </select>
  );

  return (
    <div className="mt-8">
      <h3 className="text-lg font-semibold">Who reads which file</h3>
      <p className="mt-1 max-w-[70ch] text-soft">
        The most specific line wins: one tool on one machine, then a machine, then a tool, then the
        default.
      </p>
      <table className="rows mt-4 max-w-[52rem]">
        <thead>
          <tr>
            <th scope="col" className="w-[44%]">Who</th>
            <th scope="col" className="w-[28%]">Reads</th>
            <th scope="col">
              <span className="sr-only">Remove</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td className="font-semibold">Everything else</td>
            <td data-label="Reads">
              {picker("The default file", assignment.default, (file) =>
                void assign({ scope: "default", key: "", file }, `Changed. The default is now ${file}.`),
              )}
            </td>
            <td />
          </tr>
          {exceptions.map(({ who, ...rule }) => (
            <tr key={`${rule.scope}:${rule.key}`}>
              <td className="font-semibold">{who}</td>
              <td data-label="Reads">
                {picker(`The file that ${who} reads`, rule.file, (file) =>
                  void assign({ ...rule, file }, `Changed. ${who} now reads ${file}.`),
                )}
              </td>
              <td>
                <Button
                  disabled={busy}
                  onClick={() =>
                    void assign({ ...rule, file: null }, `Removed. ${who} goes back to the next line that fits.`)
                  }
                >
                  Remove exception
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <AddException files={files} taken={exceptions.map(({ scope, key }) => `${scope}:${key}`)} onAdd={assign} />
    </div>
  );
}

function AddException({
  files,
  taken,
  onAdd,
}: {
  files: string[];
  taken: string[];
  onAdd: (rule: InstructionsRule, done: string) => Promise<boolean>;
}) {
  const hangar = useHangar();
  const [who, setWho] = useState("");
  const [file, setFile] = useState("");
  const chosenFile = file || files[0];

  const groups = [
    {
      label: "One tool, on every machine",
      options: tools.map((tool) => ({ value: `tool:${tool}`, label: `${toolNames[tool]} on every machine` })),
    },
    {
      label: "Every tool on one machine",
      options: hangar.overview.machines.map(({ id, name }) => ({ value: `machine:${id}`, label: `Every tool on ${name}` })),
    },
    {
      label: "One tool on one machine",
      options: [...hangar.targets.keys()].map((id) => ({ value: `target:${id}`, label: targetLabel(id, hangar) })),
    },
  ];
  const label = groups.flatMap((group) => group.options).find((option) => option.value === who)?.label;
  const rule = parseSelector(who);

  return (
    <form
      className="mt-5 flex flex-wrap items-end gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!rule || !chosenFile) return;
        void onAdd({ ...rule, file: chosenFile }, `Added. ${label} now reads ${chosenFile}.`).then(
          (added) => added && setWho(""),
        );
      }}
    >
      <label className="flex min-w-0 flex-col gap-1">
        <span className="text-sm text-soft">Give a tool or a machine a different file</span>
        <select value={who} onChange={(event) => setWho(event.target.value)} className={fieldLook}>
          <option value="">Choose who</option>
          {groups.map((group) => (
            <optgroup key={group.label} label={group.label}>
              {group.options
                .filter((option) => !taken.includes(option.value))
                .map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label}
                  </option>
                ))}
            </optgroup>
          ))}
        </select>
      </label>
      <label className="flex min-w-0 flex-col gap-1">
        <span className="text-sm text-soft">File it reads</span>
        <select value={chosenFile} onChange={(event) => setFile(event.target.value)} className={fieldLook}>
          {files.map((each) => (
            <option key={each}>{each}</option>
          ))}
        </select>
      </label>
      <Button type="submit" disabled={!rule || hangar.busy}>
        Add exception
      </Button>
    </form>
  );
}
