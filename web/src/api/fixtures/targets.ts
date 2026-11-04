import type { Target, TargetCapability, TargetCheck } from "../contract";
import { at } from "./clock";

const agent = (since: string) => ({ version: "0.4.1", connectedAt: at(since) });

function hostChecks(connected: number, total: number): TargetCheck[] {
  return [
    connected === total
      ? { name: "Hosts", result: "pass", detail: `${total} of ${total} hosts are connected and healthy.`, fix: null }
      : {
          name: "Hosts",
          result: "fail",
          detail: `${connected} of ${total} hosts are connected. iad-web-05 and iad-web-06 stopped reporting 18 min ago.`,
          fix: "sudo systemctl restart ras-agent   # run on iad-web-05 and iad-web-06",
        },
    { name: "Service manager", result: "pass", detail: "systemd on every host.", fix: null },
    {
      name: "Load balancer",
      result: "warn",
      detail: "No load balancer integration: canaries move whole hosts, not a share of traffic.",
      fix: null,
    },
  ];
}

const hostCapabilities: TargetCapability[] = [
  { strategy: "rolling", note: "In host batches." },
  { strategy: "canary", note: "By host count, not traffic share." },
];

const ready = ["verify", "pause", "disconnect"] as const;

export const targets: Target[] = [
  {
    id: "metal/lab",
    name: "lab",
    family: "hosts",
    kind: "bare-metal",
    location: "Staging rack · 2 hosts",
    labels: { site: "fra", ring: "0" },
    status: "ready",
    statusReason: null,
    driver: "systemd on 2 hosts",
    agent: agent("2026-10-21T09:12:00Z"),
    checks: hostChecks(2, 2),
    capabilities: hostCapabilities,
    lastSeenAt: at("2026-11-03T10:44:52Z"),
    availableActions: [...ready],
  },
  {
    id: "metal/fra-dc1",
    name: "fra-dc1",
    family: "hosts",
    kind: "bare-metal",
    location: "Frankfurt DC1 · 8 hosts",
    labels: { site: "fra", ring: "1" },
    status: "ready",
    statusReason: null,
    driver: "systemd on 8 hosts",
    agent: agent("2026-10-21T09:30:00Z"),
    checks: hostChecks(8, 8),
    capabilities: hostCapabilities,
    lastSeenAt: at("2026-11-03T10:44:48Z"),
    availableActions: [...ready],
  },
  {
    id: "cloudflare/edge",
    name: "edge",
    family: "platform",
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
    id: "metal/iad-dc1",
    name: "iad-dc1",
    family: "hosts",
    kind: "bare-metal",
    location: "Ashburn DC1 · 6 hosts",
    labels: { site: "iad", ring: "2" },
    status: "needs-attention",
    statusReason: "2 of 6 hosts stopped reporting; releases skip it.",
    driver: "systemd on 6 hosts",
    agent: agent("2026-10-22T08:00:00Z"),
    checks: hostChecks(4, 6),
    capabilities: hostCapabilities,
    lastSeenAt: at("2026-11-03T10:44:50Z"),
    availableActions: [...ready],
  },
  {
    id: "metal/sin-vms",
    name: "sin-vms",
    family: "hosts",
    kind: "bare-metal",
    location: "Google Cloud VMs, asia-southeast1 · 4 VMs",
    labels: { provider: "gcp", site: "sin", ring: "2" },
    status: "ready",
    statusReason: null,
    driver: "systemd on 4 VMs",
    agent: agent("2026-10-24T11:40:00Z"),
    checks: hostChecks(4, 4),
    capabilities: hostCapabilities,
    lastSeenAt: at("2026-11-03T10:44:41Z"),
    availableActions: [...ready],
  },
];
