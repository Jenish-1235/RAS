import type { Grant } from "../api/contract";

/** "plan, release and promote" */
function list(items: string[]): string {
  if (items.length <= 1) return items.join("");
  return `${items.slice(0, -1).join(", ")} and ${items.at(-1)}`;
}

/** A grant as one sentence: "Can plan, release and promote · every service · ring-0 to ring-1". */
export function describeGrant(grant: Grant): string {
  const services = grant.services === "all" ? "every service" : list(grant.services);
  const waves = grant.waves.length === 1 ? grant.waves[0] : `${grant.waves[0]} to ${grant.waves.at(-1)}`;
  return `Can ${list(grant.actions)} · ${services} · ${waves}`;
}
