import { CircleAlert, Plus, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { Link } from "react-router";
import type { CreateEnvironmentRequest, Environment, Target } from "../api/contract";
import { KindBadge } from "../targets/KindIcon";
import { Button } from "../ui/Button";
import { Checkbox } from "../ui/Checkbox";
import { Field } from "../ui/Field";
import { Input } from "../ui/Input";
import { SegmentedControl } from "../ui/SegmentedControl";
import { placeOf } from "./environment";
import styles from "./EnvironmentForm.module.css";

type Ring = { key: number; name: string; targetIds: string[] };
type Window = { key: number; name: string; from: string; to: string; zone: string };

let nextKey = 0;
const key = () => nextKey++;

/** Templates a new environment can start from, matching the first release-path levels. */
export const templates = {
  blank: { label: "Blank", request: { name: "", groups: [], requires: [], approval: null, freezeWindows: [] } },
  staging: { label: "Like staging", request: { name: "staging", groups: [], requires: [], approval: null, freezeWindows: [] } },
  production: {
    label: "Like production",
    request: {
      name: "production",
      groups: [
        { name: "ring-1", targetIds: [] },
        { name: "ring-2", targetIds: [] },
      ],
      requires: ["staging"],
      approval: { by: ["release-managers"] },
      freezeWindows: [{ name: "Weekend freeze", from: "Fri 18:00", to: "Mon 08:00", zone: "UTC" }],
    },
  },
} satisfies Record<string, { label: string; request: CreateEnvironmentRequest }>;

export type TemplateName = keyof typeof templates;

type EnvironmentFormProps = {
  /** Set when editing: the name is fixed and the template choice is hidden. */
  editing: Environment | null;
  initial: CreateEnvironmentRequest;
  environments: Environment[];
  targets: Target[];
  submitLabel: string;
  onSubmit: (request: CreateEnvironmentRequest) => Promise<void>;
  /** Where Cancel goes. */
  cancelTo: string;
  onTemplate?: (template: TemplateName) => void;
  template?: TemplateName;
};

/** The whole spec of an environment on one page: name, targets by ring, and the rules. */
export function EnvironmentForm({ editing, initial, environments, targets, submitLabel, onSubmit, cancelTo, onTemplate, template }: EnvironmentFormProps) {
  const [name, setName] = useState(initial.name);
  const [rings, setRings] = useState<Ring[]>(() =>
    initial.groups.length > 0 ? initial.groups.map((g) => ({ key: key(), ...g })) : [{ key: key(), name: "", targetIds: [] }],
  );
  const [requires, setRequires] = useState(initial.requires.filter((r) => environments.some((e) => e.name === r)));
  const [approval, setApproval] = useState(initial.approval !== null);
  const [approvers, setApprovers] = useState(initial.approval?.by.join(", ") ?? "");
  const [windows, setWindows] = useState<Window[]>(initial.freezeWindows.map((w) => ({ key: key(), ...w })));
  const [failure, setFailure] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  const self = editing?.name ?? name;
  // An environment that already requires this one can't also come before it.
  const others = environments.filter((e) => e.name !== editing?.name && !e.requires.includes(self));
  const takenBy = (targetId: string) => {
    const placed = placeOf(environments, targetId);
    return placed && placed.environment.name !== editing?.name ? placed.environment.name : null;
  };
  const available = targets.filter((t) => takenBy(t.id) === null);
  const takenCounts = new Map<string, number>();
  for (const t of targets) {
    const env = takenBy(t.id);
    if (env) takenCounts.set(env, (takenCounts.get(env) ?? 0) + 1);
  }
  const hidden = [...takenCounts].map(([env, count]) => `${count} in ${env}`);
  const split = rings.length > 1;

  function ringOf(targetId: string): number | undefined {
    return rings.find((r) => r.targetIds.includes(targetId))?.key;
  }

  /** Puts a target in one ring, or in none. */
  function place(targetId: string, ringKey: number | null) {
    setRings(rings.map((r) => ({ ...r, targetIds: r.key === ringKey ? [...r.targetIds.filter((t) => t !== targetId), targetId] : r.targetIds.filter((t) => t !== targetId) })));
  }

  function splitIntoRings() {
    setRings([
      { ...rings[0], name: "ring-1" },
      { key: key(), name: "ring-2", targetIds: [] },
    ]);
  }

  function removeRing(ringKey: number) {
    const rest = rings.filter((r) => r.key !== ringKey);
    const removed = rings.find((r) => r.key === ringKey);
    // Its targets move to the first ring rather than silently leaving the environment.
    const merged = rest.map((r, i) => (i === 0 ? { ...r, targetIds: [...r.targetIds, ...(removed?.targetIds ?? [])] } : r));
    setRings(merged.length === 1 ? [{ ...merged[0], name: "" }] : merged);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    setPending(true);
    setFailure(null);
    try {
      await onSubmit({
        name: self.trim(),
        groups: rings.map((r) => ({ name: split ? r.name.trim() : self.trim(), targetIds: r.targetIds })),
        requires,
        approval: approval ? { by: approvers.split(",").map((a) => a.trim()).filter(Boolean) } : null,
        freezeWindows: windows.map(({ key: _, ...w }) => ({ ...w, name: w.name.trim(), from: w.from.trim(), to: w.to.trim(), zone: w.zone.trim() })),
      });
    } catch (error) {
      setFailure(error instanceof Error ? error.message : String(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <form className={styles.form} onSubmit={(e) => void submit(e)} noValidate>
      {!editing && onTemplate && template && (
        <div className={styles.block}>
          <span className={styles.label}>Start from</span>
          <SegmentedControl
            aria-label="Start from a template"
            value={template}
            onValueChange={(next) => onTemplate(next as TemplateName)}
            options={Object.entries(templates).map(([value, t]) => ({ value, label: t.label }))}
          />
        </div>
      )}

      {!editing && (
        <Field label="Name" hint="Release paths refer to it by this name.">
          <Input mono value={name} autoFocus placeholder="staging" onChange={(e) => setName(e.target.value.toLowerCase())} />
        </Field>
      )}

      <section className={styles.section} aria-labelledby="form-targets">
        <div className={styles.sectionHead}>
          <h2 id="form-targets" className={styles.heading}>
            Targets
          </h2>
          {!split && (
            <Button type="button" variant="ghost" size="sm" onClick={splitIntoRings}>
              <Plus aria-hidden="true" /> Split into rings
            </Button>
          )}
        </div>

        {split && (
          <div className={styles.rings}>
            {rings.map((ring, i) => (
              <span key={ring.key} className={styles.ring}>
                <span className={styles.order}>{i + 1}</span>
                <Input
                  mono
                  aria-label={`Name of ring ${i + 1}`}
                  value={ring.name}
                  onChange={(e) => setRings(rings.map((r) => (r.key === ring.key ? { ...r, name: e.target.value.toLowerCase() } : r)))}
                />
                <Button type="button" variant="ghost" size="sm" iconOnly aria-label={`Remove ${ring.name || `ring ${i + 1}`}`} onClick={() => removeRing(ring.key)}>
                  <X aria-hidden="true" />
                </Button>
              </span>
            ))}
            <Button type="button" variant="ghost" size="sm" onClick={() => setRings([...rings, { key: key(), name: `ring-${rings.length + 1}`, targetIds: [] }])}>
              <Plus aria-hidden="true" /> Add ring
            </Button>
          </div>
        )}

        {available.length === 0 ? (
          <p className={styles.note}>
            Every connected target is already in an environment. <Link to="/targets/connect">Connect a target</Link>, or move one out of its
            environment first.
          </p>
        ) : (
          <ul className={styles.targets}>
            {available.map((target) => {
              const ring = ringOf(target.id);
              return (
                <li key={target.id} className={styles.target}>
                  <Checkbox
                    label={target.name}
                    note={target.location}
                    checked={ring !== undefined}
                    onCheckedChange={(on) => place(target.id, on ? (rings[0]?.key ?? null) : null)}
                  />
                  <KindBadge kind={target.kind} className={styles.kind} />
                  {split && ring !== undefined && (
                    <SegmentedControl
                      size="sm"
                      aria-label={`Ring for ${target.name}`}
                      value={String(ring)}
                      onValueChange={(next) => place(target.id, Number(next))}
                      options={rings.map((r, i) => ({ value: String(r.key), label: r.name || `ring ${i + 1}` }))}
                    />
                  )}
                </li>
              );
            })}
          </ul>
        )}
        {hidden.length > 0 && <p className={styles.note}>Not shown: targets already in another environment ({hidden.join(", ")}).</p>}
      </section>

      <section className={styles.section} aria-labelledby="form-rules">
        <h2 id="form-rules" className={styles.heading}>
          Rules
        </h2>

        <div className={styles.block}>
          <span className={styles.label}>Must succeed first in</span>
          {others.length === 0 ? (
            <p className={styles.note}>No other environments yet.</p>
          ) : (
            <div className={styles.inline}>
              {others.map((e) => (
                <Checkbox
                  key={e.name}
                  label={e.name}
                  checked={requires.includes(e.name)}
                  onCheckedChange={(on) => setRequires(on ? [...requires, e.name] : requires.filter((r) => r !== e.name))}
                />
              ))}
            </div>
          )}
        </div>

        <div className={styles.block}>
          <Checkbox label="Needs approval before a release enters" checked={approval} onCheckedChange={setApproval} />
          {approval && (
            <Field label="Approved by" hint="Groups or people, separated by commas. Any one of them can approve.">
              <Input value={approvers} placeholder="release-managers" onChange={(e) => setApprovers(e.target.value)} />
            </Field>
          )}
        </div>

        <div className={styles.block}>
          <span className={styles.label}>Freeze windows</span>
          {windows.length === 0 && <p className={styles.note}>None. Releases can enter at any time.</p>}
          {windows.map((w) => {
            const set = (change: Partial<Window>) => setWindows(windows.map((x) => (x.key === w.key ? { ...x, ...change } : x)));
            return (
              <div key={w.key} className={styles.window}>
                <Input aria-label="Window name" value={w.name} placeholder="Weekend freeze" onChange={(e) => set({ name: e.target.value })} />
                <Input mono aria-label="From" value={w.from} placeholder="Fri 18:00" onChange={(e) => set({ from: e.target.value })} />
                <span className={styles.to}>to</span>
                <Input mono aria-label="To" value={w.to} placeholder="Mon 08:00" onChange={(e) => set({ to: e.target.value })} />
                <Input mono aria-label="Time zone" value={w.zone} placeholder="Europe/Berlin" onChange={(e) => set({ zone: e.target.value })} />
                <Button type="button" variant="ghost" size="sm" iconOnly aria-label={`Remove ${w.name || "this window"}`} onClick={() => setWindows(windows.filter((x) => x.key !== w.key))}>
                  <X aria-hidden="true" />
                </Button>
              </div>
            );
          })}
          <div>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setWindows([...windows, { key: key(), name: "", from: "Fri 18:00", to: "Mon 08:00", zone: "UTC" }])}
            >
              <Plus aria-hidden="true" /> Add a freeze window
            </Button>
          </div>
        </div>
      </section>

      {editing && <p className={styles.note}>Adding a target or a rule applies at once. Removing one waits for another person to approve.</p>}

      {failure !== null && (
        <p className={styles.error} role="alert">
          <CircleAlert aria-hidden="true" className={styles.errorIcon} />
          {failure}
        </p>
      )}

      <div className={styles.actions}>
        <Button asChild variant="ghost">
          <Link to={cancelTo}>Cancel</Link>
        </Button>
        <Button type="submit" variant="neutral" loading={pending}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}
