import type { ReleaseEvent } from "../contract";
import { dev, pipeline, priya, releaseAgent, sam, system } from "./actors";
import { at } from "./clock";

/** Newest first, as the ledger returns them. The fixture clock reads 2026-11-03 10:45 UTC. */
export const events: ReleaseEvent[] = [
  { id: "e-2216", releaseId: "r-0143", at: at("2026-11-03T10:42:00Z"), type: "step.promoted", actor: system, summary: "production · ring-1 canary moved to 50%. HTTP 5xx 0.12%, limit 1%." },
  { id: "e-2215", releaseId: "r-0142", at: at("2026-11-03T10:41:00Z"), type: "gate.evaluated", actor: system, summary: "Soak finished after 1 h. Approval from release-managers needed before production · ring-2." },
  { id: "e-2214", releaseId: "r-0143", at: at("2026-11-03T10:27:00Z"), type: "step.applied", actor: system, summary: "production · ring-1 canary at 25% on fra-dc1." },
  { id: "e-2213", releaseId: "r-0143", at: at("2026-11-03T10:26:00Z"), type: "gate.approved", actor: priya, summary: "Approved production for web-frontend 4.12.0." },
  { id: "e-2212", releaseId: "r-0143", at: at("2026-11-03T10:14:00Z"), type: "gate.evaluated", actor: system, summary: "e2e passed in CI. After staging: passed." },
  { id: "e-2211", releaseId: "r-0143", at: at("2026-11-03T09:58:00Z"), type: "release.planned", actor: pipeline, summary: "CI pushed web-frontend 4.12.0 from main; it releases on push. Planned in 3 stages, replacing 4.11.3." },
  { id: "e-2210", releaseId: "r-0142", at: at("2026-11-03T09:41:00Z"), type: "gate.evaluated", actor: system, summary: "Soak started: production · ring-1 runs 2.3.0 at 100%." },
  { id: "e-2209", releaseId: "r-0139", at: at("2026-11-03T09:20:00Z"), type: "release.rolled_back", actor: system, summary: "production · ring-1 rolled back to 1.13.4: search p99 latency reached 412 ms, limit 300 ms. production · ring-2 didn't start." },
  { id: "e-2208", releaseId: "r-0139", at: at("2026-11-03T09:19:00Z"), type: "gate.evaluated", actor: system, summary: "The 25% step failed its checks on fra-dc1 and ams-dc1." },
  { id: "e-2207", releaseId: "r-0142", at: at("2026-11-03T08:35:00Z"), type: "gate.approved", actor: priya, summary: "Approved production for checkout-api 2.3.0." },
  { id: "e-2206", releaseId: "r-0142", at: at("2026-11-03T07:40:00Z"), type: "release.planned", actor: sam, summary: "Sam Rivera started checkout-api 2.3.0. Planned in 3 stages, replacing 2.2.1." },
  { id: "e-2205", releaseId: "r-0139", at: at("2026-11-03T07:05:00Z"), type: "release.planned", actor: releaseAgent, summary: "release-agent started search-api 1.14.0: it passed staging overnight; the search team asked for it before the EU morning peak." },
  { id: "e-2204", releaseId: "r-0141", at: at("2026-11-03T06:52:00Z"), type: "release.completed", actor: system, summary: "edge-router 3.4.0 serves all traffic on the Cloudflare network. production · ring-2 skipped: no target there runs Workers." },
  { id: "e-2203", releaseId: "r-0141", at: at("2026-11-03T05:30:00Z"), type: "release.planned", actor: pipeline, summary: "CI pushed edge-router 3.4.0 from main; it releases on push." },
  { id: "e-2202", releaseId: "r-0137", at: at("2026-11-02T14:10:00Z"), type: "release.completed", actor: system, summary: "payments 5.8.2 is live on every target." },
  { id: "e-2201", releaseId: "r-0137", at: at("2026-11-02T12:30:00Z"), type: "gate.approved", actor: dev, summary: "Approved production · ring-2." },
  { id: "e-2200", releaseId: "r-0137", at: at("2026-11-02T12:20:00Z"), type: "wait.skipped", actor: priya, summary: "Ended the 1 h soak after 41 min: provider incident window closes at noon; ring-1 was clean for 40 minutes." },
  { id: "e-2199", releaseId: "r-0137", at: at("2026-11-02T09:00:00Z"), type: "release.planned", actor: priya, summary: "Priya Shah started payments 5.8.2. Planned in 3 stages." },
];
