import { listReleases } from "../api/client";
import type { Release } from "../api/contract";
import { useLoad } from "../api/useLoad";
import { Loaded } from "../ui/Loaded";
import { PageHeader } from "../ui/PageHeader";
import { StatusBadge } from "../ui/StatusBadge";
import { VersionTag } from "../ui/VersionTag";
import { VisuallyHidden } from "../ui/VisuallyHidden";
import { describeTrigger, formatTime } from "./format";
import { releaseStatus, waveStatus } from "./status";
import styles from "./ReleasesScreen.module.css";

export function ReleasesScreen({ onOpen }: { onOpen: (releaseId: string) => void }) {
  const state = useLoad(listReleases);

  return (
    <section className={styles.screen} aria-labelledby="releases-title">
      <PageHeader id="releases-title" title="Releases" lead="Active and recent releases, newest first." />
      <Loaded state={state} what="releases">
        {(releases) => (
          <ol className={styles.list}>
            {releases.map((r) => (
              <li key={r.id}>
                <ReleaseRow release={r} onOpen={onOpen} />
              </li>
            ))}
          </ol>
        )}
      </Loaded>
    </section>
  );
}

type ReleaseRowProps = {
  release: Release;
  onOpen: (releaseId: string) => void;
};

function ReleaseRow({ release, onOpen }: ReleaseRowProps) {
  const status = releaseStatus[release.status];

  return (
    <article className={`${styles.row} ${status.tone === "attention" ? styles.needsAttention : ""}`}>
      <div className={styles.what}>
        <button type="button" className={styles.service} onClick={() => onOpen(release.id)}>
          {release.serviceId}
        </button>
        <span className={styles.versions}>
          <VersionTag version={release.replaces} /> → <VersionTag version={release.version} />
        </span>
      </div>
      <StatusBadge tone={status.tone} label={status.label} />
      <ol className={styles.waves} aria-label="Waves">
        {release.waves.map((w) => {
          const wave = waveStatus[w.status];
          return (
            <li key={w.name} className={styles[wave.tone]} title={`${w.name}: ${wave.label}`}>
              <span aria-hidden="true">{wave.mark}</span> {w.name}
              <VisuallyHidden> {wave.label}</VisuallyHidden>
            </li>
          );
        })}
      </ol>
      <div className={styles.meta}>
        <span>
          {release.id} · {release.mode === "gitops" ? "GitOps" : "Push"}
        </span>
        <span>{describeTrigger(release.trigger)}</span>
        <span>{formatTime(release.startedAt)}</span>
      </div>
    </article>
  );
}
