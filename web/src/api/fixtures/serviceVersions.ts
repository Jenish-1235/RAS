/**
 * Sample versions, as CI would have pushed them. Where each runs and which
 * releases carry it are worked out from the sample workloads and releases,
 * the way the API will.
 */
import type { ServiceVersion, Version } from "../contract";
import { at } from "./clock";
import { releases } from "./releases";
import * as v from "./versions";
import { workloads } from "./workloads";

type Pushed = Omit<ServiceVersion, "runningOn" | "releaseIds">;

const gitlab = "https://gitlab.acme.internal";

function pushed(serviceId: string, version: Version, commit: [string, string], pipeline: number, pushedAt: string, sizeKb: number): Pushed {
  const worker = serviceId === "edge-router";
  const repo = serviceId === "web-frontend" ? "https://github.com/acme/web-frontend" : `${gitlab}/acme/${serviceId}`;
  return {
    serviceId,
    tag: version.tag,
    artifact: {
      kind: worker ? "worker-bundle" : "archive",
      url: `https://artifacts.acme.internal/${serviceId}/${version.tag}/${serviceId}-${version.tag}.${worker ? "js" : "tar.gz"}`,
      digest: version.digest,
      sizeBytes: sizeKb * 1024,
    },
    commit: { sha: commit[0], message: commit[1], url: serviceId === "web-frontend" ? `${repo}/commit/${commit[0]}` : `${repo}/-/commit/${commit[0]}` },
    builtBy: {
      name: serviceId === "web-frontend" ? `GitHub Actions run ${pipeline}` : `Pipeline #${pipeline}`,
      url: serviceId === "web-frontend" ? `${repo}/actions/runs/${pipeline}` : `${repo}/-/pipelines/${pipeline}`,
    },
    pushedAt: at(pushedAt),
  };
}

const checkout220: Version = { tag: "2.2.0", digest: "sha256:4b2a8e9f1c7d3a6e5f0b9c8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e8f" };

/** Newest first per service. */
const all: Pushed[] = [
  pushed("checkout-api", v.checkout230, ["7c41e2d", "Add a retry budget to payment provider calls"], 48211, "2026-11-03T07:38:00Z", 18_420),
  pushed("checkout-api", v.checkout221, ["e09b3f4", "Fix double charge when the provider times out"], 47960, "2026-10-30T15:02:00Z", 18_310),
  pushed("checkout-api", checkout220, ["a51c7d0", "Move session storage to Redis"], 47722, "2026-10-27T10:44:00Z", 18_295),
  pushed("web-frontend", v.web4120, ["3f8e1aa", "New checkout summary card"], 9231187405, "2026-11-03T09:53:00Z", 6_110),
  pushed("web-frontend", v.web4113, ["c2d9e07", "Fix cart badge count after sign-in"], 9198433210, "2026-10-29T13:20:00Z", 6_090),
  pushed("search-api", v.search1140, ["91aa6c2", "Switch ranking to the new embeddings index"], 48105, "2026-11-02T16:08:00Z", 22_870),
  pushed("search-api", v.search1134, ["0b7f5e3", "Cache popular queries for 30 seconds"], 47810, "2026-10-28T11:15:00Z", 22_640),
  pushed("payments", v.payments582, ["d4c3b2a", "Retry webhooks with backoff"], 48077, "2026-11-02T10:58:00Z", 14_200),
  pushed("payments", v.payments581, ["8e7f6a5", "Log provider decline codes"], 47689, "2026-10-26T09:30:00Z", 14_180),
  pushed("edge-router", v.edge340, ["5a6b7c8", "Route /api/v2 to the new region"], 48190, "2026-11-03T06:18:00Z", 212),
  pushed("edge-router", v.edge332, ["1d2e3f4", "Strip tracking query parameters"], 47901, "2026-10-29T17:40:00Z", 208),
];

function withUse(version: Pushed): ServiceVersion {
  const here = workloads.filter((w) => w.serviceId === version.serviceId);
  return {
    ...version,
    runningOn: here.filter((w) => w.stable.tag === version.tag || (w.candidate?.version.tag === version.tag && w.state === "progressing")).map((w) => w.targetId),
    releaseIds: releases.filter((r) => r.serviceId === version.serviceId && r.version.tag === version.tag).map((r) => r.id),
  };
}

export const versionStore = {
  list(serviceId: string): ServiceVersion[] {
    return all.filter((x) => x.serviceId === serviceId).map(withUse);
  },

  get(serviceId: string, tag: string): ServiceVersion | null {
    const found = all.find((x) => x.serviceId === serviceId && x.tag === tag);
    return found ? withUse(found) : null;
  },
};
