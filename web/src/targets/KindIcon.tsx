import { Cloud, Container, Server } from "lucide-react";
import type { TargetKind } from "../api/contract";
import { kindLabel } from "./target";

const icons = { kubernetes: Container, "bare-metal": Server, cloudflare: Cloud } as const;

/** What a target is, at a glance: a container for Kubernetes, a server for bare metal, a cloud for Cloudflare. */
export function KindIcon({ kind, className }: { kind: TargetKind; className?: string }) {
  const Icon = icons[kind];
  return <Icon className={className} aria-label={kindLabel[kind]} role="img" />;
}
