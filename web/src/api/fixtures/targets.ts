import type { Target } from "../contract";
import { at } from "./clock";

const installArgoRollouts =
  "kubectl create namespace argo-rollouts && kubectl apply -n argo-rollouts -f https://github.com/argoproj/argo-rollouts/releases/download/v1.8.3/install.yaml";

export const targets: Target[] = [
  {
    id: "k8s/internal",
    name: "internal",
    kind: "kubernetes",
    location: "AWS eu-west-1",
    labels: { ring: "0", provider: "aws", region: "eu-west-1" },
    readiness: { status: "ready" },
    driver: "Argo Rollouts 1.8.3",
    lastSeenAt: at("2026-11-03T10:44:52Z"),
  },
  {
    id: "k8s/eu-west-1",
    name: "eu-west-1",
    kind: "kubernetes",
    location: "AWS eu-west-1",
    labels: { ring: "1", provider: "aws", region: "eu-west-1" },
    readiness: { status: "ready" },
    driver: "Argo Rollouts 1.8.3",
    lastSeenAt: at("2026-11-03T10:44:48Z"),
  },
  {
    id: "cloudflare/edge",
    name: "edge",
    kind: "cloudflare",
    location: "Cloudflare global network",
    labels: { ring: "1", provider: "cloudflare" },
    readiness: { status: "ready" },
    driver: "Workers gradual deployments",
    lastSeenAt: at("2026-11-03T10:44:55Z"),
  },
  {
    id: "k8s/us-east-1",
    name: "us-east-1",
    kind: "kubernetes",
    location: "AWS us-east-1",
    labels: { ring: "2", provider: "aws", region: "us-east-1" },
    readiness: { status: "ready" },
    driver: "Argo Rollouts 1.8.2",
    lastSeenAt: at("2026-11-03T10:44:50Z"),
  },
  {
    id: "k8s/asia-south1",
    name: "asia-south1",
    kind: "kubernetes",
    location: "GCP asia-south1",
    labels: { ring: "2", provider: "gcp", region: "asia-south1" },
    readiness: { status: "ready" },
    driver: "Argo Rollouts 1.8.3",
    lastSeenAt: at("2026-11-03T10:44:41Z"),
  },
  {
    id: "metal/fra-dc1",
    name: "fra-dc1",
    kind: "bare-metal",
    location: "Frankfurt DC1 · 8 hosts",
    labels: { ring: "2", provider: "on-prem", site: "fra" },
    readiness: { status: "ready" },
    driver: "ras-agent 0.4.1 on 8 of 8 hosts",
    lastSeenAt: at("2026-11-03T10:44:57Z"),
  },
  {
    id: "k8s/westeurope",
    name: "westeurope",
    kind: "kubernetes",
    location: "Azure westeurope",
    labels: { ring: "2", provider: "azure", region: "westeurope" },
    readiness: { status: "needs-setup", reason: "Argo Rollouts isn't installed, so RAS skips this cluster.", fix: installArgoRollouts },
    driver: "Argo Rollouts not installed",
    lastSeenAt: at("2026-11-03T10:43:12Z"),
  },
];
