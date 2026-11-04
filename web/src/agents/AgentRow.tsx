import { useQueryClient } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { useState } from "react";
import { pauseAgent, resumeAgent } from "../api/client";
import type { Agent } from "../api/contract";
import { queryKeys } from "../api/queries";
import { cx } from "../lib/cx";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { StatusDot } from "../ui/StatusDot";
import { toast } from "../ui/Toast";
import { describeGrant } from "./grant";
import styles from "./AgentRow.module.css";

const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });

/** One agent on one line: who it is, what it may do, and whether it's on. Open it for the full grant. */
export function AgentRow({ agent }: { agent: Agent }) {
  const [open, setOpen] = useState(false);
  const now = useNow();
  const queryClient = useQueryClient();
  const panelId = `agent-${agent.id}`;

  async function update(change: (agentId: string) => Promise<Agent>, done: string) {
    const next = await change(agent.id);
    queryClient.setQueryData<Agent[]>(queryKeys.agents, (agents) => agents?.map((a) => (a.id === next.id ? next : a)));
    toast({ title: `${agent.name} ${done}`, tone: "success" });
  }

  return (
    <div className={styles.agent}>
      <button type="button" className={styles.row} aria-expanded={open} aria-controls={panelId} onClick={() => setOpen(!open)}>
        <ChevronRight className={cx(styles.chevron, open && styles.open)} aria-hidden="true" />
        <span className={styles.who}>
          <span className={styles.name}>{agent.name}</span>
          <span className={styles.runtime}>{agent.runtime}</span>
        </span>
        <span className={styles.scope}>{agent.grants.map(describeGrant).join("; ") || "No grants"}</span>
        <span className={styles.status}>
          <StatusDot state={agent.status === "active" ? "active" : "idle"} />
          {agent.status === "active" ? "Active" : "Paused"}
        </span>
      </button>

      {open && (
        <div id={panelId} className={styles.detail}>
          {agent.grants.map((grant) => (
            <dl key={grant.id} className={styles.grant}>
              <div>
                <dt>Traffic</dt>
                <dd>up to {grant.maxWeight}%</dd>
              </div>
              <div>
                <dt>When</dt>
                <dd>{grant.window ?? "Any time"}</dd>
              </div>
              <div>
                <dt>Granted</dt>
                <dd>
                  by {grant.grantedBy.name} on {day.format(new Date(grant.grantedAt))}
                </dd>
              </div>
              <div>
                <dt>Expires</dt>
                <dd title={grant.expiresAt ? formatDayAndClock(grant.expiresAt) : undefined}>
                  {grant.expiresAt ? formatRelative(grant.expiresAt, now) : "Never"}
                </dd>
              </div>
            </dl>
          ))}
          <div className={styles.foot}>
            <span className={styles.runtime}>
              Owned by {agent.owner} ·{" "}
              {agent.lastActiveAt ? `last acted ${formatRelative(agent.lastActiveAt, now)}` : "hasn't acted yet"}
            </span>
            {agent.availableActions.includes("pause") && (
              <ConfirmDialog
                tone="neutral"
                title={`Pause ${agent.name}?`}
                description="It can't change anything until someone resumes it. What it already started keeps running under RAS."
                confirmLabel={`Pause ${agent.name}`}
                onConfirm={() => update(pauseAgent, "paused")}
                trigger={<Button size="sm">Pause</Button>}
              />
            )}
            {agent.availableActions.includes("resume") && (
              <ConfirmDialog
                tone="neutral"
                title={`Resume ${agent.name}?`}
                description="It can act again within its grants."
                confirmLabel={`Resume ${agent.name}`}
                onConfirm={() => update(resumeAgent, "resumed")}
                trigger={<Button size="sm">Resume</Button>}
              />
            )}
          </div>
        </div>
      )}
    </div>
  );
}
