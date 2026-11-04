/**
 * Sample-data stand-in for the target API. It keeps targets in memory and plays
 * a new connection forward by elapsed time (agent connects, checks run, ready),
 * so the connect flow can be tried end to end before the real agent exists.
 */
import type { ConnectTargetRequest, ConnectTargetResponse, Target, TargetCheck, TargetKind } from "../contract";
import { targets as seed } from "./targets";

const serverUrl = "https://ras.acme.internal";
const store = new Map(seed.map((t) => [t.id, t]));
const connectedAt = new Map<string, number>();

const checkNames: Record<TargetKind, string[]> = {
  kubernetes: ["Agent", "Permissions", "Argo Rollouts", "Traffic routing"],
  "bare-metal": ["Hosts", "Service manager", "Load balancer"],
  cloudflare: ["API token", "Account", "Gradual deployments"],
};

const passedChecks: Record<TargetKind, TargetCheck[]> = {
  kubernetes: [
    { name: "Agent", result: "pass", detail: "ras-agent 0.4.1 is connected.", fix: null },
    { name: "Permissions", result: "pass", detail: "Can manage Rollouts and Services in the namespaces it was given.", fix: null },
    { name: "Argo Rollouts", result: "pass", detail: "Argo Rollouts 1.8.3 is installed.", fix: null },
    { name: "Traffic routing", result: "pass", detail: "Gateway API found: canaries use exact traffic percentages.", fix: null },
  ],
  "bare-metal": [
    { name: "Hosts", result: "pass", detail: "1 host is connected and healthy. Run the same command on more hosts to add them.", fix: null },
    { name: "Service manager", result: "pass", detail: "systemd on every host.", fix: null },
    { name: "Load balancer", result: "warn", detail: "No load balancer integration: canaries move whole hosts.", fix: null },
  ],
  cloudflare: [
    { name: "API token", result: "pass", detail: "Has Workers Scripts: Edit and Account Settings: Read.", fix: null },
    { name: "Account", result: "pass", detail: "Found the account.", fix: null },
    { name: "Gradual deployments", result: "pass", detail: "Available: traffic can be split between two Worker versions.", fix: null },
  ],
};

const capabilities: Record<TargetKind, Target["capabilities"]> = {
  kubernetes: [
    { strategy: "rolling", note: null },
    { strategy: "blue-green", note: null },
    { strategy: "canary", note: null },
  ],
  "bare-metal": [
    { strategy: "rolling", note: "In host batches." },
    { strategy: "canary", note: "By host count, not traffic share." },
  ],
  cloudflare: [
    { strategy: "canary", note: null },
    { strategy: "blue-green", note: "Switches all traffic at once; switching back is instant." },
  ],
};

const driver: Record<TargetKind, string> = {
  kubernetes: "Argo Rollouts 1.8.3",
  "bare-metal": "systemd on 1 host",
  cloudflare: "Workers gradual deployments",
};

/** A new connection's state, played forward by how long ago it started. */
function playForward(target: Target): Target {
  const started = connectedAt.get(target.id);
  if (started === undefined) return target;
  const seconds = (Date.now() - started) / 1000;
  const agentArrives = target.kind === "cloudflare" ? 0 : 6;
  const checksDone = agentArrives + 4;

  if (seconds < agentArrives) return target;
  if (seconds < checksDone) {
    const finished = Math.floor(((seconds - agentArrives) / 4) * checkNames[target.kind].length);
    return {
      ...target,
      status: "verifying",
      statusReason: "Running checks.",
      agent: target.kind === "cloudflare" ? null : { version: "0.4.1", connectedAt: new Date(started + agentArrives * 1000).toISOString() },
      checks: checkNames[target.kind].map((name, i) =>
        i < finished ? passedChecks[target.kind][i] : { name, result: "pending", detail: "Checking…", fix: null },
      ),
      lastSeenAt: new Date().toISOString(),
    };
  }
  const ready: Target = {
    ...target,
    status: "ready",
    statusReason: null,
    driver: driver[target.kind],
    agent: target.kind === "cloudflare" ? null : { version: "0.4.1", connectedAt: new Date(started + agentArrives * 1000).toISOString() },
    checks: passedChecks[target.kind],
    capabilities: capabilities[target.kind],
    lastSeenAt: new Date().toISOString(),
    availableActions: ["verify", "pause", "disconnect"],
  };
  store.set(ready.id, ready);
  connectedAt.delete(ready.id);
  return ready;
}

function joinToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(12));
  return `rjt_${Array.from(bytes, (b) => b.toString(36).padStart(2, "0")).join("").slice(0, 20)}`;
}

function install(request: ConnectTargetRequest, token: string): ConnectTargetResponse["install"] {
  if (request.kind === "kubernetes") {
    return [
      {
        label: "Run this with kubectl access to the cluster",
        command: `helm install ras-agent oci://ghcr.io/jenish-1235/charts/ras-agent --namespace ras-system --create-namespace --set server=${serverUrl} --set joinToken=${token}`,
      },
    ];
  }
  if (request.kind === "bare-metal") {
    return [
      {
        label: "Run this on each host. Every host that runs it joins this target.",
        command: `curl -fsSL ${serverUrl}/install/agent.sh | sudo sh -s -- --join-token ${token}`,
      },
    ];
  }
  return [];
}

export const targetStore = {
  list(): Target[] {
    return [...store.values()].map(playForward);
  },

  get(id: string): Target | null {
    const target = store.get(id);
    return target ? playForward(target) : null;
  },

  connect(request: ConnectTargetRequest): ConnectTargetResponse {
    const id = `${request.kind === "kubernetes" ? "k8s" : request.kind === "bare-metal" ? "metal" : "cloudflare"}/${request.name}`;
    if (store.has(id)) throw new Error(`A target named ${request.name} already exists. Pick another name.`);
    const target: Target = {
      id,
      name: request.name,
      kind: request.kind,
      location: request.location,
      labels: {},
      status: request.kind === "cloudflare" ? "verifying" : "connecting",
      statusReason: request.kind === "cloudflare" ? "Running checks." : "Waiting for the agent to connect.",
      driver: "Not connected yet",
      agent: null,
      checks: [],
      capabilities: [],
      lastSeenAt: null,
      availableActions: ["disconnect"],
    };
    store.set(id, target);
    connectedAt.set(id, Date.now());
    const token = joinToken();
    return {
      target,
      install: install(request, token),
      tokenExpiresAt: request.kind === "cloudflare" ? null : new Date(Date.now() + 3_600_000).toISOString(),
    };
  },

  update(id: string, change: (t: Target) => Target): Target {
    const target = store.get(id);
    if (!target) throw new Error(`There's no target ${id}.`);
    const next = change(playForward(target));
    store.set(id, next);
    return next;
  },

  remove(id: string): void {
    store.delete(id);
    connectedAt.delete(id);
  },
};
