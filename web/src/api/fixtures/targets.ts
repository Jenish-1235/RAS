import type { Target, TargetCapability, TargetCheck } from "../contract";
import { at } from "./clock";

const installArgoRollouts =
  "kubectl create namespace argo-rollouts && kubectl apply -n argo-rollouts -f https://github.com/argoproj/argo-rollouts/releases/download/v1.8.3/install.yaml";
const installGatewayApi =
  "kubectl apply -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.2.0/standard-install.yaml";

const agent = (since: string) => ({ version: "0.4.1", connectedAt: at(since) });

function clusterChecks(argo: string | null, router: string | null): TargetCheck[] {
  return [
    { name: "Agent", result: "pass", detail: "ras-agent 0.4.1 is connected.", fix: null },
    { name: "Permissions", result: "pass", detail: "Can manage Rollouts and Services in the namespaces it was given.", fix: null },
    argo
      ? { name: "Argo Rollouts", result: "pass", detail: `${argo} is installed.`, fix: null }
      : { name: "Argo Rollouts", result: "fail", detail: "Not installed, so RAS can't roll anything out here.", fix: installArgoRollouts },
    router
      ? { name: "Traffic routing", result: "pass", detail: `${router} found: canaries use exact traffic percentages.`, fix: null }
      : {
          name: "Traffic routing",
          result: "warn",
          detail: "No traffic router: canaries shift traffic by replica ratio.",
          fix: installGatewayApi,
        },
  ];
}

function clusterCapabilities(router: boolean): TargetCapability[] {
  return [
    { strategy: "rolling", note: null },
    { strategy: "blue-green", note: null },
    { strategy: "canary", note: router ? null : "By replica ratio. Add a traffic router for exact percentages." },
  ];
}

const ready = ["verify", "pause", "disconnect"] as const;

export const targets: Target[] = [
  {
    id: "k8s/internal",
    name: "internal",
    kind: "kubernetes",
    location: "AWS eu-west-1",
    labels: { provider: "aws", region: "eu-west-1", ring: "0" },
    status: "ready",
    statusReason: null,
    driver: "Argo Rollouts 1.8.3",
    agent: agent("2026-10-21T09:12:00Z"),
    checks: clusterChecks("Argo Rollouts 1.8.3", null),
    capabilities: clusterCapabilities(false),
    lastSeenAt: at("2026-11-03T10:44:52Z"),
    availableActions: [...ready],
  },
  {
    id: "k8s/eu-west-1",
    name: "eu-west-1",
    kind: "kubernetes",
    location: "AWS eu-west-1",
    labels: { provider: "aws", region: "eu-west-1", ring: "1" },
    status: "ready",
    statusReason: null,
    driver: "Argo Rollouts 1.8.3",
    agent: agent("2026-10-21T09:30:00Z"),
    checks: clusterChecks("Argo Rollouts 1.8.3", "Gateway API"),
    capabilities: clusterCapabilities(true),
    lastSeenAt: at("2026-11-03T10:44:48Z"),
    availableActions: [...ready],
  },
  {
    id: "cloudflare/edge",
    name: "edge",
    kind: "cloudflare",
    location: "Cloudflare global network",
    labels: { provider: "cloudflare", ring: "1" },
    status: "ready",
    statusReason: null,
    driver: "Workers gradual deployments",
    agent: null,
    checks: [
      { name: "API token", result: "pass", detail: "Has Workers Scripts: Edit and Account Settings: Read.", fix: null },
      { name: "Account", result: "pass", detail: "Found account acme.", fix: null },
      { name: "Gradual deployments", result: "pass", detail: "Available: traffic can be split between two Worker versions.", fix: null },
    ],
    capabilities: [
      { strategy: "canary", note: null },
      { strategy: "blue-green", note: "Switches all traffic at once; switching back is instant." },
    ],
    lastSeenAt: at("2026-11-03T10:44:55Z"),
    availableActions: [...ready],
  },
  {
    id: "k8s/us-east-1",
    name: "us-east-1",
    kind: "kubernetes",
    location: "AWS us-east-1",
    labels: { provider: "aws", region: "us-east-1", ring: "2" },
    status: "ready",
    statusReason: null,
    driver: "Argo Rollouts 1.8.2",
    agent: agent("2026-10-22T08:00:00Z"),
    checks: clusterChecks("Argo Rollouts 1.8.2", "Istio"),
    capabilities: clusterCapabilities(true),
    lastSeenAt: at("2026-11-03T10:44:50Z"),
    availableActions: [...ready],
  },
  {
    id: "k8s/asia-south1",
    name: "asia-south1",
    kind: "kubernetes",
    location: "GCP asia-south1",
    labels: { provider: "gcp", region: "asia-south1", ring: "2" },
    status: "ready",
    statusReason: null,
    driver: "Argo Rollouts 1.8.3",
    agent: agent("2026-10-24T11:40:00Z"),
    checks: clusterChecks("Argo Rollouts 1.8.3", "Gateway API"),
    capabilities: clusterCapabilities(true),
    lastSeenAt: at("2026-11-03T10:44:41Z"),
    availableActions: [...ready],
  },
  {
    id: "metal/fra-dc1",
    name: "fra-dc1",
    kind: "bare-metal",
    location: "Frankfurt DC1 · 8 hosts",
    labels: { provider: "on-prem", site: "fra", ring: "2" },
    status: "ready",
    statusReason: null,
    driver: "systemd on 8 hosts",
    agent: agent("2026-10-28T15:05:00Z"),
    checks: [
      { name: "Hosts", result: "pass", detail: "8 of 8 hosts are connected and healthy.", fix: null },
      { name: "Service manager", result: "pass", detail: "systemd on every host.", fix: null },
      {
        name: "Load balancer",
        result: "warn",
        detail: "No load balancer integration: canaries move whole hosts, not a share of traffic.",
        fix: null,
      },
    ],
    capabilities: [
      { strategy: "rolling", note: "In host batches." },
      { strategy: "canary", note: "By host count, not traffic share." },
    ],
    lastSeenAt: at("2026-11-03T10:44:57Z"),
    availableActions: [...ready],
  },
  {
    id: "k8s/westeurope",
    name: "westeurope",
    kind: "kubernetes",
    location: "Azure westeurope",
    labels: { provider: "azure", region: "westeurope", ring: "2" },
    status: "needs-attention",
    statusReason: "Argo Rollouts isn't installed, so releases skip this cluster.",
    driver: "Argo Rollouts not installed",
    agent: agent("2026-11-03T10:20:00Z"),
    checks: clusterChecks(null, null),
    capabilities: [{ strategy: "rolling", note: "Only after Argo Rollouts is installed." }],
    lastSeenAt: at("2026-11-03T10:43:12Z"),
    availableActions: ["verify", "pause", "disconnect"],
  },
];
