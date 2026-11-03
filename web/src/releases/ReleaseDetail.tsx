import { useCallback } from "react";
import { getRelease, listReleaseEvents, listTargets } from "../api/client";
import type { Release, ReleaseAction, ReleaseEvent, Target } from "../api/contract";
import { useLoad } from "../api/useLoad";
import { Loaded } from "../ui/Loaded";
import { StatusBadge } from "../ui/StatusBadge";
import { VersionTag } from "../ui/VersionTag";
import { EventLog } from "./EventLog";
import { WaveCard } from "./WaveCard";
import { describeTrigger, formatTime } from "./format";
import { releaseStatus } from "./status";
import styles from "./ReleaseDetail.module.css";

const actionLabel: Record<ReleaseAction, string> = {
  approve: "Approve next wave",
  pause: "Pause",
  rollback: "Roll back",
};

type ReleaseDetailProps = {
  releaseId: string;
  onBack: () => void;
};

export function ReleaseDetail({ releaseId, onBack }: ReleaseDetailProps) {
  const load = useCallback(
    () => Promise.all([getRelease(releaseId), listReleaseEvents(releaseId), listTargets()]),
    [releaseId],
  );
  const state = useLoad(load);

  return (
    <section className={styles.screen} aria-labelledby="release-title">
      <button type="button" className={styles.back} onClick={onBack}>
        ← All releases
      </button>
      <Loaded state={state} what="the release">
        {([release, events, targets]) =>
          release ? (
            <Detail release={release} events={events} targets={targets} />
          ) : (
            <p className={styles.note}>Release {releaseId} doesn't exist. Go back to all releases.</p>
          )
        }
      </Loaded>
    </section>
  );
}

type DetailProps = {
  release: Release;
  events: ReleaseEvent[];
  targets: Target[];
};

function Detail({ release, events, targets }: DetailProps) {
  const status = releaseStatus[release.status];
  const targetName = (id: string) => targets.find((t) => t.id === id)?.name ?? id;

  return (
    <>
      <header className={styles.header}>
        <div>
          <h1 id="release-title" className={styles.title}>
            {release.serviceId}
          </h1>
          <p className={styles.versions}>
            <VersionTag version={release.replaces} /> → <VersionTag version={release.version} />
          </p>
        </div>
        <StatusBadge tone={status.tone} label={status.label} />
      </header>

      <dl className={styles.facts}>
        <Fact term="Release" value={release.id} />
        <Fact term="Mode" value={release.mode === "gitops" ? "GitOps" : "Push"} />
        <Fact term="Triggered by" value={describeTrigger(release.trigger)} />
        <Fact term="Started" value={formatTime(release.startedAt)} />
        <Fact term="Pinned digest" value={release.version.digest} />
      </dl>

      {release.status === "revert-needed" && release.trigger.kind === "git" && (
        <p className={styles.notice} role="status">
          Traffic is back on {release.replaces.tag}, but Git still declares {release.version.tag}. Revert commit{" "}
          {release.trigger.commit} to finish the rollback.
        </p>
      )}

      {release.availableActions.length > 0 && (
        <div className={styles.actions}>
          {release.availableActions.map((a) => (
            <button key={a} type="button" disabled className={`${styles.action} ${a === "rollback" ? styles.danger : ""}`}>
              {actionLabel[a]}
            </button>
          ))}
          <span className={styles.note}>Actions aren't connected in the prototype.</span>
        </div>
      )}

      <ol className={styles.waves} aria-label="Waves, in order">
        {release.waves.map((w) => (
          <li key={w.name}>
            <WaveCard wave={w} targetName={targetName} />
          </li>
        ))}
      </ol>

      <EventLog events={events} />
    </>
  );
}

function Fact({ term, value }: { term: string; value: string }) {
  return (
    <div>
      <dt>{term}</dt>
      <dd>{value}</dd>
    </div>
  );
}
