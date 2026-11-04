/**
 * Sample-data stand-in for the service API. It keeps services in memory, reads
 * "repos" from a pretend GitLab connection, and plays a new service's first
 * sync forward by elapsed time, so the add flow can be tried end to end.
 */
import type { Actor, AddServiceRequest, AddServiceResponse, GitConnection, GitRepo, Service, ServiceDraft } from "../contract";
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

function seeded(
  id: string,
  runs: Service["runs"],
  owner: string,
  connected: Service["connection"],
  repoUrl: string,
  staging: string[],
  production: string[],
  syncedAt: string,
): Service {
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
    path: ["staging", "production"],
    placement: [
      { environment: "staging", targetIds: staging },
      { environment: "production", targetIds: production },
    ],
    status: "ready",
    availableActions: ["place"],
  };
}

const store = new Map<string, Service>(
  [
    seeded("checkout-api", "systemd", "payments-team", "gitlab", `${gitlabUrl}/acme/checkout-api`, ["metal/lab"], ["metal/fra-dc1", "metal/ams-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/lon-vms"], at("2026-11-03T07:40:00Z")),
    seeded("web-frontend", "systemd", "web-team", "ci", "https://github.com/acme/web-frontend", ["metal/lab"], ["metal/fra-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/syd-vms"], at("2026-11-03T09:55:00Z")),
    seeded("search-api", "systemd", "search-team", "gitlab", `${gitlabUrl}/acme/search-api`, ["metal/lab"], ["metal/fra-dc1", "metal/ams-dc1", "metal/iad-dc1", "metal/sin-vms"], at("2026-11-02T16:10:00Z")),
    seeded("payments", "systemd", "payments-team", "gitlab", `${gitlabUrl}/acme/payments`, ["metal/lab"], ["metal/fra-dc1", "metal/iad-dc1", "metal/sin-vms", "metal/lon-vms", "metal/syd-vms"], at("2026-11-02T11:00:00Z")),
    seeded("edge-router", "worker", "edge-team", "gitlab", `${gitlabUrl}/acme/edge-router`, ["cloudflare/edge-staging"], ["cloudflare/edge"], at("2026-11-03T06:20:00Z")),
  ].map((s) => [s.id, s]),
);

/** When each waiting service's first sync arrives: the commit and webhook, or the CI run. */
const syncsAt = new Map<string, number>();
const firstSyncSeconds = 8;

function playForward(service: Service): Service {
  const due = syncsAt.get(service.id);
  if (due === undefined || Date.now() < due) return service;
  const commit = Array.from(crypto.getRandomValues(new Uint8Array(4)), (b) => b.toString(16).padStart(2, "0")).join("").slice(0, 7);
  const synced: Service = {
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
    `path: [${draft.path.join(", ")}]`,
  ].join("\n");
}

function joinToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(12));
  return `rst_${Array.from(bytes, (b) => b.toString(36).padStart(2, "0")).join("").slice(0, 20)}`;
}

function waiting(draft: ServiceDraft, connected: Service["connection"], repo: Service["repo"]): Service {
  return {
    id: draft.id,
    runs: draft.runs,
    owner: draft.owner,
    repo,
    connection: connected,
    sync: null,
    path: draft.path,
    placement: draft.path.map((environment) => ({ environment, targetIds: [] })),
    status: "waiting-for-sync",
    availableActions: [],
  };
}

export const serviceStore = {
  list(): Service[] {
    return [...store.values()].map(playForward);
  },

  get(id: string): Service | null {
    const service = store.get(id);
    return service ? playForward(service) : null;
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
        return { service: playForward(service), setup: null };
      }
      if (!request.draft) throw new Error(`There's no release.ras.yaml in ${repo.name} at ${path}. Describe the service and RAS writes one for you to commit.`);
      validateDraft(request.draft);
      const service = waiting(request.draft, "gitlab", { name: repo.name, url: repo.url, path });
      store.set(service.id, service);
      syncsAt.set(service.id, Date.now() + firstSyncSeconds * 1000);
      return { service, setup: { file: releaseFile(request.draft), ciJob: null, token: null, tokenExpiresAt: null } };
    }

    if (!/^https?:\/\/\S+\/\S+$/.test(request.repoUrl.trim())) throw new Error("Paste the repo's web address, for example https://github.com/acme/checkout-api.");
    validateDraft(request.draft);
    const url = request.repoUrl.trim().replace(/\/$/, "");
    const service = waiting(request.draft, "ci", { name: url.split("/").slice(-2).join("/"), url, path });
    store.set(service.id, service);
    syncsAt.set(service.id, Date.now() + firstSyncSeconds * 1000);
    const token = joinToken();
    return {
      service,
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
      if (!service.path.includes(entry.environment)) throw new Error(`${entry.environment} isn't on ${id}'s path.`);
      const environment = environmentStore.get(entry.environment);
      const members = new Set(environment?.groups.flatMap((g) => g.targetIds));
      for (const targetId of entry.targetIds) {
        const target = targetStore.get(targetId);
        if (!target) throw new Error(`There's no target ${targetId}.`);
        if (!members.has(targetId)) throw new Error(`${target.name} isn't in ${entry.environment}.`);
        if (!target.runs.includes(service.runs)) throw new Error(`${target.name} can't run a ${service.runs === "worker" ? "Worker" : "systemd service"}.`);
      }
    }
    const next = { ...service, placement };
    store.set(id, next);
    return next;
  },
};
