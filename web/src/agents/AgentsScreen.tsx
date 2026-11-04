import { useQueryClient } from "@tanstack/react-query";
import { Snowflake } from "lucide-react";
import { Link } from "react-router";
import { freezeAgents, unfreezeAgents } from "../api/client";
import type { Workspace } from "../api/contract";
import { queryKeys, useAgentActions, useAgents, useWorkspace } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { AgentRow } from "./AgentRow";
import styles from "./AgentsScreen.module.css";

/** The agents that act through RAS, what each may do, and what they did. */
export function AgentsScreen() {
  const workspace = useWorkspace();
  const agents = useAgents();
  const actions = useAgentActions();
  const now = useNow();
  const queryClient = useQueryClient();

  async function update(change: () => Promise<Workspace>) {
    queryClient.setQueryData<Workspace>(queryKeys.workspace, await change());
  }

  if (agents.isError) {
    return (
      <Page>
        <PageHeader title="Agents" documentTitle="Agents" />
        <Notice tone="danger" title="Couldn't load agents" action={<Button onClick={() => void agents.refetch()}>Try again</Button>}>
          {agents.error.message}
        </Notice>
      </Page>
    );
  }

  const frozen = workspace.data?.agentsFrozen;
  const can = workspace.data?.availableActions ?? [];
  const active = agents.data?.filter((a) => a.status === "active").length;

  return (
    <Page>
      <PageHeader
        title="Agents"
        documentTitle="Agents"
        meta={agents.data && `${active} active · ${agents.data.length - (active ?? 0)} paused · rolling back is always allowed`}
        actions={
          can.includes("freeze") && (
            <ConfirmDialog
              tone="danger"
              title="Freeze every agent?"
              description="Agents keep reading, but can't start, promote, approve or pause anything until someone unfreezes them. Running releases keep going, and rollbacks still work."
              confirmLabel="Freeze all agents"
              onConfirm={() => update(freezeAgents)}
              trigger={
                <Button variant="danger">
                  <Snowflake aria-hidden="true" /> Freeze all
                </Button>
              }
            />
          )
        }
      />

      <div className={styles.stack}>
        {frozen && (
          <Notice
            tone="danger"
            title="Every agent is frozen"
            action={
              can.includes("unfreeze") && (
                <ConfirmDialog
                  tone="neutral"
                  title="Unfreeze agents?"
                  description="Each agent can act again within its own grants."
                  confirmLabel="Unfreeze agents"
                  onConfirm={() => update(unfreezeAgents)}
                  trigger={<Button>Unfreeze</Button>}
                />
              )
            }
          >
            {frozen.by.name} froze them {formatRelative(frozen.at, now)}.
          </Notice>
        )}

        {!agents.data ? (
          <Skeleton height="var(--space-16)" radius="md" />
        ) : agents.data.length === 0 ? (
          <p className={styles.quiet}>No agents yet. Connect one with ras mcp, then give it a grant here.</p>
        ) : (
          <Card padding="none">
            {agents.data.map((agent) => (
              <AgentRow key={agent.id} agent={agent} />
            ))}
          </Card>
        )}

        <section aria-labelledby="actions-title" className={styles.section}>
          <h2 id="actions-title" className={styles.heading}>
            Recent actions
          </h2>
          {actions.data && actions.data.length > 0 ? (
            <Card padding="none">
              <ol className={styles.actions}>
                {actions.data.map((record) => (
                  <li key={record.id} className={styles.action}>
                    <time dateTime={record.at} title={formatDayAndClock(record.at)} className={styles.time}>
                      {formatRelative(record.at, now)}
                    </time>
                    <span className={styles.what}>
                      <span className={styles.agentName}>{record.agent.name}</span> {record.summary}
                      {record.outcome === "denied" && (
                        <span className={styles.denied}>
                          <StatusDot state="warning" /> Denied. {record.deniedReason}
                        </span>
                      )}
                    </span>
                    {record.releaseId && (
                      <Link to={`/releases/${record.releaseId}`} className={styles.release}>
                        {record.releaseId}
                      </Link>
                    )}
                  </li>
                ))}
              </ol>
            </Card>
          ) : (
            <p className={styles.quiet}>No agent has acted yet.</p>
          )}
        </section>
      </div>
    </Page>
  );
}
