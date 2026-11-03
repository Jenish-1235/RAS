import { useQueryClient } from "@tanstack/react-query";
import { Bot, Pause, Play } from "lucide-react";
import { pauseAgent, resumeAgent } from "../api/client";
import type { Agent } from "../api/contract";
import { queryKeys } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Eyebrow } from "../ui/Eyebrow";
import { Status } from "../ui/Status";
import { toast } from "../ui/Toast";
import styles from "./AgentCard.module.css";
import { GrantSummary } from "./GrantSummary";

type AgentCardProps = {
  agent: Agent;
  /** The workspace-wide freeze overrides an agent's own status, so the card must say so. */
  frozen: boolean;
};

/** One agent: who it is, whether it can act right now, and the exact boundaries it acts within. */
export function AgentCard({ agent, frozen }: AgentCardProps) {
  const now = useNow();
  const queryClient = useQueryClient();

  async function update(change: (agentId: string) => Promise<Agent>, done: string) {
    const next = await change(agent.id);
    queryClient.setQueryData<Agent[]>(queryKeys.agents, (agents) => agents?.map((a) => (a.id === next.id ? next : a)));
    // The button goes away with the dialog it opened, so say what happened.
    toast({ title: `${agent.name} ${done}`, tone: "success" });
  }

  const lastActed =
    agent.lastActiveAt === null ? (
      "hasn't acted yet"
    ) : (
      <>
        last acted{" "}
        <time dateTime={agent.lastActiveAt} title={formatDayAndClock(agent.lastActiveAt)}>
          {formatRelative(agent.lastActiveAt, now)}
        </time>
      </>
    );

  const status =
    agent.status === "paused"
      ? { state: "idle" as const, label: "Paused" }
      : frozen
        ? { state: "warning" as const, label: "Frozen" }
        : { state: "active" as const, label: "Active" };

  return (
    <Card as="article" padding="none" className={styles.card} aria-labelledby={`agent-${agent.id}`}>
      <header className={styles.header}>
        <span className={styles.avatar} aria-hidden="true">
          <Bot />
        </span>
        <div className={styles.identity}>
          <h2 id={`agent-${agent.id}`} className={styles.name}>
            {agent.name}
          </h2>
          <p className={styles.facts}>
            {agent.runtime} · owned by <span className={styles.owner}>{agent.owner}</span>
          </p>
        </div>
        <Status {...status} detail={lastActed} className={styles.status} />
        {agent.availableActions.includes("pause") && (
          <ConfirmDialog
            trigger={
              <Button variant="secondary" size="sm" className={styles.action}>
                <Pause aria-hidden="true" /> Pause {agent.name}
              </Button>
            }
            title={`Pause ${agent.name}?`}
            description="It can't change anything until someone resumes it. What it already started keeps running under RAS."
            confirmLabel={`Pause ${agent.name}`}
            tone="neutral"
            onConfirm={() => update(pauseAgent, "paused")}
          />
        )}
        {agent.availableActions.includes("resume") && (
          <ConfirmDialog
            trigger={
              <Button variant="secondary" size="sm" className={styles.action}>
                <Play aria-hidden="true" /> Resume {agent.name}
              </Button>
            }
            title={`Resume ${agent.name}?`}
            description="It can act again within its grants."
            confirmLabel={`Resume ${agent.name}`}
            tone="neutral"
            onConfirm={() => update(resumeAgent, "resumed")}
          />
        )}
      </header>
      <section className={styles.grants} aria-label={`What ${agent.name} may do`}>
        <Eyebrow>{agent.grants.length === 1 ? "Grant" : "Grants"}</Eyebrow>
        {agent.grants.length === 0 ? (
          <p className={styles.none}>No grants. It can read, but it can't change anything.</p>
        ) : (
          <ul className={styles.list}>
            {agent.grants.map((grant) => (
              <li key={grant.id}>
                <GrantSummary grant={grant} />
              </li>
            ))}
          </ul>
        )}
      </section>
    </Card>
  );
}
