import type { Agent, AgentActionRecord } from "../contract";
import { hermesOps, priya, releaseAgent } from "./actors";
import { at } from "./clock";

export const agents: Agent[] = [
  {
    id: "release-agent",
    name: "release-agent",
    runtime: "Claude Code",
    owner: "@platform-team",
    status: "active",
    lastActiveAt: at("2026-11-03T10:42:00Z"),
    availableActions: ["pause"],
    grants: [
      {
        id: "g-01",
        services: "all",
        waves: ["ring-0", "ring-1"],
        actions: ["plan", "release", "promote", "pause"],
        maxWeight: 100,
        window: "Weekdays 08:00–18:00 UTC",
        grantedBy: priya,
        grantedAt: at("2026-10-20T09:00:00Z"),
        expiresAt: at("2026-12-31T23:59:00Z"),
      },
    ],
  },
  {
    id: "hermes-ops",
    name: "hermes-ops",
    runtime: "Hermes",
    owner: "@sre-oncall",
    status: "active",
    lastActiveAt: at("2026-11-03T09:58:00Z"),
    availableActions: ["pause"],
    grants: [
      {
        id: "g-02",
        services: ["search-api", "payments"],
        waves: ["ring-0"],
        actions: ["plan", "pause"],
        maxWeight: 10,
        window: null,
        grantedBy: priya,
        grantedAt: at("2026-11-01T14:00:00Z"),
        expiresAt: at("2026-11-10T00:00:00Z"),
      },
    ],
  },
  {
    id: "deploy-bot",
    name: "deploy-bot",
    runtime: "Agent SDK",
    owner: "@payments-team",
    status: "paused",
    lastActiveAt: at("2026-11-01T15:20:00Z"),
    availableActions: ["resume"],
    grants: [
      {
        id: "g-03",
        services: ["payments"],
        waves: ["ring-0", "ring-1", "ring-2"],
        actions: ["plan", "release", "promote"],
        maxWeight: 25,
        window: "Weekdays 10:00–16:00 UTC",
        grantedBy: priya,
        grantedAt: at("2026-09-15T10:00:00Z"),
        expiresAt: null,
      },
    ],
  },
];

const promoteSkill = { name: "ras-promote", digest: "sha256:4c1f0e9a7b2d" };
const releaseSkill = { name: "ras-release", digest: "sha256:91ab37d0c4e5" };

/** Newest first. */
export const agentActions: AgentActionRecord[] = [
  { id: "a-0901", agent: releaseAgent, at: at("2026-11-03T10:42:00Z"), releaseId: "r-0143", action: "promote", outcome: "allowed", summary: "Moved the web-frontend EU canary to 50%.", deniedReason: null, skill: promoteSkill, model: "claude-opus-5-5" },
  { id: "a-0900", agent: releaseAgent, at: at("2026-11-03T10:31:00Z"), releaseId: "r-0143", action: "release", outcome: "allowed", summary: "Started ring-1 for web-frontend 4.12.0.", deniedReason: null, skill: releaseSkill, model: "claude-opus-5-5" },
  { id: "a-0899", agent: hermesOps, at: at("2026-11-03T09:58:00Z"), releaseId: "r-0142", action: "approve", outcome: "denied", summary: "Tried to approve ring-2 for checkout-api.", deniedReason: "Its grant reaches ring-0 only, and doesn't include approve.", skill: promoteSkill, model: "hermes-4" },
  { id: "a-0898", agent: releaseAgent, at: at("2026-11-03T09:58:00Z"), releaseId: "r-0143", action: "plan", outcome: "allowed", summary: "Planned web-frontend 4.12.0 in 3 waves.", deniedReason: null, skill: releaseSkill, model: "claude-opus-5-5" },
  { id: "a-0897", agent: hermesOps, at: at("2026-11-03T09:22:00Z"), releaseId: null, action: "plan", outcome: "allowed", summary: "Drafted a ring-0 plan for payments 5.8.3.", deniedReason: null, skill: releaseSkill, model: "hermes-4" },
];
