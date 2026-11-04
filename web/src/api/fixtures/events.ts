import type { ReleaseEvent } from "../contract";
import { pipeline, priya, releaseAgent, system } from "./actors";
import { at } from "./clock";

/** Newest first, as the ledger returns them. The fixture clock reads 2026-11-03 10:45 UTC. */
export const events: ReleaseEvent[] = [
  { id: "e-2216", releaseId: "r-0143", at: at("2026-11-03T10:42:00Z"), type: "step.promoted", actor: releaseAgent, summary: "EU canary moved to 50%. 5xx 0.12%, p99 +2%." },
  { id: "e-2215", releaseId: "r-0142", at: at("2026-11-03T10:41:00Z"), type: "gate.evaluated", actor: system, summary: "Bake finished after 60 minutes. Approval from @release-managers needed before ring-2." },
  { id: "e-2214", releaseId: "r-0143", at: at("2026-11-03T10:32:00Z"), type: "step.applied", actor: releaseAgent, summary: "EU canary at 10%." },
  { id: "e-2213", releaseId: "r-0143", at: at("2026-11-03T10:31:00Z"), type: "wave.started", actor: releaseAgent, summary: "ring-1 started on metal/fra-dc1." },
  { id: "e-2212", releaseId: "r-0143", at: at("2026-11-03T09:58:00Z"), type: "release.planned", actor: releaseAgent, summary: "web-frontend 4.12.0 planned in 3 waves, replacing 4.11.3." },
  { id: "e-2211", releaseId: "r-0142", at: at("2026-11-03T09:41:00Z"), type: "gate.evaluated", actor: system, summary: "Bake started: EU runs 2.3.0 at 100%." },
  { id: "e-2210", releaseId: "r-0142", at: at("2026-11-03T09:40:00Z"), type: "step.promoted", actor: system, summary: "EU held 100% for 30 minutes. Every check passed." },
  { id: "e-2209", releaseId: "r-0139", at: at("2026-11-03T09:20:00Z"), type: "release.rolled_back", actor: system, summary: "EU rolled back to 1.13.4: 5xx reached 3.2%, limit is 1%. ring-2 halted. Git still declares 1.14.0, so commit c9f1e2a needs a revert." },
  { id: "e-2208", releaseId: "r-0139", at: at("2026-11-03T09:19:00Z"), type: "gate.evaluated", actor: system, summary: "EU 25% step failed its checks." },
  { id: "e-2207", releaseId: "r-0139", at: at("2026-11-03T09:09:00Z"), type: "step.applied", actor: system, summary: "EU canary at 25%." },
  { id: "e-2206", releaseId: "r-0142", at: at("2026-11-03T07:40:00Z"), type: "release.planned", actor: pipeline, summary: "checkout-api 2.3.0 planned in 3 waves, replacing 2.2.1." },
  { id: "e-2205", releaseId: "r-0139", at: at("2026-11-03T07:05:00Z"), type: "release.planned", actor: system, summary: "search-api 1.14.0 seen in Git at c9f1e2a, planned in 3 waves." },
  { id: "e-2205b", releaseId: "r-0141", at: at("2026-11-03T06:52:00Z"), type: "release.completed", actor: system, summary: "edge-router 3.4.0 serves all traffic on the Cloudflare network." },
  { id: "e-2205a", releaseId: "r-0141", at: at("2026-11-03T06:10:00Z"), type: "release.planned", actor: pipeline, summary: "edge-router 3.4.0 planned as a gradual deployment: 10%, 50%, 100%." },
  { id: "e-2204", releaseId: "r-0137", at: at("2026-11-02T14:10:00Z"), type: "release.completed", actor: system, summary: "payments 5.8.2 is live on every target." },
  { id: "e-2203", releaseId: "r-0137", at: at("2026-11-02T12:30:00Z"), type: "gate.approved", actor: priya, summary: "Approved ring-2." },
  { id: "e-2202", releaseId: "r-0137", at: at("2026-11-02T09:00:00Z"), type: "release.planned", actor: system, summary: "payments 5.8.2 seen in Git at 4b7d0e9, planned in 3 waves." },
];
