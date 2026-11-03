import { Link } from "react-router";
import type { Check, Release, Step, Target, Wave } from "../api/contract";
import { formatDayAndClock, formatRelative } from "../lib/format";
import { ChecksTable } from "../releases/ChecksTable";
import { gateStatusOf, stepLabel, statusOf, waitingApproval } from "../releases/release";
import { TriggerLabel } from "../releases/TriggerLabel";
import { VersionTag } from "../releases/VersionTag";
import { WaveRail } from "../releases/WaveRail";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Eyebrow } from "../ui/Eyebrow";
import { Notice } from "../ui/Notice";
import { Status } from "../ui/Status";
import styles from "./OverviewScreen.module.css";

type Evidence = { caption: string; checks: Check[] };

/** The last step in the wave that matches, with the target and step it was measured on. */
function stepEvidence(wave: Wave, names: Map<string, string>, matches: (step: Step) => boolean): Evidence | undefined {
  for (const rollout of wave.rollouts) {
    const step = [...rollout.steps].reverse().find((s) => matches(s) && s.checks.length > 0);
    if (step) {
      const target = names.get(rollout.targetId) ?? rollout.targetId;
      return {
        caption: `${wave.name} · ${target} · ${rollout.strategy} ${stepLabel(rollout.strategy, step.weight)}`,
        checks: step.checks,
      };
    }
  }
  return undefined;
}

/**
 * What the decision rests on: the failed step of a rolled-back wave, or else the
 * held wave's metric gate, or else the last completed wave's final measurements.
 */
function evidenceOf(release: Release, names: Map<string, string>): Evidence | undefined {
  const failed = release.waves.find((w) => w.status === "rolled-back");
  if (failed) return stepEvidence(failed, names, (s) => s.status === "failed");

  const held = waitingApproval(release)?.wave;
  const metric = held?.gates.find((g) => g.kind === "metric" && g.status === "passed");
  if (held && metric?.kind === "metric") return { caption: `${held.name} · ${metric.name} gate`, checks: metric.checks };

  const completed = [...release.waves].reverse().find((w) => w.status === "completed");
  return completed && stepEvidence(completed, names, (s) => s.status === "passed");
}

type NeedsYouCardProps = {
  release: Release;
  targets: Target[];
  /** The first card's approval button is the view's one red primary; later ones stay secondary. */
  first: boolean;
  now: number;
};

/** One release waiting on a person: where it stands, the evidence, and the one thing to do next. */
export function NeedsYouCard({ release, targets, first, now }: NeedsYouCardProps) {
  const names = new Map(targets.map((t) => [t.id, t.name]));
  const held = waitingApproval(release);
  const soaks = held?.wave.gates.filter((g) => g.kind === "soak") ?? [];
  const evidence = evidenceOf(release, names);
  const headingId = `needs-you-${release.id}`;
  const href = `/releases/${release.id}`;

  return (
    <Card as="article" padding="none" aria-labelledby={headingId}>
      <header className={styles.needsHead}>
        <div className={styles.needsTitle}>
          <div className={styles.needsName}>
            <h3 id={headingId} className={styles.needsService}>
              {release.serviceId}
            </h3>
            <span className={styles.needsVersion}>
              <VersionTag tag={release.version.tag} from={release.replaces.tag} digest={release.version.digest} />
            </span>
          </div>
          <p className={styles.needsMeta}>
            Started by <TriggerLabel trigger={release.trigger} />
            <span aria-hidden="true">·</span>
            <time dateTime={release.startedAt} title={formatDayAndClock(release.startedAt)} className={styles.time}>
              {formatRelative(release.startedAt, now)}
            </time>
          </p>
        </div>
        <Status {...statusOf(release)} />
      </header>

      <div className={styles.needsBlock}>
        <WaveRail variant="full" waves={release.waves} targets={targets} />
      </div>

      {(evidence || soaks.length > 0) && (
        <div className={styles.needsBlock}>
          <Eyebrow>Evidence</Eyebrow>
          {soaks.map((gate) => {
            const status = gateStatusOf(gate);
            return (
              <Status
                key={gate.name}
                size="sm"
                state={status.state}
                label={status.label}
                detail={[gate.name, status.detail].filter(Boolean).join(" · ")}
              />
            );
          })}
          {evidence && <ChecksTable checks={evidence.checks} caption={evidence.caption} />}
        </div>
      )}

      <footer className={styles.needsActions}>
        {release.availableActions.includes("approve") ? (
          <>
            {held && (
              <p className={styles.consequence}>
                {held.wave.name} waits on this approval to reach{" "}
                {held.wave.rollouts.map((r) => names.get(r.targetId) ?? r.targetId).join(", ")}.
              </p>
            )}
            <Button variant={first ? "primary" : "secondary"} asChild>
              <Link to={href}>Review and approve</Link>
            </Button>
          </>
        ) : (
          <div className={styles.notice}>
            <Notice
              tone="warning"
              title={release.trigger.kind === "git" ? `Revert ${release.trigger.commit} in Git` : "Revert the change in Git"}
              action={
                <Button asChild variant="secondary">
                  <Link to={href}>Open release</Link>
                </Button>
              }
            >
              Traffic is back on {release.replaces.tag}, but Git still declares {release.version.tag}. RAS doesn't change
              Git: revert the commit so Git matches what's running.
            </Notice>
          </div>
        )}
      </footer>
    </Card>
  );
}
