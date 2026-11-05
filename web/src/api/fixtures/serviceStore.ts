/**
 * Sample-data stand-in for the service API. It keeps services in memory, reads
 * "repos" from a pretend GitLab connection, and plays a new service's first
 * sync forward by elapsed time, so the add flow can be tried end to end.
 */
import type {
  Actor,
  AddServiceRequest,
  AddServiceResponse,
  GitConnection,
  GitRepo,
  PathEntry,
  PlannedGate,
  PlannedStage,
  RolloutSpec,
  Service,
  ServiceDraft,
  WorkloadType,
} from "../contract";
import { at } from "./clock";
import { environmentStore } from "./environmentStore";
import { targetStore } from "./targetStore";

const serverUrl = "https://ras.acme.internal";
const gitlabUrl = "https://gitlab.acme.internal";
const gitlabWebhook: Actor = { kind: "system", id: "gitlab", name: "GitLab webhook" };
const ci: Actor = { kind: "pipeline", id: "ci", name: "CI" };

const connection: GitConnection = {
  id: "gitlab-acme",
  provider: "gitlab",
  url: gitlabUrl,
  account: "acme",
  scopes: ["read_api", "read_repository"],
  connectedAt: at("2026-10-13T08:30:00Z"),
};

/** What the pretend GitLab holds: each repo, and the release.ras.yaml at its root if it has one. */
const repos: (GitRepo & { draft: ServiceDraft | null })[] = [
  ["checkout-api", "systemd", "payments-team"],
  ["search-api", "systemd", "search-team"],
  ["payments", "systemd", "payments-team"],
  ["edge-router", "worker", "edge-team"],
  ["billing-worker", "worker", "billing-team"],
  ["notifications", null, null],
].map(([name, runs, owner]) => ({
  name: `acme/${name}`,
  url: `${gitlabUrl}/acme/${name}`,
  releaseFile: runs ? { path: "release.ras.yaml", service: name as string, runs: runs as Service["runs"] } : null,
  draft: runs ? { id: name as string, runs: runs as Service["runs"], owner, path: ["staging", "production"] } : null,
}));

type Stored = Omit<Service, "stages">;

function seeded(
  id: string,
  runs: Service["runs"],
  owner: string,
  connected: Service["connection"],
  repoUrl: string,
  placement: { staging: string[]; production: string[] },
  path: PathEntry[],
  syncedAt: string,
  releaseOn: Service["releaseOn"] = "manual",
): Stored {
  const commit = Math.abs([...id].reduce((h, c) => (h * 31 + c.charCodeAt(0)) | 0, 7)).toString(16).padStart(7, "0").slice(0, 7);
  return {
    id,
    runs,
    owner,
    repo: { name: repoUrl.split("/").slice(-2).join("/"), url: repoUrl, path: "/" },
    connection: connected,
    sync: {
      file: "release.ras.yaml",
      commit,
      fileUrl: connected === "gitlab" ? `${repoUrl}/-/blob/${commit}/release.ras.yaml` : `${repoUrl}/blob/${commit}/release.ras.yaml`,
      at: syncedAt,
      by: connected === "gitlab" ? gitlabWebhook : ci,
    },
    rejected: null,
    releaseOn,
    path,
    placement: [
      { environment: "staging", targetIds: placement.staging },
      { environment: "production", targetIds: placement.production },
    ],
    status: "ready",
    availableActions: ["place"],
  };
}

const minutes = (n: number) => n * 60;
const entry = (environment: string, more: Partial<PathEntry> = {}): PathEntry => ({ environment, rollout: null, checks: [], gates: [], ...more });

const store = new Map<string, Stored>(
  [
    seeded(
      "checkout-api",
      "systemd",
      "payments-team",
      "gitlab",
      `${gitlabUrl}/acme/checkout-api`,
      { staging: ["metal/lab"], production: ["metal/fra-dc1", "metal/ams-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/lon-vms"] },
      [
        entry("staging", { gates: [{ kind: "tests", job: "smoke-tests" }] }),
        entry("production", {
          rollout: { strategy: "canary", steps: [10, 50, 100], holdSeconds: minutes(10) },
          checks: [
            { name: "HTTP 5xx rate", source: "ras-agent", limit: "< 1%", query: null },
            { name: "p95 latency", source: "ras-agent", limit: "< +20% vs stable", query: null },
          ],
          gates: [
            { kind: "soak", seconds: minutes(60) },
            { kind: "approval", by: ["release-managers"] },
          ],
        }),
      ],
      at("2026-11-03T07:40:00Z"),
    ),
    {
      ...seeded(
        "web-frontend",
        "systemd",
        "web-team",
        "ci",
        "https://github.com/acme/web-frontend",
        { staging: ["metal/lab"], production: ["metal/fra-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/syd-vms"] },
        [
          entry("staging", { gates: [{ kind: "tests", job: "e2e" }] }),
          entry("production", {
            rollout: { strategy: "canary", steps: [25, 50, 100], holdSeconds: minutes(15) },
            checks: [{ name: "HTTP 5xx rate", source: "ras-agent", limit: "< 1%", query: null }],
          }),
        ],
        at("2026-11-03T09:55:00Z"),
        "push",
      ),
      rejected: {
        commit: "c81f0e2",
        at: at("2026-11-03T10:31:00Z"),
        reason: "production asks for blue-green, which a systemd service can't run: hosts have no load balancer to switch traffic at once. Use rolling or canary.",
      },
    },
    seeded(
      "search-api",
      "systemd",
      "search-team",
      "gitlab",
      `${gitlabUrl}/acme/search-api`,
      { staging: ["metal/lab"], production: ["metal/fra-dc1", "metal/ams-dc1", "metal/iad-dc1", "metal/sin-vms"] },
      [
        entry("staging"),
        entry("production", {
          rollout: { strategy: "canary", steps: [5, 25, 100], holdSeconds: minutes(15) },
          checks: [
            {
              name: "search p99 latency",
              source: "prometheus",
              limit: "< 300ms",
              query: 'histogram_quantile(0.99, sum(rate(search_request_seconds_bucket{version="$candidate"}[5m])) by (le))',
            },
          ],
          gates: [{ kind: "soak", seconds: minutes(30) }],
        }),
      ],
      at("2026-11-02T16:10:00Z"),
    ),
    seeded(
      "payments",
      "systemd",
      "payments-team",
      "gitlab",
      `${gitlabUrl}/acme/payments`,
      { staging: ["metal/lab"], production: ["metal/fra-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/lon-vms", "metal/syd-vms"] },
      [
        entry("staging", { gates: [{ kind: "tests", job: "payments-contract" }] }),
        entry("production", {
          rollout: { strategy: "canary", steps: [10, 25, 50, 100], holdSeconds: minutes(15) },
          checks: [
            { name: "HTTP 5xx rate", source: "ras-agent", limit: "< 0.5%", query: null },
            { name: "payment failures", source: "prometheus", limit: "< 0.2%", query: 'sum(rate(payment_failed_total{version="$candidate"}[5m])) / sum(rate(payment_total{version="$candidate"}[5m]))' },
          ],
          gates: [
            { kind: "soak", seconds: minutes(60) },
            { kind: "approval", by: ["payments-leads"] },
          ],
        }),
      ],
      at("2026-11-02T11:00:00Z"),
    ),
    seeded(
      "edge-router",
      "worker",
      "edge-team",
      "gitlab",
      `${gitlabUrl}/acme/edge-router`,
      { staging: ["cloudflare/edge-staging"], production: ["cloudflare/edge"] },
      [
        entry("staging"),
        entry("production", {
          rollout: { strategy: "canary", steps: [1, 10, 50, 100], holdSeconds: minutes(5) },
          checks: [
            { name: "error rate", source: "cloudflare", limit: "< 0.5%", query: null },
            { name: "CPU time p99", source: "cloudflare", limit: "< 50ms", query: null },
          ],
        }),
      ],
      at("2026-11-03T06:20:00Z"),
      "push",
    ),
  ].map((svc) => [svc.id, svc]),
);

/** What a stage does when the path doesn't say: hosts roll a quarter at a time, a Worker canaries by traffic. */
const defaultRollout: Record<WorkloadType, RolloutSpec> = {
  systemd: { strategy: "rolling", batchPercent: 25 },
  worker: { strategy: "canary", steps: [10, 50, 100], holdSeconds: minutes(5) },
};

/**
 * The path as RAS will run it: one stage per ring, in order. A stage waits for
 * the gates of the stage before it, and an environment's first stage also for
 * that environment's rules, which the path can add to but never remove.
 */
function plan(service: Stored): PlannedStage[] {
  const stages: PlannedStage[] = [];
  let previous: PathEntry["gates"] = [];
  for (const pathEntry of service.path) {
    const environment = environmentStore.get(pathEntry.environment);
    if (!environment) continue;
    environment.groups.forEach((group, i) => {
      const rules: PlannedGate[] =
        i === 0
          ? [
              ...(environment.requires.length > 0 ? [{ kind: "requires" as const, environments: environment.requires, from: "environment" as const }] : []),
              ...(environment.approval ? [{ kind: "approval" as const, by: environment.approval.by, from: "environment" as const }] : []),
            ]
          : [];
      stages.push({
        environment: environment.name,
        group: environment.groups.length > 1 ? group.name : null,
        rollout: pathEntry.rollout ?? defaultRollout[service.runs],
        rolloutFrom: pathEntry.rollout ? "path" : "default",
        checks: pathEntry.checks,
        gatesBefore: [...previous.map((g) => ({ ...g, from: "path" as const })), ...rules],
      });
      previous = pathEntry.gates;
    });
  }
  return stages;
}

const withPlan = (service: Stored): Service => ({ ...service, stages: plan(service) });

/** When each waiting service's first sync arrives: the commit and webhook, or the CI run. */
const syncsAt = new Map<string, number>();
const firstSyncSeconds = 8;

function playForward(service: Stored): Stored {
  const due = syncsAt.get(service.id);
  if (due === undefined || Date.now() < due) return service;
  const commit = Array.from(crypto.getRandomValues(new Uint8Array(4)), (b) => b.toString(16).padStart(2, "0")).join("").slice(0, 7);
  const synced: Stored = {
    ...service,
    sync: {
      file: "release.ras.yaml",
      commit,
      fileUrl: `${service.repo.url}/${service.connection === "gitlab" ? "-/blob" : "blob"}/${commit}/${service.repo.path === "/" ? "" : `${service.repo.path.replace(/^\/|\/$/g, "")}/`}release.ras.yaml`,
      at: new Date(due).toISOString(),
      by: service.connection === "gitlab" ? gitlabWebhook : ci,
    },
    status: "ready",
    availableActions: ["place"],
  };
  store.set(synced.id, synced);
  syncsAt.delete(synced.id);
  return synced;
}

const idPattern = /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/;

function validateDraft(draft: ServiceDraft): void {
  if (!idPattern.test(draft.id)) throw new Error("Use lowercase letters, digits and hyphens for the name, for example checkout-api.");
  if (store.has(draft.id)) throw new Error(`There's already a service called ${draft.id}.`);
  if (draft.path.length === 0) throw new Error("Choose at least one environment for its path.");
  for (const env of draft.path) {
    if (!environmentStore.get(env)) throw new Error(`There's no environment ${env}.`);
  }
}

/** The release.ras.yaml for a draft, as RAS would generate it. */
function releaseFile(draft: ServiceDraft): string {
  return [
    `service: ${draft.id}`,
    `runs: ${draft.runs}`,
    ...(draft.owner ? [`owner: ${draft.owner}`] : []),
    "release: manual   # or on-push, to release every version CI pushes from main",
    "path:",
    ...draft.path.map((env) => `  - environment: ${env}`),
    "# Rollout, checks and gates are optional per environment; RAS uses safe defaults.",
  ].join("\n");
}

function joinToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(12));
  return `rst_${Array.from(bytes, (b) => b.toString(36).padStart(2, "0")).join("").slice(0, 20)}`;
}

function waiting(draft: ServiceDraft, connected: Service["connection"], repo: Service["repo"]): Stored {
  return {
    id: draft.id,
    runs: draft.runs,
    owner: draft.owner,
    repo,
    connection: connected,
    sync: null,
    rejected: null,
    releaseOn: "manual",
    path: draft.path.map((environment) => entry(environment)),
    placement: draft.path.map((environment) => ({ environment, targetIds: [] })),
    status: "waiting-for-sync",
    availableActions: [],
  };
}

export const serviceStore = {
  list(): Service[] {
    return [...store.values()].map((svc) => withPlan(playForward(svc)));
  },

  get(id: string): Service | null {
    const service = store.get(id);
    return service ? withPlan(playForward(service)) : null;
  },

  connections(): GitConnection[] {
    return [connection];
  },

  repos(): GitRepo[] {
    return repos.map(({ draft: _, ...repo }) => repo);
  },

  add(request: AddServiceRequest): AddServiceResponse {
    const path = request.path.trim() || "/";

    if (request.connection === "gitlab") {
      const repo = repos.find((r) => r.name === request.repo);
      if (!repo) throw new Error(`RAS can't see ${request.repo} through GitLab. Check the token's access to it.`);
      const found = path === "/" ? repo.draft : null;
      if (found) {
        validateDraft(found);
        const service = waiting(found, "gitlab", { name: repo.name, url: repo.url, path });
        store.set(service.id, service);
        syncsAt.set(service.id, Date.now());
        return { service: withPlan(playForward(service)), setup: null };
      }
      if (!request.draft) throw new Error(`There's no release.ras.yaml in ${repo.name} at ${path}. Describe the service and RAS writes one for you to commit.`);
      validateDraft(request.draft);
      const service = waiting(request.draft, "gitlab", { name: repo.name, url: repo.url, path });
      store.set(service.id, service);
      syncsAt.set(service.id, Date.now() + firstSyncSeconds * 1000);
      return { service: withPlan(service), setup: { file: releaseFile(request.draft), ciJob: null, token: null, tokenExpiresAt: null } };
    }

    if (!/^https?:\/\/\S+\/\S+$/.test(request.repoUrl.trim())) throw new Error("Paste the repo's web address, for example https://github.com/acme/checkout-api.");
    validateDraft(request.draft);
    const url = request.repoUrl.trim().replace(/\/$/, "");
    const service = waiting(request.draft, "ci", { name: url.split("/").slice(-2).join("/"), url, path });
    store.set(service.id, service);
    syncsAt.set(service.id, Date.now() + firstSyncSeconds * 1000);
    const token = joinToken();
    return {
      service: withPlan(service),
      setup: {
        file: releaseFile(request.draft),
        ciJob: `ras sync --server ${serverUrl} --token "$RAS_TOKEN"${path === "/" ? "" : ` --dir ${path.replace(/^\//, "")}`}`,
        token,
        tokenExpiresAt: null,
      },
    };
  },

  /** Placement is checked here the way the API will: on the path, in the environment, and able to run the service. */
  place(id: string, placement: Service["placement"]): Service {
    const service = this.get(id);
    if (!service) throw new Error(`There's no service ${id}.`);
    if (service.status !== "ready") throw new Error(`${id} hasn't synced yet. Place it once RAS has read its release.ras.yaml.`);
    for (const entry of placement) {
      if (!service.path.some((p) => p.environment === entry.environment)) throw new Error(`${entry.environment} isn't on ${id}'s path.`);
      const environment = environmentStore.get(entry.environment);
      const members = new Set(environment?.groups.flatMap((g) => g.targetIds));
      for (const targetId of entry.targetIds) {
        const target = targetStore.get(targetId);
        if (!target) throw new Error(`There's no target ${targetId}.`);
        if (!members.has(targetId)) throw new Error(`${target.name} isn't in ${entry.environment}.`);
        if (!target.runs.includes(service.runs)) throw new Error(`${target.name} can't run a ${service.runs === "worker" ? "Worker" : "systemd service"}.`);
      }
    }
    const { stages: _, ...stored } = { ...service, placement };
    store.set(id, stored);
    return withPlan(stored);
  },
};
