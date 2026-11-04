/**
 * Sample-data stand-in for the environment API. It keeps environments in
 * memory and applies the API's rules, so the whole flow can be tried before the
 * engine exists: changes that tighten apply at once, changes that loosen wait
 * for a second person, and freezes follow their windows.
 */
import type {
  Actor,
  CreateEnvironmentRequest,
  Environment,
  EnvironmentChange,
  EnvironmentChangeResult,
  EnvironmentHistoryRecord,
  EnvironmentSpec,
  FreezeEnvironmentRequest,
  FreezeWindow,
} from "../contract";
import { at } from "./clock";
import { targetStore } from "./targetStore";

const you: Actor = { kind: "person", id: "u-you", name: "You" };
const sam: Actor = { kind: "person", id: "u-sam", name: "Sam Rivera" };
const priya: Actor = { kind: "person", id: "u-priya", name: "Priya Nair" };

type Stored = {
  name: string;
  spec: EnvironmentSpec;
  manualFreeze: Extract<Environment["freeze"], { kind: "manual" }> | null;
  changedAt: string;
  changedBy: Actor;
  pending: Omit<EnvironmentChange, "availableActions"> | null;
  history: EnvironmentHistoryRecord[];
};

const production: EnvironmentSpec = {
  groups: [
    { name: "ring-1", targetIds: ["metal/fra-dc1", "metal/ams-dc1", "cloudflare/edge"] },
    { name: "ring-2", targetIds: ["metal/iad-dc1", "metal/sin-vms", "metal/lon-vms", "metal/syd-vms"] },
  ],
  requires: ["staging"],
  approval: { by: ["release-managers"] },
  freezeWindows: [{ name: "Weekend freeze", from: "Fri 18:00", to: "Mon 08:00", zone: "Europe/Berlin" }],
};

let nextId = 100;
const id = (prefix: string) => `${prefix}-${nextId++}`;
const record = (atTime: string, by: Actor, summary: string, approvedBy: Actor | null = null): EnvironmentHistoryRecord => ({
  id: id("ch"),
  at: atTime,
  by,
  summary,
  approvedBy,
});

/** In promotion order: a Map keeps insertion order, and new environments go last. */
const store = new Map<string, Stored>([
  [
    "staging",
    {
      name: "staging",
      spec: { groups: [{ name: "staging", targetIds: ["metal/lab", "cloudflare/edge-staging"] }], requires: [], approval: null, freezeWindows: [] },
      manualFreeze: null,
      changedAt: at("2026-10-30T14:10:00Z"),
      changedBy: sam,
      pending: null,
      history: [
        record(at("2026-10-30T14:10:00Z"), sam, "Adds edge-staging"),
        record(at("2026-10-13T09:00:00Z"), priya, "Creates staging with lab"),
      ],
    },
  ],
  [
    "production",
    {
      name: "production",
      spec: production,
      manualFreeze: null,
      changedAt: at("2026-11-01T16:20:00Z"),
      changedBy: sam,
      pending: {
        id: "ch-1",
        kind: "update",
        loosens: ["Removes lon-vms, which is being decommissioned"],
        proposed: {
          ...production,
          groups: production.groups.map((g) => ({ ...g, targetIds: g.targetIds.filter((t) => t !== "metal/lon-vms") })),
        },
        requestedBy: sam,
        requestedAt: at("2026-11-03T10:20:00Z"),
      },
      history: [
        record(at("2026-11-01T16:20:00Z"), sam, "Adds syd-vms to ring-2"),
        record(at("2026-10-25T11:00:00Z"), priya, "Adds Weekend freeze"),
        record(at("2026-10-13T09:05:00Z"), priya, "Creates production: ring-1 and ring-2, after staging, approval from release-managers"),
      ],
    },
  ],
]);

// Freeze windows. The real API does this in the engine; here it's close enough to try the UI (DST edges aside).

const weekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const windowTime = /^(Mon|Tue|Wed|Thu|Fri|Sat|Sun) ([01]\d|2[0-3]):([0-5]\d)$/;

/** How far a zone's wall clock is ahead of UTC at a moment, in milliseconds. */
function zoneOffset(zone: string, moment: number): number {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: zone,
    hourCycle: "h23",
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "numeric",
    minute: "numeric",
  }).formatToParts(moment);
  const part = (type: string) => Number(parts.find((p) => p.type === type)?.value);
  const wall = Date.UTC(part("year"), part("month") - 1, part("day"), part("hour"), part("minute"));
  return wall - Math.floor(moment / 60_000) * 60_000;
}

/** The next moment a weekly "Fri 18:00" in a zone comes round, strictly after a moment. */
function nextOccurrence(when: string, zone: string, after: number): number {
  const match = windowTime.exec(when);
  if (!match) return Number.NaN;
  const offset = zoneOffset(zone, after);
  const wall = new Date(after + offset);
  const days = (weekdays.indexOf(match[1]) - wall.getUTCDay() + 7) % 7;
  let next = Date.UTC(wall.getUTCFullYear(), wall.getUTCMonth(), wall.getUTCDate() + days, Number(match[2]), Number(match[3]));
  if (next <= wall.getTime()) next += 7 * 86_400_000;
  return next - offset;
}

/** The window a moment falls in, with when it ends. */
function activeWindow(windows: FreezeWindow[], now: number): { window: FreezeWindow; until: number } | null {
  for (const window of windows) {
    const lastStart = nextOccurrence(window.from, window.zone, now) - 7 * 86_400_000;
    const end = nextOccurrence(window.to, window.zone, lastStart);
    if (lastStart <= now && now < end) return { window, until: end };
  }
  return null;
}

function view(stored: Stored): Environment {
  const now = Date.now();
  if (stored.manualFreeze?.until && Date.parse(stored.manualFreeze.until) <= now) stored.manualFreeze = null;
  const inWindow = activeWindow(stored.spec.freezeWindows, now);
  const freeze: Environment["freeze"] =
    stored.manualFreeze ?? (inWindow && { kind: "window", window: inWindow.window.name, until: new Date(inWindow.until).toISOString() });
  const next = stored.spec.freezeWindows
    .map((w) => ({ window: w.name, startsAt: nextOccurrence(w.from, w.zone, now) }))
    .sort((a, b) => a.startsAt - b.startsAt)[0];

  return {
    ...stored.spec,
    name: stored.name,
    status: freeze ? "frozen" : "open",
    freeze,
    nextFreeze: next ? { window: next.window, startsAt: new Date(next.startsAt).toISOString() } : null,
    changedAt: stored.changedAt,
    changedBy: stored.changedBy,
    pendingChange: stored.pending && {
      ...stored.pending,
      availableActions: stored.pending.requestedBy.id === you.id ? ["withdraw"] : ["approve", "reject"],
    },
    // While a change waits, nothing else may change its spec; a freeze is still allowed.
    availableActions: [
      ...(stored.pending ? [] : (["edit", "delete"] as const)),
      ...(stored.manualFreeze ? (["unfreeze"] as const) : freeze ? [] : (["freeze"] as const)),
    ],
  };
}

// Validation and change detection: what the API checks before it accepts a spec.

const namePattern = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/;
const targetName = (targetId: string) => targetStore.get(targetId)?.name ?? targetId;

function validate(name: string, spec: EnvironmentSpec): void {
  if (!namePattern.test(name)) throw new Error("Use lowercase letters, digits and hyphens for the name, for example staging.");
  if (spec.groups.length === 0 || spec.groups.every((g) => g.targetIds.length === 0)) throw new Error("Add at least one target.");

  const groupNames = new Set<string>();
  const seen = new Set<string>();
  for (const group of spec.groups) {
    if (!namePattern.test(group.name)) throw new Error(`Name every ring with lowercase letters, digits and hyphens, for example ring-1.`);
    if (groupNames.has(group.name)) throw new Error(`Two rings are called ${group.name}. Give each its own name.`);
    groupNames.add(group.name);
    if (group.targetIds.length === 0) throw new Error(`${group.name} has no targets. Add one or remove the ring.`);
    for (const targetId of group.targetIds) {
      if (!targetStore.get(targetId)) throw new Error(`There's no target ${targetId}.`);
      if (seen.has(targetId)) throw new Error(`${targetName(targetId)} is in two rings. A target belongs to one.`);
      seen.add(targetId);
      const elsewhere = [...store.values()].find((e) => e.name !== name && e.spec.groups.some((g) => g.targetIds.includes(targetId)));
      if (elsewhere) throw new Error(`${targetName(targetId)} is already in ${elsewhere.name}. A target belongs to one environment.`);
    }
  }

  for (const required of spec.requires) {
    if (required === name) throw new Error("An environment can't require itself.");
    const other = store.get(required);
    if (!other) throw new Error(`There's no environment ${required} to require.`);
    if (other.spec.requires.includes(name)) throw new Error(`${required} already requires ${name}, so ${name} can't require ${required}.`);
  }

  if (spec.approval && spec.approval.by.length === 0) throw new Error("Say who approves, or turn approval off.");

  for (const window of spec.freezeWindows) {
    if (window.name.trim() === "") throw new Error("Name every freeze window, for example Weekend freeze.");
    if (!windowTime.test(window.from) || !windowTime.test(window.to)) {
      throw new Error(`Write ${window.name || "the window"}'s times as a day and a 24-hour time, for example Fri 18:00.`);
    }
    try {
      new Intl.DateTimeFormat("en", { timeZone: window.zone });
    } catch {
      throw new Error(`${window.zone} isn't a time zone. Use a name like Europe/Berlin or UTC.`);
    }
  }
}

const hasRules = (spec: EnvironmentSpec) => spec.approval !== null || spec.requires.length > 0 || spec.freezeWindows.length > 0;
const sameWindow = (a: FreezeWindow, b: FreezeWindow) => a.from === b.from && a.to === b.to && a.zone === b.zone;

/** Every difference between two specs in words, marking the ones that loosen the rules. */
function differences(before: EnvironmentSpec, after: EnvironmentSpec): { text: string; loosens: boolean }[] {
  const changes: { text: string; loosens: boolean }[] = [];
  const groupOf = (spec: EnvironmentSpec, targetId: string) => spec.groups.find((g) => g.targetIds.includes(targetId))?.name;
  const named = after.groups.length > 1;

  for (const targetId of new Set([...before.groups, ...after.groups].flatMap((g) => g.targetIds))) {
    const was = groupOf(before, targetId);
    const now = groupOf(after, targetId);
    const target = targetName(targetId);
    if (!was && now) changes.push({ text: named ? `Adds ${target} to ${now}` : `Adds ${target}`, loosens: false });
    else if (was && !now) changes.push({ text: `Removes ${target}`, loosens: hasRules(before) });
    else if (was !== now && named) changes.push({ text: `Moves ${target} to ${now}`, loosens: false });
  }
  const groupsBefore = before.groups.map((g) => g.name).join(", ");
  const groupsAfter = after.groups.map((g) => g.name).join(", ");
  if (groupsBefore !== groupsAfter && named) changes.push({ text: `Sets the rings to ${groupsAfter}`, loosens: false });

  for (const r of after.requires.filter((r) => !before.requires.includes(r))) changes.push({ text: `Requires ${r} first`, loosens: false });
  for (const r of before.requires.filter((r) => !after.requires.includes(r))) changes.push({ text: `No longer requires ${r}`, loosens: true });

  const approvers = (spec: EnvironmentSpec) => spec.approval?.by.join(", ") ?? "";
  if (!before.approval && after.approval) changes.push({ text: `Needs approval from ${approvers(after)}`, loosens: false });
  else if (before.approval && !after.approval) changes.push({ text: "Removes the approval", loosens: true });
  else if (approvers(before) !== approvers(after)) changes.push({ text: `Changes who approves to ${approvers(after)}`, loosens: true });

  for (const w of after.freezeWindows.filter((w) => !before.freezeWindows.some((b) => b.name === w.name))) {
    changes.push({ text: `Adds ${w.name}`, loosens: false });
  }
  for (const w of before.freezeWindows) {
    const now = after.freezeWindows.find((a) => a.name === w.name);
    if (!now) changes.push({ text: `Removes ${w.name}`, loosens: true });
    else if (!sameWindow(w, now)) changes.push({ text: `Changes ${w.name} to ${now.from} to ${now.to}, ${now.zone}`, loosens: true });
  }
  return changes;
}

// The store.

function find(name: string): Stored {
  const stored = store.get(name);
  if (!stored) throw new Error(`There's no environment ${name}.`);
  return stored;
}

function ensureNoPending(stored: Stored): void {
  if (stored.pending) throw new Error("A change is already waiting for approval. Approve, reject or withdraw it first.");
}

function apply(stored: Stored, spec: EnvironmentSpec, summary: string, approvedBy: Actor | null, by: Actor): void {
  stored.spec = spec;
  stored.changedAt = new Date().toISOString();
  stored.changedBy = by;
  stored.history.unshift(record(stored.changedAt, by, summary, approvedBy));
}

export const environmentStore = {
  list(): Environment[] {
    return [...store.values()].map(view);
  },

  get(name: string): Environment | null {
    const stored = store.get(name);
    return stored ? view(stored) : null;
  },

  history(name: string): EnvironmentHistoryRecord[] {
    return store.get(name)?.history ?? [];
  },

  create(request: CreateEnvironmentRequest): Environment {
    if (store.has(request.name)) throw new Error(`There's already an environment called ${request.name}.`);
    const { name, ...spec } = request;
    validate(name, spec);
    const created: Stored = { name, spec, manualFreeze: null, changedAt: "", changedBy: you, pending: null, history: [] };
    apply(created, spec, `Creates ${name}`, null, you);
    store.set(name, created);
    return view(created);
  },

  update(name: string, spec: EnvironmentSpec): EnvironmentChangeResult {
    const stored = find(name);
    ensureNoPending(stored);
    validate(name, spec);
    const changes = differences(stored.spec, spec);
    if (changes.length === 0) throw new Error("Nothing changed.");
    const loosens = changes.filter((c) => c.loosens).map((c) => c.text);
    if (loosens.length > 0) {
      stored.pending = { id: id("ch"), kind: "update", loosens, proposed: spec, requestedBy: you, requestedAt: new Date().toISOString() };
      return { environment: view(stored), pendingChange: view(stored).pendingChange };
    }
    apply(stored, spec, changes.map((c) => c.text).join(" · "), null, you);
    return { environment: view(stored), pendingChange: null };
  },

  remove(name: string): EnvironmentChangeResult {
    const stored = find(name);
    ensureNoPending(stored);
    const dependent = [...store.values()].find((e) => e.spec.requires.includes(name));
    if (dependent) throw new Error(`${dependent.name} requires ${name}. Remove that rule first.`);
    if (hasRules(stored.spec)) {
      stored.pending = {
        id: id("ch"),
        kind: "delete",
        loosens: [`Deletes ${name} and its rules`],
        proposed: null,
        requestedBy: you,
        requestedAt: new Date().toISOString(),
      };
      return { environment: view(stored), pendingChange: view(stored).pendingChange };
    }
    store.delete(name);
    return { environment: null, pendingChange: null };
  },

  /** Approving applies the change as the person who asked for it, recording who approved. */
  approve(name: string): Environment | null {
    const stored = find(name);
    const change = stored.pending;
    if (!change) throw new Error("Nothing is waiting for approval.");
    if (change.requestedBy.id === you.id) throw new Error("Someone else has to approve your change.");
    stored.pending = null;
    if (change.kind === "delete" || !change.proposed) {
      store.delete(name);
      return null;
    }
    apply(stored, change.proposed, change.loosens.join(" · "), you, change.requestedBy);
    return view(stored);
  },

  reject(name: string): Environment {
    const stored = find(name);
    if (!stored.pending) throw new Error("Nothing is waiting for approval.");
    stored.history.unshift(record(new Date().toISOString(), you, `Rejects ${stored.pending.requestedBy.name}'s change: ${stored.pending.loosens.join(" · ")}`));
    stored.pending = null;
    return view(stored);
  },

  withdraw(name: string): Environment {
    const stored = find(name);
    if (stored.pending?.requestedBy.id !== you.id) throw new Error("Only the person who asked can withdraw a change.");
    stored.pending = null;
    return view(stored);
  },

  freeze(name: string, request: FreezeEnvironmentRequest): Environment {
    const stored = find(name);
    stored.manualFreeze = { kind: "manual", reason: request.reason, until: request.until, by: you, at: new Date().toISOString() };
    stored.history.unshift(record(new Date().toISOString(), you, `Freezes ${name}: ${request.reason}`));
    return view(stored);
  },

  unfreeze(name: string): Environment {
    const stored = find(name);
    stored.manualFreeze = null;
    stored.history.unshift(record(new Date().toISOString(), you, `Unfreezes ${name}`));
    return view(stored);
  },
};
