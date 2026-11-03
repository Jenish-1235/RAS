import { Bot, Server } from "lucide-react";
import { Link } from "react-router";
import type { Target } from "../api/contract";
import { useAgentActions, useAgents, useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { ActorLabel } from "../releases/ActorLabel";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Skeleton } from "../ui/Skeleton";
import { Status } from "../ui/Status";
import type { StatusDotState } from "../ui/StatusDot";
import styles from "./OverviewScreen.module.css";

const latestCount = 5;

/** What agents did lately, and which targets can't take a release. Beside the releases on wide screens, below them on narrow ones. */
export function OverviewAside({ now }: { now: number }) {
  return (
    <aside className={styles.aside} aria-label="Agents and targets">
      <AgentActivity now={now} />
      <TargetReadiness />
    </aside>
  );
}

function AgentActivity({ now }: { now: number }) {
  const actions = useAgentActions();
  const agents = useAgents();

  return (
    <section aria-labelledby="overview-agent-activity" className={styles.section}>
      <div className={styles.sectionHead}>
        <Eyebrow id="overview-agent-activity" role="heading" aria-level={2}>
          Agent activity
        </Eyebrow>
        <Button variant="ghost" size="sm" asChild>
          <Link to="/agents">All agents</Link>
        </Button>
      </div>
      {actions.isPending ? (
        <Card padding="none" role="group" aria-busy="true" aria-label="Loading agent activity">
          <ul className={styles.list}>
            {[1, 2, 3].map((row) => (
              <li key={row} className={styles.activity}>
                <Skeleton width="140px" height="12px" />
                <Skeleton width="90%" height="12px" />
              </li>
            ))}
          </ul>
        </Card>
      ) : actions.isError ? (
        <Notice
          tone="danger"
          title="Couldn't load agent activity"
          action={
            <Button variant="secondary" size="sm" loading={actions.isFetching} onClick={() => void actions.refetch()}>
              Try again
            </Button>
          }
        >
          {actions.error.message}
        </Notice>
      ) : actions.data.length === 0 ? (
        <Card padding="none">
          <EmptyState icon={<Bot />} title="No agent activity yet" size="sm">
            When an agent plans, releases or promotes, or policy refuses it, the action shows up here with who did it.
          </EmptyState>
        </Card>
      ) : (
        <Card padding="none">
          <ul className={styles.list}>
            {actions.data.slice(0, latestCount).map((record) => {
              const name = agents.data?.find((a) => a.id === record.agentId)?.name ?? record.agentId;
              return (
                <li key={record.id} className={styles.activity}>
                  <div className={styles.activityHead}>
                    <ActorLabel actor={{ kind: "agent", id: record.agentId, name }} size="sm" />
                    {record.outcome === "allowed" ? <Badge>Allowed</Badge> : <Badge tone="warning">Denied</Badge>}
                    <time dateTime={record.at} title={formatDayAndClock(record.at)} className={styles.activityTime}>
                      {formatRelative(record.at, now)}
                    </time>
                  </div>
                  <p className={styles.activitySummary}>{record.summary}</p>
                  {record.deniedReason && <p className={styles.activityDetail}>{record.deniedReason}</p>}
                </li>
              );
            })}
          </ul>
        </Card>
      )}
    </section>
  );
}

function readinessOf(target: Target): { state: StatusDotState; label: string; detail?: string } {
  switch (target.readiness.status) {
    case "ready":
      return { state: "success", label: `${target.name} · ready` };
    case "argo-rollouts-missing":
      return { state: "warning", label: `${target.name} · Argo Rollouts missing` };
    case "unreachable":
      return { state: "danger", label: `${target.name} · unreachable`, detail: target.readiness.reason };
  }
}

function TargetReadiness() {
  const targets = useTargets();

  return (
    <section aria-labelledby="overview-targets" className={styles.section}>
      <div className={styles.sectionHead}>
        <Eyebrow id="overview-targets" role="heading" aria-level={2}>
          Targets
        </Eyebrow>
        <Button variant="ghost" size="sm" asChild>
          <Link to="/targets">All targets</Link>
        </Button>
      </div>
      {targets.isPending ? (
        <Card role="group" aria-busy="true" aria-label="Loading targets" className={styles.targets}>
          <Skeleton width="120px" height="20px" />
          <Skeleton width="200px" height="12px" />
        </Card>
      ) : targets.isError ? (
        <Notice
          tone="danger"
          title="Couldn't load targets"
          action={
            <Button variant="secondary" size="sm" loading={targets.isFetching} onClick={() => void targets.refetch()}>
              Try again
            </Button>
          }
        >
          {targets.error.message}
        </Notice>
      ) : targets.data.length === 0 ? (
        <Card padding="none">
          <EmptyState icon={<Server />} title="No targets yet" size="sm">
            Connect a Kubernetes cluster running Argo Rollouts and it shows up here with its readiness.
          </EmptyState>
        </Card>
      ) : (
        <TargetSummary targets={targets.data} />
      )}
    </section>
  );
}

function TargetSummary({ targets }: { targets: Target[] }) {
  const notReady = targets.filter((t) => t.readiness.status !== "ready");

  return (
    <Card className={styles.targets}>
      <p className={styles.readyCount}>
        <span className={styles.mono}>
          {targets.length - notReady.length} of {targets.length}
        </span>{" "}
        ready
      </p>
      {notReady.length === 0 ? (
        <p className={styles.quiet}>Every target can take a release.</p>
      ) : (
        <ul className={styles.notReady}>
          {notReady.map((target) => (
            <li key={target.id}>
              <Status size="sm" {...readinessOf(target)} />
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
