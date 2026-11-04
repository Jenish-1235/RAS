import { ChevronRight, Layers } from "lucide-react";
import { Link } from "react-router";
import type { Environment, Target } from "../api/contract";
import { useEnvironments, useTargets } from "../api/queries";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { useNow } from "../lib/useNow";
import { CommandBlock } from "../targets/CommandBlock";
import { needsAttention } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { EmptyState } from "../ui/EmptyState";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import { environmentStatus, frozenUntil, starterConfig } from "./environment";
import styles from "./EnvironmentsScreen.module.css";

/** The targets of an environment that need fixing, by name. */
function attentionIn(environment: Environment, targets: Target[]): Target[] {
  const ids = new Set(environment.groups.flatMap((g) => g.targetIds));
  return targets.filter((t) => ids.has(t.id) && needsAttention(t));
}

/** Every environment in promotion order, answering whether a release can enter each one now. */
export function EnvironmentsScreen() {
  const environments = useEnvironments();
  const targets = useTargets();
  const now = useNow();

  if (environments.isError) {
    return (
      <Page>
        <PageHeader title="Environments" documentTitle="Environments" />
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
  const source = all?.[0]?.source;

  return (
    <Page>
      <PageHeader title="Environments" documentTitle="Environments" meta={meta} />

      {!all ? (
        <Skeleton height="var(--space-16)" radius="md" />
      ) : all.length === 0 ? (
        <div className={styles.stack}>
          <EmptyState icon={<Layers />} title="No environments yet">
            Releases go to environments, which you define in ras.yaml next to your other config.
            {allTargets.length > 0 && ` Here's a start from your ${allTargets.length} targets.`}
          </EmptyState>
          {allTargets.length > 0 && <CommandBlock command={starterConfig(allTargets)} label="ras.yaml" />}
          <p className={styles.note}>Commit it, then run ras apply in CI after each merge.</p>
        </div>
      ) : (
        <div className={styles.stack}>
          <Card padding="none">
            {all.map((environment) => (
              <EnvironmentLine key={environment.name} environment={environment} attention={attentionIn(environment, allTargets)} />
            ))}
          </Card>
          {source && (
            <p className={styles.note}>
              From {source.path} at <span className={styles.mono}>{source.commit}</span> · applied{" "}
              <time dateTime={source.appliedAt} title={formatDayAndClock(source.appliedAt)}>
                {formatRelative(source.appliedAt, now)}
              </time>{" "}
              by {source.appliedBy.name}
            </p>
          )}
        </div>
      )}
    </Page>
  );
}

function EnvironmentLine({ environment, attention }: { environment: Environment; attention: Target[] }) {
  const status = environmentStatus(environment, attention.length);
  const targetCount = environment.groups.reduce((n, g) => n + g.targetIds.length, 0);
  const summary = [
    `${targetCount} target${targetCount === 1 ? "" : "s"}${environment.groups.length > 1 ? ` in ${environment.groups.map((g) => g.name).join(", ")}` : ""}`,
    environment.requires.length > 0 && `after ${environment.requires.join(", ")}`,
    environment.approval && "needs approval",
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
