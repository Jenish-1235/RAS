/**
 * Sample-data stand-in for the environment API. Environments come from
 * ras.yaml, so the only change it takes is a freeze, kept in memory so the
 * freeze flow can be tried before the engine exists.
 */
import type { Actor, Environment, FreezeEnvironmentRequest } from "../contract";
import { at } from "./clock";

const ci: Actor = { kind: "pipeline", id: "gitlab-ci", name: "gitlab-ci" };
const you: Actor = { kind: "person", id: "u-you", name: "You" };

const source: Environment["source"] = {
  path: "ras.yaml",
  commit: "a1b2c3d",
  url: "https://gitlab.acme.internal/platform/release-config/-/blob/a1b2c3d/ras.yaml",
  appliedAt: at("2026-11-03T08:40:00Z"),
  appliedBy: ci,
};

const store = new Map<string, Environment>(
  (
    [
      {
        name: "staging",
        requires: [],
        approval: null,
        freezeWindows: [],
        groups: [{ name: "staging", targetIds: ["metal/lab", "cloudflare/edge-staging"] }],
        status: "open",
        freeze: null,
        nextFreeze: null,
        source,
        availableActions: ["freeze"],
      },
      {
        name: "production",
        requires: ["staging"],
        approval: { by: ["release-managers"] },
        freezeWindows: [{ name: "Weekend freeze", from: "Fri 18:00", to: "Mon 08:00", zone: "Europe/Berlin" }],
        groups: [
          { name: "ring-1", targetIds: ["metal/fra-dc1", "metal/ams-dc1", "cloudflare/edge"] },
          { name: "ring-2", targetIds: ["metal/iad-dc1", "metal/sin-vms", "metal/lon-vms", "metal/syd-vms"] },
        ],
        status: "open",
        freeze: null,
        nextFreeze: { window: "Weekend freeze", startsAt: at("2026-11-06T17:00:00Z") },
        source,
        availableActions: ["freeze"],
      },
    ] satisfies Environment[]
  ).map((e) => [e.name, e]),
);

function update(name: string, change: (e: Environment) => Environment): Environment {
  const environment = store.get(name);
  if (!environment) throw new Error(`There's no environment ${name}.`);
  const next = change(environment);
  store.set(name, next);
  return next;
}

export const environmentStore = {
  list(): Environment[] {
    return [...store.values()];
  },

  get(name: string): Environment | null {
    return store.get(name) ?? null;
  },

  freeze(name: string, request: FreezeEnvironmentRequest): Environment {
    return update(name, (e) => ({
      ...e,
      status: "frozen",
      freeze: { kind: "manual", reason: request.reason, until: request.until, by: you, at: new Date().toISOString() },
      availableActions: ["unfreeze"],
    }));
  },

  unfreeze(name: string): Environment {
    return update(name, (e) => ({ ...e, status: "open", freeze: null, availableActions: ["freeze"] }));
  },
};
