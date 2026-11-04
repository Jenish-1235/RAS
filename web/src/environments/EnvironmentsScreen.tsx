import { ChevronRight, Layers, Plus } from "lucide-react";
import { Link } from "react-router";
import type { Environment, Target } from "../api/contract";
import { useEnvironments, useTargets } from "../api/queries";
import { needsAttention } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { environmentStatus, frozenUntil } from "./environment";
import styles from "./EnvironmentsScreen.module.css";

const create = (
  <Button asChild variant="neutral">
    <Link to="/environments/new">
      <Plus aria-hidden="true" /> New environment
    </Link>
  </Button>
);

/** The targets of an environment that need fixing, by name. */
function attentionIn(environment: Environment, targets: Target[]): Target[] {
  const ids = new Set(environment.groups.flatMap((g) => g.targetIds));
  return targets.filter((t) => ids.has(t.id) && needsAttention(t));
}

/** Every environment in promotion order, answering whether a release can enter each one now. */
export function EnvironmentsScreen() {
  const environments = useEnvironments();
  const targets = useTargets();

  if (environments.isError) {
    return (
      <Page>
        <PageHeader title="Environments" documentTitle="Environments" actions={create} />
        <Notice tone="danger" title="Couldn't load environments" action={<Button onClick={() => void environments.refetch()}>Try again</Button>}>
          {environments.error.message}
        </Notice>
      </Page>
    );
  }

  const all = environments.data;
  const allTargets = targets.data ?? [];
  const frozen = all?.filter((e) => e.status === "frozen") ?? [];
  const meta =
    all &&
    all.length > 0 &&
    (frozen.length > 0
      ? frozen.map((e) => `${e.name} is frozen ${frozenUntil(e)}`).join(" · ")
      : "Every environment is open for releases");

  return (
    <Page>
      <PageHeader title="Environments" documentTitle="Environments" meta={meta} actions={create} />

      {!all ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : all.length === 0 ? (
        <EmptyState
          icon={<Layers />}
          title="No environments yet"
          action={
            <>
              <Button asChild variant="neutral">
                <Link to="/environments/new?template=staging">Start with staging</Link>
              </Button>
              <Button asChild variant="ghost">
                <Link to="/environments/new">Blank</Link>
              </Button>
            </>
          }
        >
          Releases go to environments: groups of targets that share rules. Most teams start with staging, then production.
        </EmptyState>
      ) : (
        <div className={styles.stack}>
          <Card padding="none">
            {all.map((environment) => (
              <EnvironmentLine key={environment.name} environment={environment} attention={attentionIn(environment, allTargets)} />
            ))}
          </Card>
        </div>
      )}
    </Page>
  );
}

function EnvironmentLine({ environment, attention }: { environment: Environment; attention: Target[] }) {
  const status = environmentStatus(environment, attention.length);
  const targetCount = environment.groups.reduce((n, g) => n + g.targetIds.length, 0);
  const summary = [
    `${targetCount} target${targetCount === 1 ? "" : "s"}${environment.groups.length > 1 ? ` in ${environment.groups.length} rings` : ""}`,
    environment.requires.length > 0 && `after ${environment.requires.join(", ")}`,
    environment.pendingChange && "1 change to approve",
    attention.length > 0 && `${attention.map((t) => t.name).join(", ")} need${attention.length === 1 ? "s" : ""} attention`,
  ].filter(Boolean);

  return (
    <Link to={`/environments/${environment.name}`} className={styles.line}>
      <span className={styles.name}>{environment.name}</span>
      <span className={styles.muted}>{summary.join(" · ")}</span>
      <span className={styles.status}>
        <StatusDot state={status.state} />
        {environment.status === "frozen" ? `Frozen ${frozenUntil(environment)}` : status.label}
      </span>
      <ChevronRight className={styles.chevron} aria-hidden="true" />
    </Link>
  );
}
