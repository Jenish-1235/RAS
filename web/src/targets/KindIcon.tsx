import { Cloud, Server } from "lucide-react";
import type { TargetKind } from "../api/contract";
import { Badge } from "../ui/Badge";
import { kindLabel } from "./target";
import styles from "./KindIcon.module.css";

const icons = { "bare-metal": Server, cloudflare: Cloud } as const;

/** What a target is: a server for bare metal, a cloud for Cloudflare. Pair it with the name wherever people scan (KindBadge). */
export function KindIcon({ kind, className }: { kind: TargetKind; className?: string }) {
  const Icon = icons[kind];
  return <Icon className={className} aria-label={kindLabel[kind]} role="img" />;
}

/** The kind's icon with its name, so nobody has to guess what the icon means. */
export function KindBadge({ kind, className }: { kind: TargetKind; className?: string }) {
  const Icon = icons[kind];
  return (
    <Badge className={className}>
      <Icon className={styles.icon} aria-hidden="true" />
      {kindLabel[kind]}
    </Badge>
  );
}
