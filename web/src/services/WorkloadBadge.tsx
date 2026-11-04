import { Cog, Zap } from "lucide-react";
import type { WorkloadType } from "../api/contract";
import { Badge } from "../ui/Badge";
import { workloadLabel } from "./service";
import styles from "./WorkloadBadge.module.css";

const icons = { worker: Zap, systemd: Cog } as const;

/** What a service runs as, with its name next to the icon, like the target kinds. */
export function WorkloadBadge({ runs, className }: { runs: WorkloadType; className?: string }) {
  const Icon = icons[runs];
  return (
    <Badge className={className}>
      <Icon className={styles.icon} aria-hidden="true" />
      {workloadLabel[runs]}
    </Badge>
  );
}
