import type { Actor } from "../contract";

export const pipeline: Actor = { kind: "pipeline", id: "gitlab-ci", name: "GitLab CI" };
export const releaseAgent: Actor = { kind: "agent", id: "release-agent", name: "release-agent" };
export const priya: Actor = { kind: "person", id: "priya", name: "Priya Shah" };
export const system: Actor = { kind: "system", id: "ras", name: "RAS" };
