import { useQueryClient } from "@tanstack/react-query";
import { Activity, Bot, Snowflake } from "lucide-react";
import { freezeAgents, unfreezeAgents } from "../api/client";
import type { Workspace } from "../api/contract";
import { queryKeys, useAgentActions, useAgents, useWorkspace } from "../api/queries";
import { formatDayAndClock, formatRelative, utcDay } from "../lib/format";
import { useNow } from "../lib/useNow";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { AgentActivity } from "./AgentActivity";
import { AgentCard } from "./AgentCard";
import styles from "./AgentsScreen.module.css";

/** Every agent that acts through RAS, the boundaries it acts within, and what it did or tried recently. */
export function AgentsScreen() {
  const workspace = useWorkspace();
  const agents = useAgents();
  const actions = useAgentActions();
  const now = useNow();
  const queryClient = useQueryClient();

  if (workspace.isPending || agents.isPending)
    return <AgentsSkeleton eyebrow={workspace.data?.environment ?? "Agents"} />;

  if (workspace.isError || agents.isError) {
    const error = workspace.error ?? agents.error;
    return (
      <Page>
        <PageHeader eyebrow={workspace.data?.environment ?? "Agents"} title="Agents" documentTitle="Agents" />
        <Notice
          tone="danger"
          title="Couldn't load agents"
          action={
            <Button
              onClick={() => {
                if (workspace.isError) void workspace.refetch();
                if (agents.isError) void agents.refetch();
              }}
            >
              Try again
            </Button>
          }
        >
          {error?.message} Nothing about the agents changed; this page just couldn't read them.
        </Notice>
      </Page>
    );
  }

  const frozen = workspace.data.agentsFrozen;
  const active = agents.data.filter((a) => a.status === "active").length;
  const paused = agents.data.length - active;
  const today = utcDay(now);
  const deniedToday = actions.data?.filter((r) => r.outcome === "denied" && utcDay(r.at) === today).length;
  const can = workspace.data.availableActions;

  async function update(change: () => Promise<Workspace>) {
    queryClient.setQueryData<Workspace>(queryKeys.workspace, await change());
  }

  return (
    <Page>
      <PageHeader
        eyebrow={workspace.data.environment}
        title="Agents"
        documentTitle="Agents"
        meta={
          <>
            <span className={styles.count}>{active}</span> active · <span className={styles.count}>{paused}</span>{" "}
            paused
            {deniedToday !== undefined && (
              <>
                {" "}
                · <span className={styles.count}>{deniedToday}</span> denied today
              </>
            )}
          </>
        }
        actions={
          can.includes("freeze") &&
          agents.data.length > 0 && (
            <ConfirmDialog
              trigger={
                <Button variant="danger">
                  <Snowflake aria-hidden="true" /> Freeze all agents
                </Button>
              }
              title="Freeze every agent?"
              description="Agents keep reading, but can't start, promote, approve or pause anything until someone unfreezes them. Releases already running keep going under RAS, and rollbacks still work."
              confirmLabel="Freeze all agents"
              tone="danger"
              onConfirm={() => update(freezeAgents)}
            />
          )
        }
      />

      <div className={styles.stack}>
        {frozen !== null && (
          <Notice
            tone="danger"
            title="Every agent is frozen"
            action={
              can.includes("unfreeze") && (
                <ConfirmDialog
                  trigger={<Button>Unfreeze agents</Button>}
                  title="Unfreeze every agent?"
                  description="Agents can act again within their grants."
                  confirmLabel="Unfreeze agents"
                  tone="neutral"
                  onConfirm={() => update(unfreezeAgents)}
                />
              )
            }
          >
            {frozen.by.name} froze them{" "}
            <time dateTime={frozen.at} title={formatDayAndClock(frozen.at)}>
              {formatRelative(frozen.at, now)}
            </time>
            . Agents can still read, but can't start, promote, approve or pause anything until someone unfreezes them.
            Rolling back still works.
          </Notice>
        )}

        <p className={styles.intro}>
          Agents act through the same API as people. Every action is checked against the agent's grants and recorded
          with the skill version behind it. Rolling back is always allowed.
        </p>

        {agents.data.length === 0 ? (
          <Card padding="none">
            <EmptyState icon={<Bot />} title="No agents yet">
              Connect an agent with <code className={styles.code}>ras mcp</code>, then give it a grant here.
            </EmptyState>
          </Card>
        ) : (
          <ul className={styles.agents} aria-label="Agents">
            {agents.data.map((agent) => (
              <li key={agent.id}>
                <AgentCard agent={agent} frozen={frozen !== null} />
              </li>
            ))}
          </ul>
        )}

        {/* With no agents there is nothing to have acted, so the page stays one clear "no agents yet". */}
        {(agents.data.length > 0 || (actions.data?.length ?? 0) > 0) && (
          <section className={styles.section} aria-labelledby="recent-actions">
            <Eyebrow id="recent-actions" role="heading" aria-level={2}>
              Recent actions
            </Eyebrow>
            {actions.isPending ? (
              <ActivitySkeleton />
            ) : actions.isError ? (
              <Notice
                tone="danger"
                title="Couldn't load recent actions"
                action={<Button onClick={() => void actions.refetch()}>Try again</Button>}
              >
                {actions.error.message}
              </Notice>
            ) : actions.data.length === 0 ? (
              <Card padding="none">
                <EmptyState icon={<Activity />} title="No agent actions yet" size="sm">
                  Each time an agent plans, releases, promotes or pauses, it shows up here with the skill version behind
                  it, including what policy refused.
                </EmptyState>
              </Card>
            ) : (
              <AgentActivity records={actions.data} />
            )}
          </section>
        )}
      </div>
    </Page>
  );
}

const skeletonCards = [1, 2];
const skeletonRows = [1, 2, 3];

function AgentsSkeleton({ eyebrow }: { eyebrow: string }) {
  return (
    <Page>
      <PageHeader
        eyebrow={eyebrow}
        title="Agents"
        documentTitle="Agents"
        meta={<Skeleton width="240px" height="12px" />}
      />
      <div className={styles.stack} role="group" aria-busy="true" aria-label="Loading agents">
        <Skeleton width="min(100%, 560px)" height="12px" />
        <div className={styles.agents}>
          {skeletonCards.map((card) => (
            <Card key={card} padding="none">
              <div className={styles.skeletonCardHeader}>
                <Skeleton width="32px" height="32px" radius="md" />
                <div className={styles.skeletonLines}>
                  <Skeleton width="140px" height="14px" />
                  <Skeleton width="180px" height="10px" />
                </div>
                <Skeleton width="96px" height="28px" radius="md" />
              </div>
              <div className={styles.skeletonGrant}>
                <Skeleton width="48px" height="10px" />
                <Skeleton width="min(100%, 280px)" height="20px" radius="full" />
                <Skeleton width="min(100%, 200px)" height="12px" />
                <Skeleton width="min(100%, 160px)" height="12px" />
                <Skeleton width="min(100%, 240px)" height="10px" />
              </div>
            </Card>
          ))}
        </div>
        <ActivitySkeleton />
      </div>
    </Page>
  );
}

function ActivitySkeleton() {
  return (
    <Card padding="none" role="group" aria-busy="true" aria-label="Loading recent actions">
      {skeletonRows.map((row) => (
        <div key={row} className={styles.skeletonRow}>
          <Skeleton width="64px" height="12px" />
          <div className={styles.skeletonLines}>
            <Skeleton width="120px" height="12px" />
            <Skeleton width="min(100%, 320px)" height="12px" />
          </div>
          <Skeleton width="72px" height="12px" />
        </div>
      ))}
    </Card>
  );
}
