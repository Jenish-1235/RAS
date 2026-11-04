import { Link } from "react-router";
import type { Environment, Release, Target } from "../api/contract";
import { useEnvironments, useReleases, useTargets } from "../api/queries";
import { frozenUntil } from "../environments/environment";
import { utcDay } from "../lib/format";
import { useNow } from "../lib/useNow";
import { isActive, isRolledBack, needsYou, waitingApproval } from "../releases/release";
import { ReleaseLine } from "../releases/ReleaseLine";
import { needsAttention } from "../targets/target";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Notice } from "../ui/Notice";
import { Page, PageHeader } from "../ui/Page";
import { Skeleton } from "../ui/Skeleton";
import { StatusDot } from "../ui/StatusDot";
import styles from "./OverviewScreen.module.css";

/** Home: does anything need me, what's rolling out, and what changed recently. */
export function OverviewScreen() {
  const releases = useReleases();
  const targets = useTargets();
  const environments = useEnvironments();
  const now = useNow();

  if (releases.isError) {
    return (
      <Page>
        <PageHeader title="Overview" documentTitle="Overview" />
        <Notice tone="danger" title="Couldn't load releases" action={<Button onClick={() => void releases.refetch()}>Try again</Button>}>
          {releases.error.message}
        </Notice>
      </Page>
    );
  }

  if (!releases.data) return <OverviewSkeleton />;

  const all = releases.data;
  const attention = all.filter(needsYou);
  const rolling = all.filter((r) => r.status === "progressing");
  const recent = all
    .filter((r) => !isActive(r) && !needsYou(r))
    .sort((a, b) => Date.parse(b.finishedAt ?? b.startedAt) - Date.parse(a.finishedAt ?? a.startedAt));
  const rolledBackToday = all.filter((r) => isRolledBack(r) && utcDay(r.startedAt) === utcDay(now)).length;
  const blocked = (targets.data ?? []).filter(needsAttention);
  // Frozen environments, and changes someone else asked for that you can approve.
  const frozen = (environments.data ?? []).filter((e) => e.status === "frozen");
  const toApprove = (environments.data ?? []).filter((e) => e.pendingChange?.availableActions.includes("approve"));

  const title =
    attention.length === 0
      ? "Nothing needs you"
      : `${attention.length} ${attention.length === 1 ? "release needs" : "releases need"} you`;
  const facts = [
    `${rolling.length} rolling out`,
    rolledBackToday > 0 ? `${rolledBackToday} rolled back today` : null,
  ].filter(Boolean);

  return (
    <Page>
      <PageHeader title={title} meta={facts.join(" · ")} documentTitle="Overview" />

      <div className={styles.sections}>
        {attention.length > 0 && (
          <Card padding="none">
            <ul className={styles.attention}>
              {attention.map((release, i) => (
                <AttentionItem key={release.id} release={release} primary={i === 0} />
              ))}
            </ul>
          </Card>
        )}

        {frozen.map((environment) => (
          <FrozenIssue key={`frozen-${environment.name}`} environment={environment} />
        ))}
        {toApprove.map((environment) => (
          <ChangeIssue key={`change-${environment.name}`} environment={environment} />
        ))}
        {blocked.map((target) => (
          <TargetIssue key={target.id} target={target} />
        ))}

        <section aria-labelledby="rolling-title" className={styles.section}>
          <h2 id="rolling-title" className={styles.heading}>
            Rolling out
          </h2>
          {rolling.length === 0 ? (
            <p className={styles.quiet}>Nothing is rolling out right now.</p>
          ) : (
            <Card padding="none">
              {rolling.map((r) => (
                <ReleaseLine key={r.id} release={r} now={now} />
              ))}
            </Card>
          )}
        </section>

        {recent.length > 0 && (
          <section aria-labelledby="recent-title" className={styles.section}>
            <div className={styles.headingRow}>
              <h2 id="recent-title" className={styles.heading}>
                Recently finished
              </h2>
              <Link to="/releases" className={styles.more}>
                All releases
              </Link>
            </div>
            <Card padding="none">
              {recent.map((r) => (
                <ReleaseLine key={r.id} release={r} now={now} />
              ))}
            </Card>
          </section>
        )}
      </div>
    </Page>
  );
}

/** A release waiting on a person, as one sentence and one action. */
function AttentionItem({ release, primary }: { release: Release; primary: boolean }) {
  const name = (
    <strong className={styles.name}>
      {release.serviceId} <span className={styles.version}>{release.version.tag}</span>
    </strong>
  );
  const waiting = waitingApproval(release);
  const passed = release.waves.filter((w) => w.status === "completed").at(-1);

  return (
    <li className={styles.item}>
      {/* A pending approval needs a person now; a revert is housekeeping, since traffic is already safe. */}
      <StatusDot state={waiting ? "danger" : "warning"} />
      <div className={styles.itemText}>
        {waiting ? (
          <>
            <p>
              {name} is waiting for approval to reach {waiting.wave.name}
            </p>
            {passed && <p className={styles.sub}>Every check passed in {passed.name}.</p>}
          </>
        ) : (
          <>
            <p>
              {name} was rolled back, but Git still declares it
            </p>
            {release.trigger.kind === "git" && (
              <p className={styles.sub}>Revert {release.trigger.commit} so Git matches what's running.</p>
            )}
          </>
        )}
      </div>
      <Button asChild variant={primary && waiting ? "primary" : "secondary"}>
        <Link to={`/releases/${release.id}`}>{waiting ? "Review" : "Open"}</Link>
      </Button>
    </li>
  );
}

/** An environment releases can't enter right now, and why. */
function FrozenIssue({ environment }: { environment: Environment }) {
  const freeze = environment.freeze;
  const why = freeze?.kind === "manual" ? `${freeze.reason}, frozen by ${freeze.by.name}` : freeze?.window;
  return (
    <p className={styles.issue}>
      <StatusDot state="idle" />
      <span>
        <strong className={styles.name}>{environment.name}</strong> is frozen {frozenUntil(environment)}
        {why && `: ${why}`}.
      </span>
      <Link to={`/environments/${environment.name}`} className={styles.more}>
        Open
      </Link>
    </p>
  );
}

/** A change to an environment's rules waiting for a second person: you. */
function ChangeIssue({ environment }: { environment: Environment }) {
  const change = environment.pendingChange;
  if (!change) return null;
  return (
    <p className={styles.issue}>
      <StatusDot state="warning" />
      <span>
        <strong className={styles.name}>{change.requestedBy.name}</strong> asks to {change.kind === "delete" ? "delete" : "change"}{" "}
        {environment.name}: {change.loosens.join(" · ")}.
      </span>
      <Link to={`/environments/${environment.name}`} className={styles.more}>
        Review
      </Link>
    </p>
  );
}

/** A target that can't take releases, in one line. Only shown when something is wrong. */
function TargetIssue({ target }: { target: Target }) {
  return (
    <p className={styles.issue}>
      <StatusDot state={target.status === "unreachable" ? "danger" : "warning"} />
      <span>
        <strong className={styles.name}>{target.name}</strong> {target.statusReason}
      </span>
      <Link to={`/targets/${target.id}`} className={styles.more}>
        Fix
      </Link>
    </p>
  );
}

function OverviewSkeleton() {
  return (
    <Page>
      <div className={styles.skeleton} aria-busy="true" aria-label="Loading the overview">
        <Skeleton width="40%" height="var(--leading-2xl)" />
        <Skeleton width="28%" height="var(--leading-sm)" />
        <Skeleton height="var(--space-16)" radius="md" />
        <Skeleton height="var(--space-12)" radius="md" />
        <Skeleton height="var(--space-12)" radius="md" />
      </div>
    </Page>
  );
}
