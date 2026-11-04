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
  steady("checkout-api", "k8s/internal", "push", v.checkout230),
  steady("checkout-api", "k8s/eu-west-1", "push", v.checkout230),
  steady("checkout-api", "k8s/us-east-1", "push", v.checkout221),
  steady("checkout-api", "k8s/asia-south1", "push", v.checkout221),

  // web-frontend: 4.12.0 is mid-canary at 50% in EU.
  steady("web-frontend", "k8s/internal", "push", v.web4120),
  rolling(steady("web-frontend", "k8s/eu-west-1", "push", v.web4113), "progressing", v.web4120, 50, "r-0143"),
  steady("web-frontend", "k8s/us-east-1", "push", v.web4113),
  steady("web-frontend", "k8s/asia-south1", "push", v.web4113),

  // search-api: 1.14.0 failed in EU and was aborted. Git still declares it.
  steady("search-api", "k8s/internal", "gitops", v.search1140),
  rolling(steady("search-api", "k8s/eu-west-1", "gitops", v.search1134), "aborted", v.search1140, 0, "r-0139"),
  steady("search-api", "k8s/us-east-1", "gitops", v.search1134),
  steady("search-api", "k8s/asia-south1", "gitops", v.search1134),

  // payments: 5.8.2 completed everywhere yesterday.
  steady("payments", "k8s/internal", "gitops", v.payments582),
  steady("payments", "k8s/eu-west-1", "gitops", v.payments582),
  steady("payments", "k8s/us-east-1", "gitops", v.payments582),
  steady("payments", "k8s/asia-south1", "gitops", v.payments582),
  steady("payments", "metal/fra-dc1", "gitops", v.payments582),

  // edge-router: a Cloudflare Worker, 3.4.0 finished its gradual deployment this morning.
  steady("edge-router", "cloudflare/edge", "push", v.edge340),
];
