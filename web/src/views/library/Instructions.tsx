import { Plus } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { planInstructions, tools } from "../../api/client";
import { Page } from "../../components/Page";
import { Button, cx, fieldLook } from "../../components/ui";
import { href, useHangar } from "../../lib/hangar";
import { machineName, parseSelector, plural, targetLabel, toolNames } from "../../lib/words";
import { formActions, inlineLink, revealForm } from "./parts";

type Draft = {
  id: string;
  file: string;
  head: string;
  overrides: Record<string, string>;
  original?: string;
  adding?: boolean;
  remove?: boolean;
};

const selectLook = cx(fieldLook, "w-full min-w-0 scroll-mb-20");
const labelLook = "flex min-w-0 flex-col gap-1 text-sm font-medium";
const savedMessage = "Saved. Rules apply at the next sync.";

export function Instructions() {
  const hangar = useHangar();
  const { act, busy, overview } = hangar;
  const { assignment, instructions } = overview.library;
  const [draft, setDraft] = useState<Draft | null>(null);
  const [savedHead, setSavedHead] = useState<string>();
  const [showAll, setShowAll] = useState(false);
  // Overview.head is abbreviated. Compare the full commit the dashboard reviewed.
  const head = overview.history[0]?.commit;
  const showSaved = savedHead && savedHead === head;
  function start(id: string, original?: string) {
    setSavedHead(undefined);
    setDraft({ id, original, file: original ?? "", adding: !id, head: head ?? "", overrides: {} });
  }
  const rules = [
    { id: "default", label: "Default for all tools", file: assignment.default },
    ...tools.flatMap((tool) => {
      const file = assignment.tool[tool];
      return file ? [{ id: `tool:${tool}`, label: `${toolNames[tool]} on every machine`, file }] : [];
    }),
    ...Object.entries(assignment.machine).map(([key, file]) => ({
      id: `machine:${key}`, label: `Every tool on ${machineName(key, hangar)}`, file,
    })),
    ...Object.entries(assignment.target).map(([key, file]) => ({
      id: `target:${key}`, label: targetLabel(key, hangar), file,
    })),
  ];
  const groups = [
    {
      label: "One machine",
      options: overview.machines.map(({ id, name }) => ({ id: `machine:${id}`, label: `Every tool on ${name}` })),
    },
    {
      label: "One tool on every machine",
      options: tools.map((tool) => ({ id: `tool:${tool}`, label: `${toolNames[tool]} on every machine` })),
    },
    {
      label: "One tool on one machine",
      options: [...hangar.targets.keys()].map((id) => ({ id: `target:${id}`, label: targetLabel(id, hangar) })),
    },
  ];
  const choices = groups.flatMap((group) => group.options);
  const existing = rules.find((rule) => rule.id === draft?.id);
  const adding = draft?.adding;
  const stale = draft && (!head || head !== draft.head || existing?.file !== draft.original ||
    (draft.id && !existing && !choices.some((option) => option.id === draft.id)));
  const selection = draft?.id === "default" ? { scope: "default" as const, key: "" } : parseSelector(draft?.id ?? "");
  const available = (name: string) => instructions.some(({ file }) => file === name);
  const edit = draft && selection && !stale && (draft.remove || (available(draft.file) && draft.file !== existing?.file))
    ? { ...selection, file: draft.remove ? null : draft.file, head: draft.head, overrides: draft.overrides }
    : undefined;
  const { planned, targets } = planInstructions(overview, edit);
  const conflicts = targets.filter((row) => row.needsChoice);
  const fixing = selection?.scope === "target"
    ? targets.find((row) => row.target.id === selection.key && row.before === null)
    : undefined;
  const blockedRemoval = draft?.remove && targets.find((row) => row.affected && row.file === null);
  const canSave = edit && !busy && !hangar.offline && !blockedRemoval && conflicts.every(({ file }) => file && available(file));
  const results = targets.map((row) => {
    const { target, file, before } = row;
    const changed = file !== before;
    const behind = file !== (target.instructions ?? "");
    const own = (target.own ?? target.kept).some((item) => item.startsWith("instructions/"));
    const special = own || changed || behind || file !== planned.default || !file || !available(file) || !!planned.target[target.id];
    return { ...row, label: targetLabel(target.id, hangar), changed, behind, own, special };
  });
  const exceptions = results.filter((row) => row.special);
  const defaults = results.filter((row) => !row.special);
  const visible = showAll ? [...exceptions, ...defaults] : exceptions;
  const editor = useRef<HTMLFormElement>(null);
  useLayoutEffect(() => {
    revealForm(editor.current);
  }, [!!draft, conflicts.length, draft?.remove]);

  const save = async () => {
    if (!edit || !canSave) return;
    const saved = await act((api) => api.assignInstructions(edit), (next) => {
      setSavedHead(next.history[0]?.commit);
      return { quiet: savedMessage };
    });
    if (saved) setDraft(null);
  };
  function question(id: string) {
    const ref = hangar.targets.get(id);
    return (
      <span>
        Which file should {ref ? <>{ref.target.name} on <span className="inline-block max-w-full">{ref.machine.name}</span></> : id} read?
      </span>
    );
  }
  function fileOptions(tool?: string, local?: string) {
    const rank = (file: string) => file === tool ? 0 : file === local ? 1 : 2;
    const files = tool && local ? instructions.toSorted((a, b) => rank(a.file) - rank(b.file)) : instructions;
    return (
      <>
        <option value="" disabled>{tool && local ? "Choose a file before saving" : "Choose a file"}</option>
        {files.map(({ file }) => <option key={file}>{file}</option>)}
      </>
    );
  }

  return (
    <Page tab="library" title="Who reads what" intro="A rule for one tool on one machine takes priority.">
      {!instructions.length ? <p><a className={inlineLink} href={href("library", "add")}>Add an instructions file</a> before setting rules.</p> : (
        <div className="space-y-6">
          {draft ? (
            <form ref={editor} className="space-y-3 border-y border-line pt-3"
              onSubmit={(event) => { event.preventDefault(); void save(); }}>
              <h2 className="font-semibold">{adding || fixing ? "New rule" : existing?.label ?? choices.find(({ id }) => id === draft.id)?.label}</h2>
              {stale && <p role="alert">The library changed. Cancel and review the latest rules before saving.</p>}
              {draft.remove ? (
                blockedRemoval ? (
                  <p role="alert">The tool rule uses {blockedRemoval.tool} and the machine rule uses {blockedRemoval.local}. Change one of those rules before removing this one.</p>
                ) : <p>Remove this rule? {draft.original} stays in the library.</p>
              ) : (
                <div className="grid gap-2 sm:grid-cols-2 sm:gap-3">
                  {adding && (
                    <label className={labelLook}>
                      Applies to
                      <select autoFocus value={draft.id} disabled={busy || !!stale} className={selectLook}
                        onChange={(event) => setDraft({ ...draft, id: event.target.value, overrides: {} })}>
                        <option value="">Choose a machine or tool</option>
                        {groups.map((group) => (
                          <optgroup key={group.label} label={group.label}>
                            {group.options.filter((option) => !rules.some((rule) => rule.id === option.id)).map(({ id, label }) => (
                              <option key={id} value={id}>{label}</option>
                            ))}
                          </optgroup>
                        ))}
                      </select>
                    </label>
                  )}
                  <label className={labelLook}>
                    {fixing ? question(fixing.target.id) : "Instructions file"}
                    <select autoFocus={!adding} value={draft.file} disabled={busy || !!stale} className={selectLook}
                      onChange={(event) => setDraft({ ...draft, file: event.target.value, overrides: {} })}>
                      {draft.file && !available(draft.file) && <option disabled value={draft.file}>{draft.file} is missing</option>}
                      {fileOptions(fixing?.tool, fixing?.local)}
                    </select>
                  </label>
                </div>
              )}
              {conflicts.map(({ target, tool, local, file }) => (
                <div key={target.id} className="grid gap-2 border-t border-line pt-3 text-sm sm:grid-cols-2 sm:items-center sm:gap-3">
                  <div>
                    <label htmlFor={target.id} className="font-medium">{question(target.id)}</label>
                    <p id={`rules-${target.id}`} className="text-muted">{file
                      ? `Saving also adds a rule for ${targetLabel(target.id, hangar)}.`
                      : `The tool rule uses ${tool}. The machine rule uses ${local}.`}</p>
                  </div>
                  <select id={target.id} aria-describedby={`rules-${target.id}`} value={file ?? ""} disabled={busy} className={selectLook} required
                    onChange={(event) => setDraft({ ...draft, overrides: { ...draft.overrides, [target.id]: event.target.value } })}>
                    {fileOptions(tool, local)}
                  </select>
                </div>
              ))}
              <div data-action-bar className={cx(formActions, "bg-panel max-sm:[&_button]:px-2!", conflicts.length > 0 && "max-sm:static")}>
                {draft.original && draft.id !== "default" && (
                  <Button look="ghost" disabled={busy || !!stale} className="mr-auto px-2!" onClick={() => setDraft({ ...draft, remove: !draft.remove, overrides: {} })}>
                    {draft.remove ? "Back" : "Remove"}
                  </Button>
                )}
                <Button disabled={busy} onClick={() => setDraft(null)}>Cancel</Button>
                {!blockedRemoval && (
                  <Button type="submit" look="primary" disabled={!canSave}>
                    {draft.remove ? "Remove rule" : "Save"}
                  </Button>
                )}
              </div>
            </form>
          ) : (
            <section ref={showSaved ? revealForm : undefined} className="space-y-2 sm:space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-lg font-semibold">Rules</h2>
                <Button icon={Plus} onClick={() => start("")}>Add rule</Button>
              </div>
              {showSaved && <p className="text-sm text-muted">{savedMessage}</p>}
              <ul className="divide-y divide-line border-y border-line">
                {rules.map((rule) => (
                  <li key={rule.id} className="flex min-h-12 items-center justify-between gap-2 py-1 sm:py-1.5">
                    <div className="min-w-0 flex-1 items-center gap-3 sm:grid sm:grid-cols-2">
                      <p className="font-medium text-balance">{rule.label}</p>
                      {available(rule.file)
                        ? <a href={href("library", `instructions/${rule.file}`)} className={inlineLink}>{rule.file}</a>
                        : <span className="text-muted">{rule.file ? `${rule.file} is missing` : "None"}</span>}
                    </div>
                    <Button look="ghost" aria-label={`Change ${rule.label}`} onClick={() => start(rule.id, rule.file)}>Change</Button>
                  </li>
                ))}
              </ul>
            </section>
          )}
          {results.length > 0 && (
            <section>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-lg font-semibold">Files by tool</h2>
                {defaults.length > 0 && (
                  <Button size="sm" look="ghost" aria-expanded={showAll} onClick={() => setShowAll(!showAll)}>
                    {showAll ? "Show fewer" : `Show all ${results.length}`}
                  </Button>
                )}
              </div>
              <ul className="divide-y divide-line text-sm">
                {visible.map(({ target, label, file, tool, local, before, changed, behind, own, affected }) => (
                  <li key={target.id} className="grid gap-x-3 py-2 sm:grid-cols-2 sm:items-baseline">
                    <p>{label}</p>
                    {file === null ? (
                      affected ? <p className="text-warn">{blockedRemoval ? "Needs this rule" : "Choose a file above"}</p> : (
                        <div>
                          <p className="text-warn">No shared instructions</p>
                          <p>The {toolNames[target.tool]} rule says {tool}. The {hangar.targets.get(target.id)?.machine.name} rule says {local}.</p>
                          {!draft && <Button size="sm" className="mt-1" aria-label={`Fix ${label}`} onClick={() => start(`target:${target.id}`)}>Fix</Button>}
                        </div>
                      )
                    ) : own ? (
                      <div>
                        <p>Uses its own instructions</p>
                        <p className="text-muted">{file ? `Rule assigns ${file}` : "No shared file assigned"}</p>
                      </div>
                    ) : (
                      <div>
                        <p className={cx(changed && "font-semibold", (!file || !available(file)) && "text-warn")}>
                          {!file ? "No shared instructions" : available(file) ? file : `${file} is missing`}
                        </p>
                        {changed ? <p className="text-muted">{before ? `Was ${before}` : "No file assigned yet"}</p>
                          : behind && <p className="text-muted">{target.instructions ? `Last reported ${target.instructions}` : "No shared file reported"}</p>}
                      </div>
                    )}
                  </li>
                ))}
              </ul>
              {!showAll && defaults.length > 0 && (
                <p className="mt-2 text-sm text-muted">
                  {plural(defaults.length, exceptions.length ? "other tool" : "tool")} {defaults.length === 1 ? "uses" : "use"} {planned.default}.
                </p>
              )}
            </section>
          )}
        </div>
      )}
    </Page>
  );
}
