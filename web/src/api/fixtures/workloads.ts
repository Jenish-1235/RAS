import type { ReleaseMode, Version, Workload, WorkloadState } from "../contract";
import * as v from "./versions";

function steady(serviceId: string, targetId: string, mode: ReleaseMode, stable: Version): Workload {
  return {
    serviceId,
    targetId,
    mode,
    rollout: { namespace: serviceId, name: serviceId },
    state: "steady",
    stable,
    candidate: null,
  };
}

function rolling(
  base: Workload,
  state: WorkloadState,
  candidate: Version,
  weight: number,
  releaseId: string,
): Workload {
  return { ...base, state, candidate: { version: candidate, weight, releaseId } };
}

export const workloads: Workload[] = [
  // checkout-api: 2.3.0 finished ring 0 and EU, waiting for approval before ring 2.
  steady("checkout-api", "metal/lab", "push", v.checkout230),
  steady("checkout-api", "metal/fra-dc1", "push", v.checkout230),
  steady("checkout-api", "metal/ams-dc1", "push", v.checkout230),
  steady("checkout-api", "metal/iad-dc1", "push", v.checkout221),
  steady("checkout-api", "metal/sin-vms", "push", v.checkout221),
  steady("checkout-api", "metal/lon-vms", "push", v.checkout221),

  // web-frontend: 4.12.0 is mid-canary at 50% in EU.
  steady("web-frontend", "metal/lab", "push", v.web4120),
  rolling(steady("web-frontend", "metal/fra-dc1", "push", v.web4113), "progressing", v.web4120, 50, "r-0143"),
  steady("web-frontend", "metal/iad-dc1", "push", v.web4113),
  steady("web-frontend", "metal/sin-vms", "push", v.web4113),
  steady("web-frontend", "metal/syd-vms", "push", v.web4113),

  // search-api: 1.14.0 failed in EU and was aborted. Git still declares it.
  steady("search-api", "metal/lab", "gitops", v.search1140),
  rolling(steady("search-api", "metal/fra-dc1", "gitops", v.search1134), "aborted", v.search1140, 0, "r-0139"),
  steady("search-api", "metal/ams-dc1", "gitops", v.search1134),
  steady("search-api", "metal/iad-dc1", "gitops", v.search1134),
  steady("search-api", "metal/sin-vms", "gitops", v.search1134),

  // payments: 5.8.2 completed everywhere yesterday.
  steady("payments", "metal/lab", "gitops", v.payments582),
  steady("payments", "metal/fra-dc1", "gitops", v.payments582),
  steady("payments", "metal/iad-dc1", "gitops", v.payments582),
  steady("payments", "metal/sin-vms", "gitops", v.payments582),
  steady("payments", "metal/lon-vms", "gitops", v.payments582),
  steady("payments", "metal/syd-vms", "gitops", v.payments582),

  // edge-router: a Cloudflare Worker, 3.4.0 finished its gradual deployment this morning.
  steady("edge-router", "cloudflare/edge-staging", "push", v.edge340),
  steady("edge-router", "cloudflare/edge", "push", v.edge340),
];
