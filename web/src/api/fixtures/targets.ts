import type { Target } from "../contract";

export const targets: Target[] = [
  {
    id: "k8s/internal",
    kind: "kubernetes",
    provider: "aws",
    region: "eu-west-1",
    zone: null,
    labels: { ring: "0", env: "internal" },
    readiness: { status: "ready" },
  },
  {
    id: "k8s/eu-west-1",
    kind: "kubernetes",
    provider: "aws",
    region: "eu-west-1",
    zone: null,
    labels: { ring: "1", geo: "eu" },
    readiness: { status: "ready" },
  },
  {
    id: "k8s/us-east-1",
    kind: "kubernetes",
    provider: "aws",
    region: "us-east-1",
    zone: null,
    labels: { ring: "2", geo: "us" },
    readiness: { status: "ready" },
  },
  {
    id: "k8s/asia-south1",
    kind: "kubernetes",
    provider: "gcp",
    region: "asia-south1",
    zone: null,
    labels: { ring: "2", geo: "apac" },
    readiness: { status: "ready" },
  },
  {
    id: "k8s/westeurope",
    kind: "kubernetes",
    provider: "azure",
    region: "westeurope",
    zone: null,
    labels: { ring: "2", geo: "eu" },
    readiness: { status: "argo-rollouts-missing" },
  },
];
