import { FileText, Plus, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { tools, type InstructionsRule } from "../../api/client";
import { Button, Chip, IconButton, fieldLook } from "../../components/ui";
import { href, useHangar } from "../../lib/hangar";
import { bytes, machineName, parseSelector, places, targetLabel, toolNames } from "../../lib/words";
import { Lines, Section, fileLink } from "./parts";

export function Instructions() {
  const hangar = useHangar();
  const { instructions, assignment } = hangar.overview.library;
  return (
    <Section id="instructions" icon={FileText} title="Instructions" intro="The file each tool reads at the start of every session.">
      {instructions.length === 0 ? (
        <p className="px-5 py-4 text-muted">
          The library has no instructions file yet. Import one below, or accept one that a machine
          already has from Changes.
        </p>
      ) : (
        <>
          <table className="rows">
            <thead>
              <tr>
                <th scope="col" className="w-[36%]">File</th>
                <th scope="col" className="w-[12%]">Size</th>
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
                    {file === assignment.default && <Chip className="ml-2">Default</Chip>}
                  </td>
                  <td data-label="Size" className="whitespace-nowrap text-muted tabular-nums">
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

  return (
    <div className="border-t border-line">
      <div className="px-4 pt-4 sm:px-5">
        <h3 className="font-semibold">Who reads which file</h3>
        <p className="max-w-[70ch] text-sm text-muted">
          A line for one tool on one machine wins. A tool's line and a machine's line rank the same. When they
          name different files, Agent Hangar gives that target no instructions file from the library until you
          add a line for it. The default applies when no line matches.
        </p>
      </div>
      <table className="rows mt-2">
        <thead>
          <tr>
            <th scope="col" className="w-[44%]">Who</th>
            <th scope="col" className="w-[28%]">Reads</th>
            <th scope="col" className="w-[4.5rem]">
              <span className="sr-only">Remove</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr className="[&>td]:align-middle max-md:[&>td]:items-center">
            <td className="font-medium">Everything else</td>
            <td data-label="Reads">
              <Picker
                label="The default file"
                files={files}
                value={assignment.default}
                onSave={(file) => assign({ scope: "default", key: "", file }, `Changed. The default is now ${file}.`)}
              />
            </td>
            <td />
          </tr>
          {exceptions.map(({ who, ...rule }) => (
            <tr key={`${rule.scope}:${rule.key}`} className="[&>td]:align-middle max-md:[&>td]:items-center">
              <td className="font-medium">{who}</td>
              <td data-label="Reads">
                <Picker
                  label={`The file that ${who} reads`}
                  files={files}
                  value={rule.file}
                  onSave={(file) => assign({ ...rule, file }, `Changed. ${who} now reads ${file}.`)}
                />
              </td>
              <td className="text-right">
                <IconButton
                  icon={X}
                  label={`Remove the exception for ${who}`}
                  disabled={busy}
                  onClick={() =>
                    void assign({ ...rule, file: null }, `Removed. ${who} goes back to the next line that fits.`)
                  }
                />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <AddException files={files} taken={exceptions.map(({ scope, key }) => `${scope}:${key}`)} onAdd={assign} />
    </div>
  );
}

/**
 * A file choice that waits for Save, since Chrome and Edge pick on a bare arrow key. A pick is
 * dropped when the assignment changes or its file leaves the library, and holds still while it saves.
 */
function Picker({
  label,
  files,
  value,
  onSave,
}: {
  label: string;
  files: string[];
  value: string;
  onSave: (file: string) => Promise<boolean>;
}) {
  const { busy } = useHangar();
  const [draft, setDraft] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [assigned, setAssigned] = useState(value);
  if (assigned !== value) {
    setAssigned(value);
    setDraft(null);
  }
  if (draft !== null && !files.includes(draft)) setDraft(null);
  const root = useRef<HTMLSpanElement>(null);
  const select = useRef<HTMLSelectElement>(null);
  const refocus = useRef(false);
  // The select is disabled while saving, so it takes focus back once it is enabled again,
  // unless the owner has moved focus somewhere else in the meantime.
  useEffect(() => {
    if (saving || !refocus.current) return;
    refocus.current = false;
    const active = document.activeElement;
    if (!active || active === document.body || root.current?.contains(active)) select.current?.focus();
  }, [saving]);
  const shown = draft ?? value;

  const save = async (file: string) => {
    setSaving(true);
    refocus.current = true;
    await onSave(file);
    setSaving(false);
  };
  const cancel = () => {
    setDraft(null);
    select.current?.focus();
  };

  return (
    <span ref={root} className="flex flex-wrap items-center gap-2">
      <select
        ref={select}
        aria-label={label}
        value={shown}
        disabled={saving}
        onChange={(event) => setDraft(event.target.value)}
        className={fieldLook}
      >
        {files.map((file) => (
          <option key={file}>{file}</option>
        ))}
      </select>
      {shown !== value && (
        <>
          <Button look="primary" size="sm" disabled={busy || saving} onClick={() => void save(shown)}>
            Save
          </Button>
          <Button look="ghost" size="sm" disabled={saving} onClick={cancel}>
            Cancel
          </Button>
        </>
      )}
    </span>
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
      className="flex flex-wrap items-end gap-3 border-t border-line bg-bg/50 px-4 py-4 sm:px-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (!rule || !chosenFile) return;
        void onAdd({ ...rule, file: chosenFile }, `Added. ${label} now reads ${chosenFile}.`).then(
          (added) => added && setWho(""),
        );
      }}
    >
      <label className="flex min-w-0 flex-col gap-1">
        <span className="text-xs font-medium text-muted">Give a tool or a machine a different file</span>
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
        <span className="text-xs font-medium text-muted">File it reads</span>
        <select value={chosenFile} onChange={(event) => setFile(event.target.value)} className={fieldLook}>
          {files.map((each) => (
            <option key={each}>{each}</option>
          ))}
        </select>
      </label>
      <Button type="submit" icon={Plus} disabled={!rule || hangar.busy}>
        Add exception
      </Button>
    </form>
  );
}
