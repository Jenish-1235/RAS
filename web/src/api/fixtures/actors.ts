import type { Actor } from "../contract";

export const pipeline: Actor = { kind: "pipeline", id: "gitlab-ci", name: "GitLab CI" };
export const releaseAgent: Actor = { kind: "agent", id: "release-agent", name: "release-agent" };
export const hermesOps: Actor = { kind: "agent", id: "hermes-ops", name: "hermes-ops" };
export const deployBot: Actor = { kind: "agent", id: "deploy-bot", name: "deploy-bot" };
export const priya: Actor = { kind: "person", id: "priya", name: "Priya Shah" };
export const sam: Actor = { kind: "person", id: "sam", name: "Sam Rivera" };
export const dev: Actor = { kind: "person", id: "dev", name: "Dev Mehta" };
export const system: Actor = { kind: "system", id: "ras", name: "RAS" };
