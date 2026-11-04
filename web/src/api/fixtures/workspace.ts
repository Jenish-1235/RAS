import type { Workspace } from "../contract";

export const workspace: Workspace = {
  name: "acme",
  environment: "production",
  agentsFrozen: null,
  availableActions: ["freeze"],
};
